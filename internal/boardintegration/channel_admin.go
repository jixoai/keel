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
// row keyed by that same path.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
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
}

type channelOwnerView struct {
	AccountID   string `json:"accountId"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	// InheritedFrom names the nearest ancestor path that grants ownership.
	// It is empty for a direct relation; only direct relations are removable.
	InheritedFrom string `json:"inheritedFrom,omitempty"`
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
	for _, channel := range channels {
		view, viewErr := c.view(r, tenantID, channel, byPath[channel.Path])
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
	view, err := c.view(r, tenantID, channel, saved)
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
		// The guard counts the effective owner set the authorizer resolves:
		// a direct owner on a child whose parent still owns the channel is
		// removable, while the last effective owner is not. Inherited rows
		// are read-only here; only the ancestor path can revoke them.
		owners, err := c.owners.ListEffectiveOwners(r.Context(), tenantID.String(), channel.Path)
		if err != nil {
			c.fail(w, "read channel owners", err)
			return
		}
		if len(owners) <= 1 {
			writeAdminError(w, http.StatusBadRequest, "last_owner", "a channel must keep at least one owner")
			return
		}
		if err := c.owners.RevokeOwner(r.Context(), tenantID.String(), channel.Path, accountID, principal.AccountID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeAdminError(w, http.StatusNotFound, "not_found", "that account is not an owner")
				return
			}
			c.fail(w, "revoke channel owner", err)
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
	view, err := c.view(r, tenantID, channel, meta)
	if err != nil {
		c.fail(w, "read channel owners", err)
		return
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{"channel": view})
}

func (c *channelAdmin) view(r *http.Request, tenantID uuid.UUID, channel *boardlog.Channel, meta store.BoardChannelMeta) (channelAdminView, error) {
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
	owners, err := c.owners.ListEffectiveOwners(r.Context(), tenantID.String(), channel.Path)
	if err != nil {
		return channelAdminView{}, err
	}
	for _, account := range owners {
		owner := channelOwnerView{
			AccountID:     account.AccountID.String(),
			InheritedFrom: account.InheritedFrom,
		}
		if record, err := c.store.GetAccount(r.Context(), tenantID, account.AccountID); err == nil {
			owner.Username = record.Username
			owner.DisplayName = record.DisplayName
		}
		view.Owners = append(view.Owners, owner)
	}
	return view, nil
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
