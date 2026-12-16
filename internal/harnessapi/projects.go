// Project, project↔session and account-scoped Pin HTTP surface (change
// keel-work-ia, T0 S.2/S.3).
//
// The routes are tenant-scoped and permission-checked at the edge:
// project.read / project.manage for the container, session.pin (resource-scoped
// to a visible session) for pins. Mutations publish the existing `sessions`
// invalidation kind so SSE clients re-read their projections; no polling is
// introduced and no rows travel in the event.
package harnessapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/store"
)

// projectLogoCode is the field code a refused project logo carries. It is the
// project counterpart of botteam.CodeInvalidAvatarValue: the document shape or
// the blob fact is wrong, and "logo" / "logo.fileId" names which.
const projectLogoCode = "invalid_project_logo"

type projectView struct {
	ProjectID    string          `json:"projectId"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Logo         json.RawMessage `json:"logo"`
	ArchivedAt   *time.Time      `json:"archivedAt"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
	MemberCount  int             `json:"memberCount,omitempty"`
	SessionCount int             `json:"sessionCount,omitempty"`
}

type projectMemberView struct {
	BotID     string             `json:"botId"`
	CreatedAt time.Time          `json:"createdAt"`
	Bot       *SessionBotSummary `json:"bot,omitempty"`
}

type projectSessionView struct {
	SessionID string    `json:"sessionId"`
	LinkedAt  time.Time `json:"linkedAt"`
}

// projectBoardView is the board section of a project document (change
// keel-bash-modules, task C.1). It reports only facts this route can carry:
//
//   - Enabled is the deployment/tenant board switch. False means the module is
//     off for this caller — a state, never a failed section.
//   - Mapped is whether this project stores a channel prefix. The
//     project_channels row arrives with slice 2, so it is false today; the field
//     is present so a client never has to guess whether the project has a board.
//   - ChannelExists is a boolean only for a caller that holds board.manage (the
//     only role that can verify a channel without a content relation). It stays
//     null otherwise, and it is always null while no mapping is stored: this
//     route never asserts existence from a filtered list.
//   - ChannelStatus is "board_disabled" when the module is off and "unmapped"
//     when it is on but the project stores no prefix. The states for a stored
//     prefix arrive with the mapping in slice 2.
type projectBoardView struct {
	Enabled       bool   `json:"enabled"`
	Mapped        bool   `json:"mapped"`
	ChannelPrefix string `json:"channelPrefix"`
	ChannelExists *bool  `json:"channelExists"`
	ChannelStatus string `json:"channelStatus"`
}

// Project board section states.
const (
	projectBoardDisabled = "board_disabled"
	projectBoardUnmapped = "unmapped"
)

// projectIncludes is the closed set of sections `?include=` may name. Unknown
// tokens are a bad request before any section is read: nothing is looked up
// dynamically and no alias is accepted.
var projectIncludes = map[string]bool{
	"members":   true,
	"sessions":  true,
	"sandboxes": true,
	"board":     true,
}

// invalidProjectInclude refuses an include token. The code is the identity
// surface's `invalid_request` with a field error, so a CLI prints one fixable
// line rather than "bad request".
func invalidProjectInclude(w http.ResponseWriter, message string) {
	writeJSON(w, http.StatusBadRequest, map[string]any{
		"error": message,
		"code":  "invalid_request",
		"fields": []botteam.FieldError{{
			Field: "include", Code: "invalid_include",
			Message: "include accepts members, sessions, sandboxes or board",
		}},
	})
}

// parseProjectInclude reads the include list. ok=false means the request was
// already refused, so the caller must return. A repeated `include` parameter and
// a comma-separated value are the same list; a duplicate token is not an error.
func parseProjectInclude(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	raw, present := r.URL.Query()["include"]
	if !present {
		return nil, true
	}
	tokens := make([]string, 0, len(projectIncludes))
	seen := make(map[string]bool, len(projectIncludes))
	for _, value := range raw {
		for _, part := range strings.Split(value, ",") {
			token := strings.TrimSpace(part)
			if token == "" {
				invalidProjectInclude(w, "include: name at least one section")
				return nil, false
			}
			if !projectIncludes[token] {
				invalidProjectInclude(w, "include: unknown section "+token)
				return nil, false
			}
			if seen[token] {
				continue
			}
			seen[token] = true
			tokens = append(tokens, token)
		}
	}
	if len(tokens) == 0 {
		invalidProjectInclude(w, "include: name at least one section")
		return nil, false
	}
	return tokens, true
}

type projectBotView struct {
	BotID                  string             `json:"botId"`
	Bot                    *SessionBotSummary `json:"bot,omitempty"`
	LatestSessionCreatedAt *time.Time         `json:"latestSessionCreatedAt"`
	LatestSession          *SessionSummary    `json:"latestSession,omitempty"`
	Sessions               []SessionSummary   `json:"sessions"`
}

type sessionPinView struct {
	SessionID   string    `json:"sessionId"`
	PinnedAt    time.Time `json:"pinnedAt"`
	SortKey     int64     `json:"sortKey"`
	SortVersion int64     `json:"sortVersion"`
}

type pinOrderRequest struct {
	SessionIDs       []string `json:"sessionIds"`
	OrderedSessionID []string `json:"orderedSessionIds"`
	OrderedIDs       []string `json:"orderedIds"`
	IDs              []string `json:"ids"`
	SortVersion      int64    `json:"sortVersion"`
	Version          int64    `json:"version"`
}

func projectViewOf(record store.ProjectRecord) projectView {
	return projectView{
		ProjectID: record.ProjectID.String(), Name: record.Name, Description: record.Description,
		Logo: record.Logo, ArchivedAt: record.ArchivedAt,
		CreatedAt: record.CreatedAt.UTC(), UpdatedAt: record.UpdatedAt.UTC(),
	}
}

func pinViewOf(record store.SessionPinRecord) sessionPinView {
	return sessionPinView{
		SessionID: record.SessionID.String(), PinnedAt: record.PinnedAt.UTC(),
		SortKey: record.SortKey, SortVersion: record.SortVersion,
	}
}

func pinViewsOf(records []store.SessionPinRecord) []sessionPinView {
	out := make([]sessionPinView, 0, len(records))
	for _, record := range records {
		out = append(out, pinViewOf(record))
	}
	return out
}

func (s *Server) projectRoutes() {
	s.mux.HandleFunc("GET /v1/projects", s.listProjects)
	s.mux.HandleFunc("POST /v1/projects", s.createProject)
	s.mux.HandleFunc("GET /v1/projects/{id}", s.getProject)
	s.mux.HandleFunc("PATCH /v1/projects/{id}", s.updateProject)
	s.mux.HandleFunc("DELETE /v1/projects/{id}", s.deleteProject)
	s.mux.HandleFunc("POST /v1/projects/{id}/archive", s.archiveProject)
	s.mux.HandleFunc("POST /v1/projects/{id}/restore", s.restoreProject)
	s.mux.HandleFunc("GET /v1/projects/{id}/members", s.listProjectMembers)
	s.mux.HandleFunc("POST /v1/projects/{id}/members", s.addProjectMember)
	s.mux.HandleFunc("DELETE /v1/projects/{id}/members/{botId}", s.removeProjectMember)
	s.mux.HandleFunc("GET /v1/projects/{id}/sessions", s.listProjectSessions)
	s.mux.HandleFunc("POST /v1/projects/{id}/sessions", s.linkProjectSession)
	s.mux.HandleFunc("DELETE /v1/projects/{id}/sessions/{sessionId}", s.unlinkProjectSession)

	s.mux.HandleFunc("GET /v1/sessions/{id}/projects", s.listSessionProjects)
	s.mux.HandleFunc("POST /v1/sessions/{id}/projects", s.linkSessionProject)
	s.mux.HandleFunc("DELETE /v1/sessions/{id}/projects/{projectId}", s.unlinkSessionProject)

	// B.4 project sandbox grants. Authorization only; Bot/Session sandbox
	// endpoints belong to their own slice and are deliberately absent.
	s.projectSandboxRoutes()

	s.mux.HandleFunc("GET /v1/session-pins", s.listSessionPins)
	s.mux.HandleFunc("PUT /v1/session-pins/{sessionId}", s.pinSession)
	s.mux.HandleFunc("DELETE /v1/session-pins/{sessionId}", s.unpinSession)
	s.mux.HandleFunc("PUT /v1/session-pins/order", s.reorderSessionPins)
	// The design's route is /v1/pins/order; keep it as an alias of the
	// session-pins collection so both spellings are one implementation.
	s.mux.HandleFunc("PUT /v1/pins/order", s.reorderSessionPins)
}

func writeProjectStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNoBlob):
		// A logo attach/change lost the race with a retention sweep (or named
		// a blob the store cannot materialize). The project write rolled back.
		writeIdentityError(w, http.StatusConflict, "blob_not_found", "the referenced blob no longer exists")
	case errors.Is(err, store.ErrProjectNotFound):
		writeIdentityError(w, http.StatusNotFound, "project_not_found", "project not found")
	case errors.Is(err, store.ErrProjectMemberExists):
		writeIdentityError(w, http.StatusConflict, "project_member_exists", "bot is already a project member")
	case errors.Is(err, store.ErrProjectSessionExists):
		writeIdentityError(w, http.StatusConflict, "project_session_exists", "session is already linked to the project")
	case errors.Is(err, store.ErrNotFound):
		writeIdentityError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, store.ErrInvalid):
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}

func (s *Server) projectIDFromPath(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "project id must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func (s *Server) botSummary(ctx context.Context, tenantID uuid.UUID, botID string) *SessionBotSummary {
	if s.cfg.Identity == nil || botID == "" {
		return nil
	}
	bot, err := s.cfg.Identity.GetBot(ctx, tenantID, botID)
	if err != nil {
		return nil
	}
	summary := &SessionBotSummary{ID: bot.ID, Name: bot.Name}
	if len(bot.Avatar) > 0 {
		summary.Avatar = bot.Avatar
	}
	if profile, err := s.cfg.Identity.GetProfile(ctx, tenantID, bot.ProfileID); err == nil {
		summary.AccountID = profile.AccountID.String()
		if role, err := s.cfg.Identity.GetRole(ctx, tenantID, profile.RoleID); err == nil {
			summary.Title = role.Name
		}
	}
	return summary
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectRead)
	if !ok {
		return
	}
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	records, err := s.cfg.Identity.ListProjects(r.Context(), tenantID, identityFlag(r, "includeArchived"), limit)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	views := make([]projectView, 0, len(records))
	for _, record := range records {
		views = append(views, projectViewOf(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": views})
}

// validatedProjectLogo normalizes the logo document and, when it names a file,
// proves that file is this tenant's complete image upload. It mirrors the Bot
// image-avatar check (bots.go validateBotAvatar): the shape is the store's
// check, the blob fact is the store-of-record's. Every blob-state refusal
// (foreign/missing, incomplete, non-raster/SVG) uses one field error message so
// the response does not reveal another tenant's blob state.
func (s *Server) validatedProjectLogo(ctx context.Context, tenantID uuid.UUID, raw json.RawMessage) (json.RawMessage, error) {
	logoField := func(field, message string) error {
		return &botteam.ValidationError{Errors: []botteam.FieldError{{
			Field: field, Code: projectLogoCode, Message: message,
		}}}
	}
	normalized, err := store.NormalizeProjectLogo(raw)
	if err != nil {
		return nil, logoField("logo", err.Error())
	}
	var logo store.ProjectLogo
	if err := json.Unmarshal(normalized, &logo); err != nil {
		return nil, logoField("logo", "logo must be an image reference")
	}
	if logo.FileID == "" {
		return normalized, nil
	}
	fileID, err := uuid.Parse(logo.FileID)
	if err != nil || fileID == uuid.Nil {
		return nil, logoField("logo.fileId", "fileId must be a UUID")
	}
	meta, err := s.cfg.Identity.BlobMetaOf(ctx, tenantID, fileID)
	if errors.Is(err, store.ErrNoBlob) {
		return nil, logoField("logo.fileId", identityImageRefRefusal)
	}
	if err != nil {
		return nil, err
	}
	if !meta.Complete || !identityRasterMime(meta.Mime) {
		return nil, logoField("logo.fileId", identityImageRefRefusal)
	}
	return normalized, nil
}

// authorizeProjectMemberBots requires bot.read (key plus the viewer relation at
// the granted scope) on every non-empty member Bot id. It mirrors the source
// Session gate above: the check runs before any write, deduplicates and trims
// ids exactly like the store, and fails closed on an access error. A refusal
// writes the structured 403 for the first unreadable Bot.
func (s *Server) authorizeProjectMemberBots(w http.ResponseWriter, r *http.Request, principal access.Principal, tenantID uuid.UUID, botIDs []string) bool {
	if s.cfg.Access == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("project membership requires the identity access surface"))
		return false
	}
	seen := make(map[string]bool, len(botIDs))
	for _, raw := range botIDs {
		botID := strings.TrimSpace(raw)
		if botID == "" || seen[botID] {
			continue
		}
		seen[botID] = true
		decision, err := s.cfg.Access.Authorize(r.Context(), principal, access.KeyBotRead, access.Resource{
			TenantID: tenantID, Type: "bot", ID: botID,
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return false
		}
		if decision.Denied() {
			writeDenied(w, decision)
			return false
		}
	}
	return true
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	var body struct {
		Name         string          `json:"name"`
		Description  string          `json:"description"`
		Logo         json.RawMessage `json:"logo"`
		MemberBotIDs []string        `json:"memberBotIds"`
		SessionID    string          `json:"sessionId"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "name is required")
		return
	}
	var source *uuid.UUID
	if strings.TrimSpace(body.SessionID) != "" {
		id, err := uuid.Parse(strings.TrimSpace(body.SessionID))
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sessionId must be a UUID")
			return
		}
		source = &id
	}
	// The source session is linked by the create, so it is a write on that
	// session's relation: project.manage alone must not create a project from a
	// session the caller cannot read. Refuse before the transaction so a denied
	// call leaves neither a project nor a link behind.
	if source != nil && !s.authorizeSessionResource(w, r, tenantID, *source, access.KeySessionRead) {
		return
	}
	// Explicit members are named Bots, so adding them is a write on each Bot's
	// visibility: project.manage alone must not attach a Bot the caller cannot
	// read. Refuse before the transaction so a denied create leaves neither a
	// project nor membership rows behind.
	if !s.authorizeProjectMemberBots(w, r, principal, tenantID, body.MemberBotIDs) {
		return
	}
	// The logo is an image reference, never a drawing recipe. Validate the
	// document and the blob before the transaction: a refused logo must leave
	// neither a project nor a link behind.
	logo, err := s.validatedProjectLogo(r.Context(), tenantID, body.Logo)
	if err != nil {
		writeValidationError(w, err)
		return
	}
	record := store.ProjectRecord{
		TenantID: tenantID, ProjectID: uuid.New(), Name: body.Name,
		Description: body.Description, Logo: logo,
	}
	created, err := s.cfg.Identity.CreateProjectBundle(r.Context(), record, body.MemberBotIDs, source)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeIdentityError(w, http.StatusNotFound, "session_not_found", "source session not found")
			return
		}
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusCreated, map[string]any{"project": projectViewOf(created)})
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeyProjectRead)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	// The include set is a closed list. It is parsed before any section read so
	// an unknown token is one 400 instead of a half-built document.
	included, ok := parseProjectInclude(w, r)
	if !ok {
		return
	}
	// A request without `include` keeps the historical document (project,
	// members, sessions, bots), so existing clients are unchanged. A request
	// with it gets exactly the sections it named.
	explicit := queryHasInclude(r)
	wants := func(section string) bool {
		if !explicit {
			// The historical document carries members and sessions; sandboxes
			// and board are additions that only an explicit include asks for,
			// so a client that never asked cannot mistake their absence for an
			// empty result.
			return section == "members" || section == "sessions"
		}
		for _, token := range included {
			if token == section {
				return true
			}
		}
		return false
	}
	project, err := s.cfg.Identity.GetProject(r.Context(), tenantID, projectID)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	body := map[string]any{}
	var members []store.ProjectMemberRecord
	if wants("members") {
		members, err = s.cfg.Identity.ListProjectMembers(r.Context(), tenantID, projectID, maxIdentityPageLimit)
		if err != nil {
			writeProjectStoreError(w, err)
			return
		}
	}
	var links []store.ProjectSessionRecord
	if wants("sessions") {
		links, err = s.cfg.Identity.ListProjectSessions(r.Context(), tenantID, projectID, maxIdentityPageLimit)
		if err != nil {
			writeProjectStoreError(w, err)
			return
		}
		// project.read is a tenant-scope key, so holding it must not reveal
		// sessions the caller cannot read. Session visibility is a relation:
		// filter the linked set through the same `session.read` check the session
		// list uses, and fail closed when the access seam is absent or refuses.
		links, ok = s.visibleProjectLinks(w, r, principal, links)
		if !ok {
			return
		}
	}
	view := projectViewOf(project)
	view.MemberCount = len(members)
	view.SessionCount = len(links)
	body["project"] = view
	if wants("members") {
		memberViews := make([]projectMemberView, 0, len(members))
		for _, member := range members {
			memberViews = append(memberViews, projectMemberView{
				BotID: member.BotID, CreatedAt: member.CreatedAt.UTC(),
				Bot: s.botSummary(r.Context(), tenantID, member.BotID),
			})
		}
		body["members"] = memberViews
	}
	if wants("sessions") {
		linkViews := make([]projectSessionView, 0, len(links))
		for _, link := range links {
			linkViews = append(linkViews, projectSessionView{
				SessionID: link.SessionID.String(), LinkedAt: link.CreatedAt.UTC(),
			})
		}
		body["sessions"] = linkViews
	}
	if !explicit {
		// The historical document's Project L2 projection. It is derived from
		// members and sessions, so it only exists on the no-include path.
		body["bots"] = s.projectBots(r, tenantID, members, links)
	}
	if wants("sandboxes") {
		// A grant is an authorization group for the project's member Bots. The
		// list is the store's; the route only projects it.
		records, err := s.cfg.Identity.ListProjectSandboxes(r.Context(), tenantID, projectID, maxIdentityPageLimit)
		if err != nil {
			writeSandboxStoreError(w, err)
			return
		}
		views := make([]projectSandboxView, 0, len(records))
		for _, record := range records {
			views = append(views, projectSandboxViewOf(record))
		}
		body["sandboxes"] = views
	}
	if wants("board") {
		body["board"] = s.projectBoardSection(r.Context())
	}
	writeJSON(w, http.StatusOK, body)
}

// queryHasInclude reports whether the request named the include parameter at
// all. It distinguishes "no include" (the historical document) from
// "include=members" (exactly that section).
func queryHasInclude(r *http.Request) bool {
	_, present := r.URL.Query()["include"]
	return present
}

// projectBoardSection builds the board half of a project document. When the
// module is disabled for this tenant it makes no board call at all: the state
// is `board_disabled`, not a failed section. The mapping row does not exist in
// slice 1a, so an enabled board is `unmapped` with no channel facts.
func (s *Server) projectBoardSection(ctx context.Context) projectBoardView {
	enabled := s.cfg.BoardAvailable != nil && s.cfg.BoardAvailable(ctx)
	view := projectBoardView{Enabled: enabled, ChannelStatus: projectBoardDisabled}
	if enabled {
		view.ChannelStatus = projectBoardUnmapped
	}
	return view
}

// visibleProjectLinks drops linked sessions the caller cannot read. It mirrors
// the session list's authority: `Access.Visible` over `session.read`, failing
// closed when the seam is missing. Returns ok=false after writing the response.
func (s *Server) visibleProjectLinks(w http.ResponseWriter, r *http.Request, principal access.Principal, links []store.ProjectSessionRecord) ([]store.ProjectSessionRecord, bool) {
	if len(links) == 0 {
		return links, true
	}
	if s.cfg.Access == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("project sessions require the identity access surface"))
		return nil, false
	}
	candidates := make([]string, 0, len(links))
	for _, link := range links {
		candidates = append(candidates, link.SessionID.String())
	}
	visible, err := s.cfg.Access.Visible(r.Context(), principal, access.KeySessionRead, "session", candidates)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return nil, false
	}
	if !visible.Allowed() {
		writeDenied(w, visible.Decision)
		return nil, false
	}
	allowed := make(map[string]bool, len(visible.IDs))
	for _, id := range visible.IDs {
		allowed[id] = true
	}
	filtered := make([]store.ProjectSessionRecord, 0, len(links))
	for _, link := range links {
		if allowed[link.SessionID.String()] {
			filtered = append(filtered, link)
		}
	}
	return filtered, true
}

// projectBots builds the Projects L2 projection. The latest row is the member
// Bot's session with the greatest create_time, not the greatest updated_at.
func (s *Server) projectBots(r *http.Request, tenantID uuid.UUID, members []store.ProjectMemberRecord, links []store.ProjectSessionRecord) []projectBotView {
	linked := make(map[string]bool, len(links))
	for _, link := range links {
		linked[link.SessionID.String()] = true
	}
	var summaries []SessionSummary
	if s.cfg.Sessions != nil {
		if modeLister, ok := s.cfg.Sessions.(SessionModeLister); ok {
			if page, err := modeLister.ListSessionSummariesMode(r.Context(), tenantID, "projects", maxSessionsLimit, ""); err == nil {
				summaries = page.Sessions
			}
		} else if page, err := s.cfg.Sessions.ListSessionSummaries(r.Context(), tenantID, maxSessionsLimit, ""); err == nil {
			summaries = page.Sessions
		}
	}
	byBot := make(map[string][]SessionSummary)
	for _, summary := range summaries {
		if !linked[summary.SessionID] {
			continue
		}
		if summary.Bot == nil {
			continue
		}
		byBot[summary.Bot.ID] = append(byBot[summary.Bot.ID], summary)
	}
	out := make([]projectBotView, 0, len(members))
	for _, member := range members {
		entry := projectBotView{
			BotID: member.BotID, Bot: s.botSummary(r.Context(), tenantID, member.BotID),
			Sessions: []SessionSummary{},
		}
		sessions := byBot[member.BotID]
		sort.SliceStable(sessions, func(i, j int) bool {
			if sessions[i].CreatedAt.Equal(sessions[j].CreatedAt) {
				return sessions[i].SessionID < sessions[j].SessionID
			}
			return sessions[i].CreatedAt.After(sessions[j].CreatedAt)
		})
		entry.Sessions = sessions
		if len(sessions) > 0 {
			latest := sessions[0]
			entry.LatestSession = &latest
			at := latest.CreatedAt.UTC()
			entry.LatestSessionCreatedAt = &at
		}
		out = append(out, entry)
	}
	// Bots with no session still appear (explicit membership), after the ones
	// that have a latest session, then by bot id.
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].LatestSessionCreatedAt == nil) != (out[j].LatestSessionCreatedAt == nil) {
			return out[i].LatestSessionCreatedAt != nil
		}
		if out[i].LatestSessionCreatedAt != nil && !out[i].LatestSessionCreatedAt.Equal(*out[j].LatestSessionCreatedAt) {
			return out[i].LatestSessionCreatedAt.After(*out[j].LatestSessionCreatedAt)
		}
		return out[i].BotID < out[j].BotID
	})
	return out
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	current, err := s.cfg.Identity.GetProject(r.Context(), tenantID, projectID)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	var body struct {
		Name        *string         `json:"name"`
		Description *string         `json:"description"`
		Logo        json.RawMessage `json:"logo"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if body.Name != nil {
		current.Name = *body.Name
	}
	if body.Description != nil {
		current.Description = *body.Description
	}
	if len(body.Logo) > 0 {
		logo, err := s.validatedProjectLogo(r.Context(), tenantID, body.Logo)
		if err != nil {
			writeValidationError(w, err)
			return
		}
		current.Logo = logo
	}
	updated, err := s.cfg.Identity.UpdateProject(r.Context(), current)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{"project": projectViewOf(updated)})
}

func (s *Server) setProjectArchived(w http.ResponseWriter, r *http.Request, archived bool) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	if err := s.cfg.Identity.SetProjectArchived(r.Context(), tenantID, projectID, archived); err != nil {
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{"projectId": projectID.String(), "archived": archived})
}

func (s *Server) archiveProject(w http.ResponseWriter, r *http.Request) {
	s.setProjectArchived(w, r, true)
}

func (s *Server) restoreProject(w http.ResponseWriter, r *http.Request) {
	s.setProjectArchived(w, r, false)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	if err := s.cfg.Identity.DeleteProject(r.Context(), tenantID, projectID); err != nil {
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{"projectId": projectID.String(), "deleted": true})
}

func (s *Server) listProjectMembers(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectRead)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	members, err := s.cfg.Identity.ListProjectMembers(r.Context(), tenantID, projectID, maxIdentityPageLimit)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	views := make([]projectMemberView, 0, len(members))
	for _, member := range members {
		views = append(views, projectMemberView{
			BotID: member.BotID, CreatedAt: member.CreatedAt.UTC(),
			Bot: s.botSummary(r.Context(), tenantID, member.BotID),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": views})
}

func (s *Server) addProjectMember(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	var body struct {
		BotID string `json:"botId"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	// Membership names a Bot: project.manage alone must not attach one the
	// caller cannot read. Blank ids fall through to the store's 400 validation
	// so the refusal shape stays the one the route already published.
	if botID := strings.TrimSpace(body.BotID); botID != "" &&
		!s.authorizeProjectMemberBots(w, r, principal, tenantID, []string{botID}) {
		return
	}
	created, err := s.cfg.Identity.AddProjectMember(r.Context(), tenantID, projectID, body.BotID)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	if !created {
		writeProjectStoreError(w, store.ErrProjectMemberExists)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusCreated, map[string]any{"projectId": projectID.String(), "botId": body.BotID})
}

func (s *Server) removeProjectMember(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	botID := strings.TrimSpace(r.PathValue("botId"))
	if err := s.cfg.Identity.RemoveProjectMember(r.Context(), tenantID, projectID, botID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeIdentityError(w, http.StatusNotFound, "project_member_not_found", "project member not found")
			return
		}
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{"projectId": projectID.String(), "botId": botID, "removed": true})
}

func (s *Server) listProjectSessions(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeyProjectRead)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	links, err := s.cfg.Identity.ListProjectSessions(r.Context(), tenantID, projectID, maxIdentityPageLimit)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	// The sibling of the project detail: `project.read` alone must not name a
	// session the caller cannot read, so the linked set passes through the same
	// `session.read` filter.
	links, visibleOK := s.visibleProjectLinks(w, r, principal, links)
	if !visibleOK {
		return
	}
	views := make([]projectSessionView, 0, len(links))
	for _, link := range links {
		views = append(views, projectSessionView{SessionID: link.SessionID.String(), LinkedAt: link.CreatedAt.UTC()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": views})
}

func (s *Server) linkProjectSession(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	var body struct {
		SessionID string `json:"sessionId"`
		AddMember bool   `json:"addMember"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(body.SessionID))
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sessionId must be a UUID")
		return
	}
	// The project-side direction is the same write as the session-side route and
	// must pass the same relation gate: project.manage does not imply readability.
	// The check runs before the store call, so a refusal writes neither the link
	// nor (when addMember is set) the project membership.
	if !s.authorizeSessionResource(w, r, tenantID, sessionID, access.KeySessionRead) {
		return
	}
	created, err := s.cfg.Identity.LinkProjectSession(r.Context(), tenantID, projectID, sessionID, body.AddMember)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeIdentityError(w, http.StatusNotFound, "session_not_found", "session not found")
			return
		}
		writeProjectStoreError(w, err)
		return
	}
	if !created {
		writeProjectStoreError(w, store.ErrProjectSessionExists)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusCreated, map[string]any{
		"projectId": projectID.String(), "sessionId": sessionID.String(),
	})
}

func (s *Server) unlinkProjectSession(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	projectID, ok := s.projectIDFromPath(w, r)
	if !ok {
		return
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(r.PathValue("sessionId")))
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sessionId must be a UUID")
		return
	}
	// Unlinking mutates the session's associations too; require the same read
	// relation so project.manage cannot detach a session the caller cannot read.
	// A refusal keeps the existing project_sessions row.
	if !s.authorizeSessionResource(w, r, tenantID, sessionID, access.KeySessionRead) {
		return
	}
	if err := s.cfg.Identity.UnlinkProjectSession(r.Context(), tenantID, projectID, sessionID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeIdentityError(w, http.StatusNotFound, "project_session_not_found", "session is not linked to the project")
			return
		}
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{
		"projectId": projectID.String(), "sessionId": sessionID.String(), "removed": true,
	})
}

func (s *Server) listSessionProjects(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if !s.authorizeSessionResource(w, r, tenantID, sessionID, access.KeySessionRead) {
		return
	}
	projects, err := s.cfg.Identity.ListSessionProjects(r.Context(), tenantID, sessionID)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	views := make([]projectView, 0, len(projects))
	for _, project := range projects {
		views = append(views, projectViewOf(project))
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": views})
}

func (s *Server) linkSessionProject(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if !s.authorizeSessionResource(w, r, tenantID, sessionID, access.KeySessionRead) {
		return
	}
	var body struct {
		ProjectID string `json:"projectId"`
		AddMember bool   `json:"addMember"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	projectID, err := uuid.Parse(strings.TrimSpace(body.ProjectID))
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "projectId must be a UUID")
		return
	}
	created, err := s.cfg.Identity.LinkProjectSession(r.Context(), tenantID, projectID, sessionID, body.AddMember)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeIdentityError(w, http.StatusNotFound, "project_not_found", "project not found")
			return
		}
		writeProjectStoreError(w, err)
		return
	}
	if !created {
		writeProjectStoreError(w, store.ErrProjectSessionExists)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusCreated, map[string]any{
		"projectId": projectID.String(), "sessionId": sessionID.String(),
	})
}

func (s *Server) unlinkSessionProject(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyProjectManage)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if !s.authorizeSessionResource(w, r, tenantID, sessionID, access.KeySessionRead) {
		return
	}
	projectID, err := uuid.Parse(strings.TrimSpace(r.PathValue("projectId")))
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "projectId must be a UUID")
		return
	}
	if err := s.cfg.Identity.UnlinkProjectSession(r.Context(), tenantID, projectID, sessionID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeIdentityError(w, http.StatusNotFound, "project_session_not_found", "session is not linked to the project")
			return
		}
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{
		"projectId": projectID.String(), "sessionId": sessionID.String(), "removed": true,
	})
}

func (s *Server) listSessionPins(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireHeldKey(w, r, access.KeySessionPin)
	if !ok {
		return
	}
	pins, err := s.cfg.Identity.ListSessionPins(r.Context(), tenantID, principal.AccountID)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	// Pins are account-scoped, but a pin for a session the caller can no longer
	// see must not leak its id. Filter through the same visibility relation.
	if len(pins) > 0 {
		ids := make([]string, 0, len(pins))
		for _, pin := range pins {
			ids = append(ids, pin.SessionID.String())
		}
		visible, err := s.cfg.Access.Visible(r.Context(), principal, access.KeySessionPin, "session", ids)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if !visible.Allowed() {
			writeDenied(w, visible.Decision)
			return
		}
		allowed := make(map[string]bool, len(visible.IDs))
		for _, id := range visible.IDs {
			allowed[id] = true
		}
		filtered := pins[:0]
		for _, pin := range pins {
			if allowed[pin.SessionID.String()] {
				filtered = append(filtered, pin)
			}
		}
		pins = filtered
	}
	// The version is the account's counter, not MAX(row version): the rows can
	// be empty (every pin removed) while the token must keep increasing, and
	// the rows go stale after an unpin until the next mutation stamps them.
	version, err := s.cfg.Identity.PinSortVersion(r.Context(), tenantID, principal.AccountID)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pins": pinViewsOf(pins), "sortVersion": version})
}

func (s *Server) pinSession(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireResource(w, r, access.KeySessionPin, "session", r.PathValue("sessionId"))
	if !ok {
		return
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(r.PathValue("sessionId")))
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sessionId must be a UUID")
		return
	}
	principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
	if err != nil {
		writeIdentityError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
		return
	}
	pin, version, err := s.cfg.Identity.PinSession(r.Context(), tenantID, principal.AccountID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeIdentityError(w, http.StatusNotFound, "session_not_found", "session not found")
			return
		}
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{"pin": pinViewOf(pin), "sortVersion": version})
}

func (s *Server) unpinSession(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireResource(w, r, access.KeySessionPin, "session", r.PathValue("sessionId"))
	if !ok {
		return
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(r.PathValue("sessionId")))
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sessionId must be a UUID")
		return
	}
	principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
	if err != nil {
		writeIdentityError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
		return
	}
	removed, err := s.cfg.Identity.UnpinSession(r.Context(), tenantID, principal.AccountID, sessionID)
	if err != nil {
		writeProjectStoreError(w, err)
		return
	}
	if removed {
		s.identityChanged(tenantID, IdentityEventSessions)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessionId": sessionID.String(), "removed": removed})
}

func (s *Server) reorderSessionPins(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireHeldKey(w, r, access.KeySessionPin)
	if !ok {
		return
	}
	var body pinOrderRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	ids := body.SessionIDs
	if len(ids) == 0 {
		ids = body.OrderedSessionID
	}
	if len(ids) == 0 {
		ids = body.OrderedIDs
	}
	if len(ids) == 0 {
		ids = body.IDs
	}
	expectedVersion := body.SortVersion
	if expectedVersion == 0 {
		expectedVersion = body.Version
	}
	ordered := make([]uuid.UUID, 0, len(ids))
	for _, raw := range ids {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sessionIds must be UUIDs")
			return
		}
		ordered = append(ordered, id)
	}
	// Every id must be a session the caller can see/pin.
	candidates := make([]string, 0, len(ordered))
	for _, id := range ordered {
		candidates = append(candidates, id.String())
	}
	if len(candidates) > 0 {
		visible, err := s.cfg.Access.Visible(r.Context(), principal, access.KeySessionPin, "session", candidates)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if !visible.Allowed() {
			writeDenied(w, visible.Decision)
			return
		}
		allowed := make(map[string]bool, len(visible.IDs))
		for _, id := range visible.IDs {
			allowed[id] = true
		}
		for _, id := range candidates {
			if !allowed[id] {
				writeIdentityError(w, http.StatusForbidden, "forbidden", "a pinned session is not visible to this account")
				return
			}
		}

		// A pin whose session became invisible (its share was revoked) must never
		// reach the client, so the client cannot name it in `ordered`. The store
		// nevertheless orders every pin of the owner, so the visible subset alone
		// would be rejected as incomplete. Append the invisible pins, in their
		// current order, below everything the caller arranged: the visible order
		// is what the caller chose, and the stranded pins stay last and harmless
		// until visibility returns.
		all, listErr := s.cfg.Identity.ListSessionPins(r.Context(), tenantID, principal.AccountID)
		if listErr != nil {
			writeProjectStoreError(w, listErr)
			return
		}
		chosen := make(map[uuid.UUID]bool, len(ordered))
		for _, id := range ordered {
			chosen[id] = true
		}
		for _, pin := range all {
			if !allowed[pin.SessionID.String()] && !chosen[pin.SessionID] {
				ordered = append(ordered, pin.SessionID)
				chosen[pin.SessionID] = true
			}
		}
	}
	pins, version, err := s.cfg.Identity.ReorderSessionPins(r.Context(), tenantID, principal.AccountID, ordered, expectedVersion)
	if err != nil {
		var conflict *store.PinVersionConflictError
		if errors.As(err, &conflict) {
			// The conflict answer lists the owner's current pins so the client can
			// re-order them; it must not become a second path that leaks a pin whose
			// session this caller cannot see. Filter through `session.pin` exactly
			// like the list route, and fall back to an empty list on a refused read
			// rather than returning the store's unfiltered rows.
			conflictPins := []store.SessionPinRecord(nil)
			if len(conflict.Pins) > 0 && s.cfg.Access != nil {
				ids := make([]string, 0, len(conflict.Pins))
				for _, pin := range conflict.Pins {
					ids = append(ids, pin.SessionID.String())
				}
				visible, visErr := s.cfg.Access.Visible(r.Context(), principal, access.KeySessionPin, "session", ids)
				if visErr == nil && visible.Allowed() {
					allowed := make(map[string]bool, len(visible.IDs))
					for _, id := range visible.IDs {
						allowed[id] = true
					}
					for _, pin := range conflict.Pins {
						if allowed[pin.SessionID.String()] {
							conflictPins = append(conflictPins, pin)
						}
					}
				}
			}
			if conflictPins == nil {
				conflictPins = []store.SessionPinRecord{}
			}
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":       "pin order was updated by another device",
				"code":        "pin_version_conflict",
				"pins":        pinViewsOf(conflictPins),
				"sortVersion": conflict.CurrentVersion,
			})
			return
		}
		writeProjectStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	// The store returns every pin of the owner, including the stranded ones it
	// just moved to the tail. Answer with the caller's visible subset so the
	// order response cannot leak a session id the list route hides.
	if len(pins) > 0 {
		if s.cfg.Access == nil {
			writeErr(w, http.StatusServiceUnavailable, errors.New("pins require the identity access surface"))
			return
		}
		ids := make([]string, 0, len(pins))
		for _, pin := range pins {
			ids = append(ids, pin.SessionID.String())
		}
		visible, visErr := s.cfg.Access.Visible(r.Context(), principal, access.KeySessionPin, "session", ids)
		if visErr != nil {
			writeErr(w, http.StatusInternalServerError, visErr)
			return
		}
		if !visible.Allowed() {
			writeDenied(w, visible.Decision)
			return
		}
		allowed := make(map[string]bool, len(visible.IDs))
		for _, id := range visible.IDs {
			allowed[id] = true
		}
		filtered := make([]store.SessionPinRecord, 0, len(pins))
		for _, pin := range pins {
			if allowed[pin.SessionID.String()] {
				filtered = append(filtered, pin)
			}
		}
		pins = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"pins": pinViewsOf(pins), "sortVersion": version})
}
