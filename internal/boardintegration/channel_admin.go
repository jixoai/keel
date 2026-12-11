package boardintegration

// Channel administration routes (issue #187).
//
// The board module owns the channel list and the immutable path; this keel
// layer adds the three product operations the owner asked for: a display name
// ("rename"), an archive mark, and owner membership. It deliberately reuses
// the board's channel issuance (POST /v1/board/channels), the board log for
// existence, and the channel_owners relation rows for ownership. There is no
// second channel table and no second ACL.
//
//	GET  /v1/board/channels/manage           list channels + metadata + owners
//	POST /v1/board/channels/manage           {path, displayName?, archived?}
//	POST /v1/board/channels/manage/owners    {path, accountId, action}
//
// Every route requires board.manage at tenant scope. Channel existence is read
// under the board's own snapshot; metadata is the keel-side display/archive
// row keyed by that same path. Owners are the effective set the authorizer
// resolves (account, group and team bot); the owner route edits account grants
// only, so group/team-bot rows are read-only system/shared grants.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"

	boardlog "github.com/jixoai/keel-board/log"
	"github.com/jixoai/keel-board/protocol"
)

const channelAdminBodyLimit = 16 << 10

type channelAdmin struct {
	board      *boardlog.Board
	owners     *ChannelOwners
	store      *store.Store
	authorizer *Authorizer
	logger     interface {
		Warn(msg string, args ...any)
	}
	// beforeGuardedRemove is a test seam that runs after the pre-read and
	// before the guarded delete. Production leaves it nil; the concurrent
	// disable/removal regression uses it to make the race deterministic.
	// hookMu keeps the test write race-free under -race.
	hookMu              sync.Mutex
	beforeGuardedRemove func()
}

func (c *channelAdmin) setBeforeGuardedRemove(fn func()) {
	c.hookMu.Lock()
	c.beforeGuardedRemove = fn
	c.hookMu.Unlock()
}

func (c *channelAdmin) guardedRemoveHook() func() {
	c.hookMu.Lock()
	defer c.hookMu.Unlock()
	return c.beforeGuardedRemove
}

type channelOwnerView struct {
	// SubjectType is account, group or team_bot. Owner management adds and
	// removes account grants only; group/team-bot rows are system or shared
	// grants and are read-only here.
	SubjectType string `json:"subjectType"`
	SubjectID   string `json:"subjectId"`
	AccountID   string `json:"accountId,omitempty"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	// InheritedFrom names the nearest ancestor path that grants ownership.
	// It is empty for a direct relation.
	InheritedFrom string `json:"inheritedFrom,omitempty"`
	// CanRemove is the server's guard decision for this row: only a direct
	// account grant whose removal leaves at least one effective owner is
	// removable; inherited and group/team-bot rows are always false.
	CanRemove bool `json:"canRemove"`
}

// resolvedOwner is one effective owner subject with its display data and
// active state. Active means the authorizer could reach this subject now: the
// account exists and is enabled, or the group/team bot exists. A disabled
// account is not an effective owner (the edge and principal validation reject
// it), so it neither appears in the owner sheet nor holds the last-owner guard.
type resolvedOwner struct {
	ChannelOwner
	Username    string
	DisplayName string
	Active      bool
}

// ownerDirectory memoizes identity lookups for one request. A channel list
// would otherwise resolve the same owner once per channel (N+1); each account,
// group and team bot is read at most once here, so identity reads are
// O(unique owners) rather than O(channels × owners). Relation reads remain one
// bounded read per channel (each channel has its own ancestor chain); batching
// those is not needed for the current channel counts. Missing rows are cached
// too.
type ownerDirectory struct {
	store        *store.Store
	accounts     map[uuid.UUID]accountLookup
	groups       map[uuid.UUID]groupLookup
	groupMembers map[uuid.UUID]bool
	teamBots     map[string]teamBotLookup
}

type accountLookup struct {
	record store.AccountRecord
	found  bool
}

type groupLookup struct {
	record store.PermissionGroupRecord
	found  bool
}

type teamBotLookup struct {
	record store.TeamBotRecord
	found  bool
	// hasRoster is true when the roster has at least one entry: a team bot
	// with an empty roster authorizes no principal, so it is not effective.
	hasRoster bool
}

func newOwnerDirectory(st *store.Store) *ownerDirectory {
	return &ownerDirectory{
		store:        st,
		accounts:     make(map[uuid.UUID]accountLookup),
		groups:       make(map[uuid.UUID]groupLookup),
		groupMembers: make(map[uuid.UUID]bool),
		teamBots:     make(map[string]teamBotLookup),
	}
}

func (d *ownerDirectory) account(ctx context.Context, tenantID, accountID uuid.UUID) (store.AccountRecord, bool, error) {
	if cached, ok := d.accounts[accountID]; ok {
		return cached.record, cached.found, nil
	}
	record, err := d.store.GetAccount(ctx, tenantID, accountID)
	if errors.Is(err, store.ErrNotFound) {
		d.accounts[accountID] = accountLookup{}
		return store.AccountRecord{}, false, nil
	}
	if err != nil {
		return store.AccountRecord{}, false, err
	}
	d.accounts[accountID] = accountLookup{record: record, found: true}
	return record, true, nil
}

func (d *ownerDirectory) group(ctx context.Context, tenantID, groupID uuid.UUID) (store.PermissionGroupRecord, bool, error) {
	if cached, ok := d.groups[groupID]; ok {
		return cached.record, cached.found, nil
	}
	record, err := d.store.GetPermissionGroup(ctx, tenantID, groupID)
	if errors.Is(err, store.ErrNotFound) {
		d.groups[groupID] = groupLookup{}
		return store.PermissionGroupRecord{}, false, nil
	}
	if err != nil {
		return store.PermissionGroupRecord{}, false, err
	}
	d.groups[groupID] = groupLookup{record: record, found: true}
	return record, true, nil
}

func (d *ownerDirectory) groupHasEnabledMember(ctx context.Context, tenantID, groupID uuid.UUID) (bool, error) {
	if cached, ok := d.groupMembers[groupID]; ok {
		return cached, nil
	}
	has, err := d.store.PermissionGroupHasEnabledMember(ctx, tenantID, groupID)
	if err != nil {
		return false, err
	}
	d.groupMembers[groupID] = has
	return has, nil
}

func (d *ownerDirectory) teamBot(ctx context.Context, tenantID uuid.UUID, teamBotID string) (store.TeamBotRecord, bool, bool, error) {
	if cached, ok := d.teamBots[teamBotID]; ok {
		return cached.record, cached.found, cached.hasRoster, nil
	}
	record, err := d.store.GetTeamBot(ctx, tenantID, teamBotID)
	if errors.Is(err, store.ErrNotFound) {
		d.teamBots[teamBotID] = teamBotLookup{}
		return store.TeamBotRecord{}, false, false, nil
	}
	if err != nil {
		return store.TeamBotRecord{}, false, false, err
	}
	var roster []json.RawMessage
	hasRoster := json.Unmarshal(record.Roster, &roster) == nil && len(roster) > 0
	d.teamBots[teamBotID] = teamBotLookup{record: record, found: true, hasRoster: hasRoster}
	return record, true, hasRoster, nil
}

type channelAdminView struct {
	Path        string             `json:"path"`
	LastIndex   uint64             `json:"lastIndex"`
	Messages    int                `json:"messages"`
	Threads     int                `json:"threads"`
	DisplayName string             `json:"displayName,omitempty"`
	Archived    bool               `json:"archived"`
	ArchivedAt  string             `json:"archivedAt,omitempty"`
	Owners      []channelOwnerView `json:"owners"`
}

type channelAdminUpdate struct {
	Path        string  `json:"path"`
	DisplayName *string `json:"displayName"`
	Archived    *bool   `json:"archived"`
}

type channelOwnerUpdate struct {
	Path      string `json:"path"`
	AccountID string `json:"accountId"`
	Action    string `json:"action"`
}

func (c *channelAdmin) handles(r *http.Request) bool {
	if c == nil {
		return false
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch r.Method {
	case http.MethodGet:
		return path == "/v1/board/channels/manage"
	case http.MethodPost:
		return path == "/v1/board/channels/manage" || path == "/v1/board/channels/manage/owners"
	default:
		return false
	}
}

func (c *channelAdmin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tenantID, principal, ok := c.authorize(w, r)
	if !ok {
		return
	}
	switch {
	case r.Method == http.MethodGet && strings.TrimSuffix(r.URL.Path, "/") == "/v1/board/channels/manage":
		c.list(w, r, tenantID)
	case r.Method == http.MethodPost && strings.TrimSuffix(r.URL.Path, "/") == "/v1/board/channels/manage":
		c.update(w, r, tenantID)
	case r.Method == http.MethodPost && strings.TrimSuffix(r.URL.Path, "/") == "/v1/board/channels/manage/owners":
		c.updateOwners(w, r, tenantID, principal)
	default:
		writeAdminError(w, http.StatusNotFound, "not_found", "no such route")
	}
}

func (c *channelAdmin) authorize(w http.ResponseWriter, r *http.Request) (uuid.UUID, auth.Principal, bool) {
	if c == nil || c.board == nil || c.store == nil || c.owners == nil {
		writeAdminError(w, http.StatusServiceUnavailable, "unavailable", "channel administration is not wired")
		return uuid.Nil, auth.Principal{}, false
	}
	tenantID, ok := requestTenant(r)
	if !ok || tenantID == uuid.Nil {
		writeAdminError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return uuid.Nil, auth.Principal{}, false
	}
	principal, ok := EdgePrincipal(r)
	if !ok || principal.TenantID != tenantID {
		writeAdminError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return uuid.Nil, auth.Principal{}, false
	}
	if c.authorizer == nil || !c.authorizer.tenantManager(r.Context(), principal) {
		writeAdminError(w, http.StatusForbidden, "forbidden", "permission denied: missing board.manage")
		return uuid.Nil, auth.Principal{}, false
	}
	return tenantID, principal, true
}

func (c *channelAdmin) list(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID) {
	channels, err := c.boardChannels(r, tenantID)
	if err != nil {
		c.fail(w, "read board channels", err)
		return
	}
	meta, err := c.store.ListBoardChannelMeta(r.Context(), tenantID)
	if err != nil {
		c.fail(w, "read channel metadata", err)
		return
	}
	byPath := make(map[string]store.BoardChannelMeta, len(meta))
	for _, row := range meta {
		byPath[row.Channel] = row
	}
	out := make([]channelAdminView, 0, len(channels))
	directory := newOwnerDirectory(c.store)
	for _, channel := range channels {
		view, viewErr := c.view(r, tenantID, channel, byPath[channel.Path], directory)
		if viewErr != nil {
			c.fail(w, "read channel owners", viewErr)
			return
		}
		out = append(out, view)
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{"channels": out})
}

func (c *channelAdmin) update(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID) {
	body, ok := readChannelAdminBody(w, r)
	if !ok {
		return
	}
	var input channelAdminUpdate
	if err := json.Unmarshal(body, &input); err != nil {
		writeAdminError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	channel, ok := c.requireChannel(w, r, tenantID, input.Path)
	if !ok {
		return
	}
	meta, found, err := c.meta(r, tenantID, channel.Path)
	if err != nil {
		c.fail(w, "read channel metadata", err)
		return
	}
	if !found {
		meta = store.BoardChannelMeta{
			TenantID:  tenantID,
			Channel:   channel.Path,
			UpdatedAt: time.Now().UTC(),
		}
	}
	if input.DisplayName != nil {
		name := strings.TrimSpace(*input.DisplayName)
		if len([]rune(name)) > 200 {
			writeAdminError(w, http.StatusBadRequest, "invalid_request", "displayName: at most 200 characters")
			return
		}
		meta.DisplayName = name
	}
	if input.Archived != nil {
		if *input.Archived {
			if meta.ArchivedAt == nil {
				at := time.Now().UTC()
				meta.ArchivedAt = &at
			}
		} else {
			meta.ArchivedAt = nil
		}
	}
	meta.UpdatedAt = time.Now().UTC()
	saved, err := c.store.UpsertBoardChannelMeta(r.Context(), meta)
	if err != nil {
		c.fail(w, "write channel metadata", err)
		return
	}
	view, err := c.view(r, tenantID, channel, saved, newOwnerDirectory(c.store))
	if err != nil {
		c.fail(w, "read channel owners", err)
		return
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{"channel": view})
}

func (c *channelAdmin) updateOwners(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID, principal auth.Principal) {
	body, ok := readChannelAdminBody(w, r)
	if !ok {
		return
	}
	var input channelOwnerUpdate
	if err := json.Unmarshal(body, &input); err != nil {
		writeAdminError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	channel, ok := c.requireChannel(w, r, tenantID, input.Path)
	if !ok {
		return
	}
	directory := newOwnerDirectory(c.store)
	accountID, err := uuid.Parse(strings.TrimSpace(input.AccountID))
	if err != nil || accountID == uuid.Nil {
		writeAdminError(w, http.StatusBadRequest, "invalid_request", "accountId must be a UUID")
		return
	}
	switch strings.TrimSpace(input.Action) {
	case "add":
		if _, err := c.store.GetAccount(r.Context(), tenantID, accountID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeAdminError(w, http.StatusNotFound, "not_found", "account not found")
				return
			}
			c.fail(w, "read account", err)
			return
		}
		if err := c.owners.GrantOwner(r.Context(), tenantID.String(), channel.Path, accountID, principal.AccountID); err != nil {
			c.fail(w, "grant channel owner", err)
			return
		}
	case "remove":
		// The guard and the delete are one store transaction: the delete holds a
		// per-channel advisory lock (PostgreSQL) or the tenant write slot
		// (SQLite), re-reads the channel + ancestor owner set, and re-evaluates
		// each subject's active state through the same transaction before it
		// commits. A disable/group-membership/roster change after the pre-read
		// therefore cannot let the last effective owner disappear. A pre-read
		// only decides whether the target is a direct or inherited grant. A
		// direct grant duplicated by an inherited owner is removable; so is a
		// direct grant beside a group/team-bot owner. A disabled account is not
		// effective and cannot keep the channel above the guard; a direct
		// disabled grant is cleanup and is allowed.
		set, err := c.owners.LoadOwnerSet(r.Context(), tenantID.String(), channel.Path)
		if err != nil {
			c.fail(w, "read channel owners", err)
			return
		}
		owners, err := c.annotateOwners(r.Context(), tenantID, set.Owners(), directory)
		if err != nil {
			c.fail(w, "read channel owners", err)
			return
		}
		active := activeOwners(owners)
		target := findOwner(owners, store.RelationSubjectAccount, accountID.String())
		if target != nil && !target.Direct && target.Active && len(active) <= 1 {
			// An inherited-only target cannot be removed on this path; keep the
			// sole-effective-owner refusal instead of claiming success.
			writeAdminError(w, http.StatusBadRequest, "last_owner", "a channel must keep at least one owner")
			return
		}
		if target != nil && target.Direct {
			if hook := c.guardedRemoveHook(); hook != nil {
				hook()
			}
		}
		keep := func(reader store.RelationGuardReader, relations []store.ResourceRelation) (bool, error) {
			for _, owner := range newChannelOwnerSet(set.paths, relations).Owners() {
				active, err := ownerActiveInGuard(r.Context(), reader, tenantID, owner)
				if err != nil {
					return false, err
				}
				if active {
					return true, nil
				}
			}
			// No effective owner remains after the delete. A disabled/missing
			// target is cleanup, not a last-owner loss; an active target is not.
			return targetInactiveInGuard(r.Context(), reader, tenantID, accountID)
		}
		var revokeErr error
		switch {
		case target != nil && target.Direct:
			revokeErr = c.owners.RevokeOwnerGuarded(r.Context(), tenantID.String(), channel.Path,
				accountID, principal.AccountID, set.Ancestors(), keep)
		default:
			revokeErr = c.owners.RevokeOwner(r.Context(), tenantID.String(), channel.Path, accountID, principal.AccountID)
		}
		if errors.Is(revokeErr, store.ErrRelationGuardRejected) {
			writeAdminError(w, http.StatusBadRequest, "last_owner", "a channel must keep at least one owner")
			return
		}
		if errors.Is(revokeErr, store.ErrNotFound) {
			writeAdminError(w, http.StatusNotFound, "not_found", "that account is not an owner")
			return
		}
		if revokeErr != nil {
			c.fail(w, "revoke channel owner", revokeErr)
			return
		}
	default:
		writeAdminError(w, http.StatusBadRequest, "invalid_request", "action must be add or remove")
		return
	}
	meta, found, err := c.meta(r, tenantID, channel.Path)
	if err != nil {
		c.fail(w, "read channel metadata", err)
		return
	}
	if !found {
		meta = store.BoardChannelMeta{TenantID: tenantID, Channel: channel.Path}
	}
	view, err := c.view(r, tenantID, channel, meta, newOwnerDirectory(c.store))
	if err != nil {
		c.fail(w, "read channel owners", err)
		return
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{"channel": view})
}

func (c *channelAdmin) view(r *http.Request, tenantID uuid.UUID, channel *boardlog.Channel, meta store.BoardChannelMeta, directory *ownerDirectory) (channelAdminView, error) {
	view := channelAdminView{
		Path:        channel.Path,
		LastIndex:   channel.LastIndex,
		Messages:    channel.Messages,
		Threads:     channel.Threads,
		DisplayName: meta.DisplayName,
		Archived:    meta.ArchivedAt != nil,
		Owners:      []channelOwnerView{},
	}
	if meta.ArchivedAt != nil {
		view.ArchivedAt = protocol.FormatTime(*meta.ArchivedAt)
	}
	set, err := c.owners.LoadOwnerSet(r.Context(), tenantID.String(), channel.Path)
	if err != nil {
		return channelAdminView{}, err
	}
	owners, err := c.annotateOwners(r.Context(), tenantID, set.Owners(), directory)
	if err != nil {
		return channelAdminView{}, err
	}
	for _, owner := range activeOwners(owners) {
		row := channelOwnerView{
			SubjectType:   owner.SubjectType,
			SubjectID:     owner.SubjectID,
			Username:      owner.Username,
			DisplayName:   owner.DisplayName,
			InheritedFrom: owner.InheritedFrom,
		}
		if owner.SubjectType == store.RelationSubjectAccount {
			row.AccountID = owner.AccountID.String()
		}
		if owner.SubjectType == store.RelationSubjectAccount && owner.Direct {
			post, err := c.annotateOwners(r.Context(), tenantID,
				set.WithoutDirect(owner.SubjectType, owner.SubjectID), directory)
			if err != nil {
				return channelAdminView{}, err
			}
			row.CanRemove = len(activeOwners(post)) > 0
		}
		view.Owners = append(view.Owners, row)
	}
	return view, nil
}

// annotateOwners resolves display data and the active state for every owner
// subject. Disabled accounts are inactive; a group or team bot is active while
// its row exists (the authorizer resolves membership through that row). The
// directory memoizes the lookups for the whole request.
func (c *channelAdmin) annotateOwners(ctx context.Context, tenantID uuid.UUID, owners []ChannelOwner, directory *ownerDirectory) ([]resolvedOwner, error) {
	out := make([]resolvedOwner, 0, len(owners))
	for _, owner := range owners {
		resolved := resolvedOwner{ChannelOwner: owner}
		switch owner.SubjectType {
		case store.RelationSubjectAccount:
			record, found, err := directory.account(ctx, tenantID, owner.AccountID)
			if err != nil {
				return nil, err
			}
			if !found {
				resolved.DisplayName = owner.SubjectID
				break
			}
			resolved.Username = record.Username
			resolved.DisplayName = record.DisplayName
			resolved.Active = record.DisabledAt == nil
		case store.RelationSubjectGroup:
			groupID, err := uuid.Parse(owner.SubjectID)
			if err != nil {
				resolved.DisplayName = owner.SubjectID
				break
			}
			record, found, err := directory.group(ctx, tenantID, groupID)
			if err != nil {
				return nil, err
			}
			if !found {
				resolved.DisplayName = owner.SubjectID
				break
			}
			hasMembers, err := directory.groupHasEnabledMember(ctx, tenantID, groupID)
			if err != nil {
				return nil, err
			}
			resolved.DisplayName = record.Name
			resolved.Active = hasMembers
		case store.RelationSubjectTeamBot:
			record, found, hasRoster, err := directory.teamBot(ctx, tenantID, owner.SubjectID)
			if err != nil {
				return nil, err
			}
			if !found {
				resolved.DisplayName = owner.SubjectID
				break
			}
			resolved.DisplayName = record.Name
			resolved.Active = hasRoster
		}
		out = append(out, resolved)
	}
	return out, nil
}

func activeOwners(owners []resolvedOwner) []resolvedOwner {
	out := make([]resolvedOwner, 0, len(owners))
	for _, owner := range owners {
		if owner.Active {
			out = append(out, owner)
		}
	}
	return out
}

func findOwner(owners []resolvedOwner, subjectType, subjectID string) *resolvedOwner {
	for index := range owners {
		if owners[index].SubjectType == subjectType && owners[index].SubjectID == subjectID {
			return &owners[index]
		}
	}
	return nil
}

// ownerActiveInGuard evaluates one owner subject through the guarded-delete
// transaction. It never reads the pre-request directory, so a concurrent
// disable/membership/roster change is visible before the delete commits.
func ownerActiveInGuard(ctx context.Context, reader store.RelationGuardReader, tenantID uuid.UUID, owner ChannelOwner) (bool, error) {
	switch owner.SubjectType {
	case store.RelationSubjectAccount:
		if owner.AccountID == uuid.Nil {
			return false, nil
		}
		record, found, err := reader.Account(ctx, tenantID, owner.AccountID)
		if err != nil {
			return false, err
		}
		return found && record.DisabledAt == nil, nil
	case store.RelationSubjectGroup:
		groupID, err := uuid.Parse(owner.SubjectID)
		if err != nil {
			return false, nil
		}
		return reader.GroupHasEnabledMember(ctx, tenantID, groupID)
	case store.RelationSubjectTeamBot:
		return reader.TeamBotHasRoster(ctx, tenantID, owner.SubjectID)
	default:
		return false, nil
	}
}

// targetInactiveInGuard reports whether removing the target cannot lose an
// effective owner: the account is missing or disabled in the same transaction.
func targetInactiveInGuard(ctx context.Context, reader store.RelationGuardReader, tenantID, accountID uuid.UUID) (bool, error) {
	record, found, err := reader.Account(ctx, tenantID, accountID)
	if err != nil {
		return false, err
	}
	return !found || record.DisabledAt != nil, nil
}

func (c *channelAdmin) meta(r *http.Request, tenantID uuid.UUID, channel string) (store.BoardChannelMeta, bool, error) {
	meta, err := c.store.GetBoardChannelMeta(r.Context(), tenantID, channel)
	if errors.Is(err, store.ErrBoardChannelMetaNotFound) {
		return store.BoardChannelMeta{}, false, nil
	}
	if err != nil {
		return store.BoardChannelMeta{}, false, err
	}
	return meta, true, nil
}

func (c *channelAdmin) requireChannel(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID, raw string) (*boardlog.Channel, bool) {
	path := strings.Trim(strings.TrimSpace(raw), "/")
	if err := protocol.ValidateChannel(path); err != nil {
		writeAdminError(w, http.StatusBadRequest, "invalid_channel", "channel: "+err.Error())
		return nil, false
	}
	channels, err := c.boardChannels(r, tenantID)
	if err != nil {
		c.fail(w, "read board channels", err)
		return nil, false
	}
	for _, channel := range channels {
		if channel.Path == path {
			return channel, true
		}
	}
	writeAdminError(w, http.StatusNotFound, "not_found", "no such channel")
	return nil, false
}

func (c *channelAdmin) boardChannels(r *http.Request, tenantID uuid.UUID) ([]*boardlog.Channel, error) {
	var raw []*boardlog.Channel
	if err := c.board.Read(tenantID.String(), func(snapshot *boardlog.Snapshot) error {
		for _, channel := range snapshot.Channels() {
			copy := *channel
			raw = append(raw, &copy)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *channelAdmin) fail(w http.ResponseWriter, action string, err error) {
	if c.logger != nil {
		c.logger.Warn("board channel administration failed", "action", action, "err", err)
	}
	writeAdminError(w, http.StatusServiceUnavailable, "unavailable", "channel administration is unavailable")
}

// listChannels enriches the board's public channel list with the keel-side
// display name and archive mark. board remains the authority for which
// channels exist and for the caller's read filter; this only adds the two
// metadata fields every viewer needs to render an alias and omit archived
// channels without board.manage. The management route stays the full
// owner/edit surface.
func (h *handler) listChannels(w http.ResponseWriter, r *http.Request) {
	recorder := newBufferedResponse()
	h.next.ServeHTTP(recorder, r)
	status, header, original := recorder.result()
	tenantID, ok := requestTenant(r)
	if !ok || status != http.StatusOK || h.owners == nil || h.owners.Store == nil {
		writeBuffered(w, header, status, original)
		return
	}
	var page map[string]any
	if decoded, ok := decodeChannelPage(original); ok {
		page = decoded
	} else {
		writeBuffered(w, header, status, original)
		return
	}
	rows, _ := page["channels"].([]any)
	if len(rows) == 0 {
		writeBuffered(w, header, status, original)
		return
	}
	meta, err := h.owners.Store.ListBoardChannelMeta(r.Context(), tenantID)
	if err != nil {
		// The board list is still valid; a metadata failure must not hide it.
		writeBuffered(w, header, status, original)
		return
	}
	body, ok := enrichChannelPage(page, meta)
	if !ok {
		writeBuffered(w, header, status, original)
		return
	}
	writeBuffered(w, header, status, body)
}

// decodeChannelPage reads the board's page without rounding its numbers:
// lastIndex is uint64 and can exceed 2^53.
func decodeChannelPage(original []byte) (map[string]any, bool) {
	var page map[string]any
	decoder := json.NewDecoder(bytes.NewReader(original))
	decoder.UseNumber()
	if err := decoder.Decode(&page); err != nil {
		return nil, false
	}
	return page, true
}

// enrichChannelPage adds `archived` to every row and `displayName` where a
// non-empty alias exists. It reports false when the page cannot be rewritten,
// in which case the caller passes the board's original bytes through.
func enrichChannelPage(page map[string]any, meta []store.BoardChannelMeta) ([]byte, bool) {
	rows, _ := page["channels"].([]any)
	if len(rows) == 0 {
		return nil, false
	}
	byPath := make(map[string]store.BoardChannelMeta, len(meta))
	for _, row := range meta {
		byPath[row.Channel] = row
	}
	for _, raw := range rows {
		channel, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		path, _ := channel["path"].(string)
		if path == "" {
			continue
		}
		row, found := byPath[path]
		channel["archived"] = found && row.ArchivedAt != nil
		if found && row.DisplayName != "" {
			channel["displayName"] = row.DisplayName
		}
	}
	body, err := json.Marshal(page)
	if err != nil {
		return nil, false
	}
	return body, true
}

func readChannelAdminBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, channelAdminBodyLimit+1))
	if err != nil {
		writeAdminError(w, http.StatusBadRequest, "invalid_request", "the body could not be read")
		return nil, false
	}
	if len(body) > channelAdminBodyLimit {
		writeAdminError(w, http.StatusRequestEntityTooLarge, "invalid_request", "the body is too large")
		return nil, false
	}
	return body, true
}
