// Accounts HTTP surface (change keel-bot-identity-access, A4.1).
//
// Account is the login and permission subject. This surface creates human, bot
// and service accounts, disables/enables them, resets credentials and assigns
// permission groups. It never creates or promotes a super admin: is_super_admin
// is a deployment bootstrap fact, so a request that asks for it is refused
// explicitly instead of being silently ignored (and the store write never sets
// it here).
package harnessapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/store"
)

// accountView is the wire projection: no password hash, no salt, no session.
type accountView struct {
	AccountID    string     `json:"accountId"`
	Username     string     `json:"username"`
	DisplayName  string     `json:"displayName"`
	Kind         string     `json:"kind"`
	IsSuperAdmin bool       `json:"isSuperAdmin"`
	DisabledAt   *time.Time `json:"disabledAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func accountViewOf(record store.AccountRecord) accountView {
	return accountView{
		AccountID: record.ID.String(), Username: record.Username,
		DisplayName: record.DisplayName, Kind: record.Kind,
		IsSuperAdmin: record.IsSuperAdmin, DisabledAt: record.DisabledAt,
		CreatedAt: record.CreatedAt.UTC(), UpdatedAt: record.UpdatedAt.UTC(),
	}
}

func (s *Server) listAccounts(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	if _, _, ok := s.requireKey(w, r, access.KeyAccountRead); !ok {
		return
	}
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	tenantID, _ := tenantFrom(w, r)
	records, err := s.cfg.Identity.ListAccounts(r.Context(), tenantID, limit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	views := make([]accountView, 0, len(records))
	for _, record := range records {
		views = append(views, accountViewOf(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": views})
}

type createAccountRequest struct {
	Username     string `json:"username"`
	DisplayName  string `json:"displayName"`
	Kind         string `json:"kind"`
	Password     string `json:"password"`
	IsSuperAdmin bool   `json:"isSuperAdmin"`
	// IssueKey asks the same request to mint the account's first service key.
	// It is only legal for kind=service; the account and key commit together.
	IssueKey bool `json:"issueKey"`
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyAccountManage)
	if !ok {
		return
	}
	var body createAccountRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	// Issuing a key is account-key management even when it rides the create
	// request: a machine credential may create an account only if it never
	// mints that account's credential.
	if body.IssueKey && !s.requireHumanSession(w, r) {
		return
	}
	// The super-admin flag is reserved to the bootstrap/CLI path. Refuse rather
	// than ignore: a caller asking for it believes it succeeded.
	if body.IsSuperAdmin {
		s.cfg.Access.Denied(r.Context(), principal, access.Decision{
			Allow: false, Reason: access.ReasonMissingGrant, Key: access.KeyAccountManage,
			Detail: "is_super_admin is reserved for bootstrap/CLI",
		}, access.Resource{TenantID: tenantID, Type: "account"})
		writeIdentityError(w, http.StatusForbidden, "super_admin_reserved",
			"is_super_admin is reserved for the bootstrap/CLI path and cannot be set through the account API")
		return
	}
	kind := strings.TrimSpace(body.Kind)
	if kind == "" {
		kind = string(botteam.AccountKindHuman)
	}
	record := store.AccountRecord{
		TenantID: tenantID, ID: uuid.New(),
		Username: strings.TrimSpace(body.Username), DisplayName: strings.TrimSpace(body.DisplayName),
		Kind: kind,
	}
	if record.DisplayName == "" {
		record.DisplayName = record.Username
	}
	domain := botteam.Account{
		ID: record.ID, Username: record.Username, DisplayName: record.DisplayName,
		Kind: botteam.AccountKind(kind),
	}
	if err := domain.Validate(); err != nil {
		writeValidationError(w, err)
		return
	}
	password := body.Password
	if kind == string(botteam.AccountKindHuman) {
		if password == "" {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request", "a human account requires a password")
			return
		}
	}
	if kind == string(botteam.AccountKindBot) && password != "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "a bot account uses a bot-bound API key, not a password")
		return
	}
	if kind == string(botteam.AccountKindService) && password != "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "a service account uses an account-level API key, not a password")
		return
	}
	if body.IssueKey && kind != string(botteam.AccountKindService) {
		writeIdentityError(w, http.StatusBadRequest, "issue_key_kind_mismatch",
			"issueKey is only supported for kind=service; human accounts use a password and bot-kind accounts issue keys through their Bot")
		return
	}
	if body.IssueKey && password != "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "a service account signs in with its key, not a password")
		return
	}
	var minted auth.MintedServiceKey
	if body.IssueKey {
		key, err := auth.MintServiceKey()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		minted = key
	}
	if password != "" {
		hash, err := auth.HashPassword(password)
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		record.PasswordHash = hash
	}
	var (
		created store.AccountRecord
		key     store.AccountAPIKey
		err     error
	)
	if body.IssueKey {
		created, key, err = s.cfg.Identity.CreateAccountWithAPIKeyAudited(r.Context(), record,
			uuid.New(), minted.Hash, minted.Prefix, "initial", principal.AccountID, principal.IsSuperAdmin)
	} else {
		created, err = s.cfg.Identity.CreateAccountAudited(r.Context(), record, principal.AccountID)
	}
	if err != nil {
		// The inline Bot path names the collided field; the account form needs
		// the same precision to attach the message to the username input.
		if errors.Is(err, store.ErrConflict) {
			message := "username " + record.Username + " is already taken in this tenant"
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": message, "code": "username_taken",
				"fields": []botteam.FieldError{{
					Field: "username", Code: "username_taken", Message: message,
				}},
			})
			return
		}
		writeStoreError(w, err)
		return
	}
	if principal.IsSuperAdmin && !body.IssueKey {
		// The issueKey branch records this action inside the account+key
		// transaction; auditing it again here would be a second, non-atomic row.
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "account.create", map[string]any{
			"target_account_id": created.ID.String(), "kind": created.Kind,
			"issue_key": false,
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventAccounts)
	answer := map[string]any{"account": accountViewOf(created)}
	if body.IssueKey {
		answer["key"] = accountKeyViewOf(key)
		answer["plaintext"] = minted.Plaintext
		answer["notice"] = "this key is shown once; it cannot be read again"
	}
	writeJSON(w, http.StatusCreated, answer)
}

// accountKeyView is the metadata projection of one service credential. It
// never carries the hash or plaintext.
type accountKeyView struct {
	KeyID      string     `json:"keyId"`
	Prefix     string     `json:"prefix"`
	AccountID  string     `json:"accountId"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"createdAt"`
	RevokedAt  *time.Time `json:"revokedAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

func accountKeyViewOf(key store.AccountAPIKey) accountKeyView {
	return accountKeyView{
		KeyID: key.KeyID.String(), Prefix: key.Prefix, AccountID: key.AccountID.String(),
		Label: key.Label, CreatedAt: key.CreatedAt.UTC(),
		RevokedAt: key.RevokedAt, LastUsedAt: key.LastUsedAt,
	}
}

// requireHumanSession gates account-key management to a browser session. A
// machine credential (Bot key or account-level service key) must never mint or
// manage another account key: the key would outlive the Harness/account
// narrowing it authenticated under. This is intentionally stricter than
// account.manage: permission is necessary, not sufficient.
func (s *Server) requireHumanSession(w http.ResponseWriter, r *http.Request) bool {
	edge, ok := auth.PrincipalFromContext(r.Context())
	if !ok || !edge.IsHuman() {
		writeIdentityError(w, http.StatusForbidden, "human_session_required",
			"account keys are managed by a human browser session; API keys cannot create, list or revoke account keys")
		return false
	}
	return true
}

// serviceAccount resolves the account-key target. The account-key surface is
// only for kind=service: a bot-kind account's credentials live on its Bot.
func (s *Server) serviceAccount(w http.ResponseWriter, r *http.Request, tenantID, accountID uuid.UUID) (store.AccountRecord, bool) {
	account, err := s.cfg.Identity.GetAccount(r.Context(), tenantID, accountID)
	if err != nil {
		writeStoreError(w, err)
		return store.AccountRecord{}, false
	}
	if account.Kind != string(botteam.AccountKindService) {
		writeIdentityError(w, http.StatusBadRequest, "account_kind_not_service",
			"account-level keys are only issued to kind=service; a bot-kind account issues keys through its Bot")
		return store.AccountRecord{}, false
	}
	return account, true
}

func (s *Server) listAccountKeys(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	if !s.requireHumanSession(w, r) {
		return
	}
	_, tenantID, ok := s.requireKey(w, r, access.KeyAccountManage)
	if !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	if _, ok := s.serviceAccount(w, r, tenantID, accountID); !ok {
		return
	}
	keys, err := s.cfg.Identity.ListAccountAPIKeys(r.Context(), tenantID, accountID, maxIdentityPageLimit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	views := make([]accountKeyView, 0, len(keys))
	for _, key := range keys {
		views = append(views, accountKeyViewOf(key))
	}
	writeJSON(w, http.StatusOK, map[string]any{"accountId": accountID.String(), "keys": views})
}

type issueAccountKeyRequest struct {
	Label string `json:"label"`
}

func (s *Server) issueAccountKey(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	if !s.requireHumanSession(w, r) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyAccountManage)
	if !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	account, ok := s.serviceAccount(w, r, tenantID, accountID)
	if !ok {
		return
	}
	if account.DisabledAt != nil {
		writeIdentityError(w, http.StatusConflict, "account_disabled",
			"a disabled account cannot receive a credential")
		return
	}
	var body issueAccountKeyRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	minted, err := auth.MintServiceKey()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	key, err := s.cfg.Identity.CreateAccountAPIKeyAudited(r.Context(), tenantID, uuid.New(), minted.Hash,
		minted.Prefix, accountID, strings.TrimSpace(body.Label), principal.AccountID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventAccounts)
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":       accountKeyViewOf(key),
		"plaintext": minted.Plaintext,
		"notice":    "this key is shown once; it cannot be read again",
	})
}

func (s *Server) revokeAccountKey(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	if !s.requireHumanSession(w, r) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyAccountManage)
	if !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	if _, ok := s.serviceAccount(w, r, tenantID, accountID); !ok {
		return
	}
	keyID, ok := pathUUID(w, r, "keyId", "invalid_key_id")
	if !ok {
		return
	}
	key, err := s.cfg.Identity.GetAccountAPIKey(r.Context(), tenantID, keyID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// A key of another account answers exactly like a missing one.
	if key.AccountID != accountID {
		writeIdentityError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	key, err = s.cfg.Identity.RevokeAccountAPIKeyAudited(r.Context(), tenantID, keyID, principal.AccountID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventAccounts)
	writeJSON(w, http.StatusOK, map[string]any{
		"accountId": accountID.String(), "keyId": key.KeyID.String(), "revoked": true,
	})
}

func (s *Server) getAccount(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	if _, _, ok := s.requireKey(w, r, access.KeyAccountRead); !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	tenantID, _ := tenantFrom(w, r)
	record, err := s.cfg.Identity.GetAccount(r.Context(), tenantID, accountID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	groups, err := s.cfg.Identity.ListPermissionGroupsForAccount(r.Context(), tenantID, accountID, maxIdentityPageLimit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	groupViews := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		groupViews = append(groupViews, map[string]any{
			"groupId": group.ID.String(), "name": group.Name, "builtin": group.Builtin,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"account": accountViewOf(record),
		"groups":  groupViews,
	})
}

// accountUpdateRequest is the PATCH body (change keel-admin-parity). DisplayName
// is a pointer so "field absent" is a 400 rather than a silent no-op: a caller
// that believes it renamed an account must never get a 200 for sending nothing.
// Unknown fields are refused by decodeBody's DisallowUnknownFields, which is
// also what keeps username/kind/isSuperAdmin out of this route.
type accountUpdateRequest struct {
	DisplayName *string `json:"displayName"`
}

// updateAccount is PATCH /v1/accounts/{id}. Display name is the only writable
// field: username is the login identity (and uniquely indexed), kind decides
// which credential a row may hold, and isSuperAdmin is a bootstrap fact. The
// write is deliberately not a CAS — see the change's design.md.
func (s *Server) updateAccount(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyAccountManage)
	if !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	var body accountUpdateRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	current, err := s.cfg.Identity.GetAccount(r.Context(), tenantID, accountID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// Validate the new name through the same domain object the create path
	// uses, so absent, empty and whitespace-only names all answer the identical
	// field code (missing_display_name) instead of a second, drifting message.
	// Only displayName participates: the other three facts are filled from the
	// stored row and are not written.
	requested := ""
	if body.DisplayName != nil {
		requested = *body.DisplayName
	}
	domain := botteam.Account{
		ID: current.ID, Username: current.Username,
		DisplayName: requested, Kind: botteam.AccountKind(current.Kind),
	}
	if err := domain.Validate(); err != nil {
		writeValidationError(w, err)
		return
	}
	record, err := s.cfg.Identity.UpdateAccountDisplayNameAudited(
		r.Context(), tenantID, accountID, domain.Normalized().DisplayName, principal.AccountID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if principal.IsSuperAdmin {
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "account.rename", map[string]any{
			"target_account_id": record.ID.String(), "display_name": record.DisplayName,
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventAccounts)
	writeJSON(w, http.StatusOK, map[string]any{"account": accountViewOf(record)})
}

type accountStateRequest struct {
	Disabled *bool  `json:"disabled"`
	Reason   string `json:"reason"`
}

func (s *Server) setAccountDisabled(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyAccountManage)
	if !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	var body accountStateRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if body.Disabled == nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "disabled is required")
		return
	}
	record, err := s.cfg.Identity.DisableAccountAudited(r.Context(), tenantID, accountID,
		principal.AccountID, *body.Disabled, strings.TrimSpace(body.Reason))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if principal.IsSuperAdmin {
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "account.disable", map[string]any{
			"target_account_id": accountID.String(), "disabled": *body.Disabled,
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventAccounts)
	writeJSON(w, http.StatusOK, map[string]any{"account": accountViewOf(record)})
}

type passwordResetRequest struct {
	Password string `json:"password"`
}

func (s *Server) resetAccountPassword(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyAccountCredentialReset)
	if !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	var body passwordResetRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if body.Password == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "password is required")
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	target, err := s.cfg.Identity.GetAccount(r.Context(), tenantID, accountID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if target.Kind != string(botteam.AccountKindHuman) {
		writeIdentityError(w, http.StatusBadRequest, "account_kind_password_forbidden",
			"bot and service accounts authenticate with keys and have no password to reset")
		return
	}
	// A super admin credential is deployment-level: an ordinary administrator
	// (even a tenant admin) must not reset it and take the account over. The
	// local CLI stays the recovery path.
	if target.IsSuperAdmin && !principal.IsSuperAdmin {
		s.cfg.Access.Denied(r.Context(), principal, access.Decision{
			Allow: false, Reason: access.ReasonMissingGrant, Key: access.KeyAccountCredentialReset,
			Detail: "only a super admin can reset a super admin credential",
		}, access.Resource{TenantID: tenantID, Type: "account", ID: accountID.String()})
		writeIdentityError(w, http.StatusForbidden, "super_admin_protected",
			"a super admin credential can only be reset by a super admin (or the local CLI)")
		return
	}
	// The reset is the CLI reset semantics over HTTP: a password.reset event (not
	// password.changed) revokes every live session and makes the next login
	// require a password change.
	if _, err := s.cfg.Identity.ResetAccountPasswordByID(r.Context(), tenantID, accountID, hash, principal.AccountID); err != nil {
		writeStoreError(w, err)
		return
	}
	if principal.IsSuperAdmin {
		if err := s.cfg.Access.AuditSuperAdmin(r.Context(), principal, "account.password_reset", map[string]any{
			"target_account_id": accountID.String(),
		}); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	s.identityChanged(tenantID, IdentityEventAccounts)
	writeJSON(w, http.StatusOK, map[string]any{
		"accountId": accountID.String(), "passwordChanged": true,
		"mustChangePassword": true, "sessionsRevoked": true,
	})
}

func (s *Server) listAccountGroups(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	if _, _, ok := s.requireKey(w, r, access.KeyAccountRead); !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	tenantID, _ := tenantFrom(w, r)
	if _, err := s.cfg.Identity.GetAccount(r.Context(), tenantID, accountID); err != nil {
		writeStoreError(w, err)
		return
	}
	groups, err := s.cfg.Identity.ListPermissionGroupsForAccount(r.Context(), tenantID, accountID, maxIdentityPageLimit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	views := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		views = append(views, map[string]any{
			"groupId": group.ID.String(), "name": group.Name, "builtin": group.Builtin,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"accountId": accountID.String(), "groups": views})
}

type accountGroupRequest struct {
	GroupID string `json:"groupId"`
}

func (s *Server) addAccountGroup(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyAccountPermissionGrant)
	if !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	var body accountGroupRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	groupID, err := uuid.Parse(strings.TrimSpace(body.GroupID))
	if err != nil || groupID == uuid.Nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_group_id", "groupId must be a UUID")
		return
	}
	if _, err := s.cfg.Identity.GetAccount(r.Context(), tenantID, accountID); err != nil {
		writeStoreError(w, err)
		return
	}
	group, err := s.cfg.Identity.GetPermissionGroup(r.Context(), tenantID, groupID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.checkGroupGrantable(w, r, principal, tenantID, group); err != nil {
		return
	}
	created, err := s.cfg.Identity.AddPermissionGroupMember(r.Context(), tenantID, groupID, accountID, principal.AccountID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.cfg.Access.AuditGrant(r.Context(), tenantID, principal.AccountID, accountID,
		"grant", "group_membership", "", "", "ok", map[string]any{
			"group_id": groupID.String(), "group": group.Name, "created": created,
		}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventPermissions)
	writeJSON(w, http.StatusOK, map[string]any{
		"accountId": accountID.String(), "groupId": groupID.String(), "added": created,
	})
}

func (s *Server) removeAccountGroup(w http.ResponseWriter, r *http.Request) {
	if !s.identityReady(w) {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyAccountPermissionGrant)
	if !ok {
		return
	}
	accountID, ok := pathUUID(w, r, "id", "invalid_account_id")
	if !ok {
		return
	}
	groupID, ok := pathUUID(w, r, "groupId", "invalid_group_id")
	if !ok {
		return
	}
	group, err := s.cfg.Identity.GetPermissionGroup(r.Context(), tenantID, groupID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// Removing a membership revokes every grant the group confers; require the
	// same grant ⊆ own check as adding it.
	if err := s.checkGroupGrantable(w, r, principal, tenantID, group); err != nil {
		return
	}
	if err := s.cfg.Identity.RemovePermissionGroupMember(r.Context(), tenantID, groupID, accountID); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.cfg.Access.AuditGrant(r.Context(), tenantID, principal.AccountID, accountID,
		"revoke", "group_membership", "", "", "ok", map[string]any{"group_id": groupID.String()}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventPermissions)
	writeJSON(w, http.StatusOK, map[string]any{
		"accountId": accountID.String(), "groupId": groupID.String(), "removed": true,
	})
}

// checkGroupGrantable enforces grant ⊆ own for every grant a group carries
// before an account is put in it. A group with no grants is harmless.
func (s *Server) checkGroupGrantable(w http.ResponseWriter, r *http.Request, principal access.Principal, tenantID uuid.UUID, group store.PermissionGroupRecord) error {
	records, err := s.cfg.Identity.ListPermissionGroupGrants(r.Context(), tenantID, group.ID, maxIdentityPageLimit)
	if err != nil {
		writeStoreError(w, err)
		return err
	}
	proposed := make([]access.Grant, 0, len(records))
	for _, record := range records {
		key := strings.TrimSpace(record.PermissionKey)
		scope, err := access.ParseScope(record.Scope)
		if err != nil {
			writeIdentityError(w, http.StatusInternalServerError, "invalid_grant", err.Error())
			return err
		}
		proposed = append(proposed, access.Grant{Key: key, Scope: scope})
	}
	if err := s.cfg.Access.CanGrant(r.Context(), principal, proposed); err != nil {
		var rejection *access.GrantRejection
		reason := access.ReasonMissingGrant
		key := ""
		if errors.As(err, &rejection) {
			reason = rejection.Reason
			key = rejection.Key
		}
		s.cfg.Access.Denied(r.Context(), principal, access.Decision{
			Allow: false, Reason: reason, Key: key, Detail: err.Error(),
		}, access.Resource{TenantID: tenantID, Type: "permission_group", ID: group.ID.String()})
		body := map[string]any{
			"error":  "forbidden",
			"code":   "grant_exceeds_own",
			"reason": reason.String(),
		}
		if key != "" {
			body["key"] = key
		}
		writeJSON(w, http.StatusForbidden, body)
		return err
	}
	return nil
}

// writeValidationError renders botteam's field-level failures as a 400 with the
// stable codes, so a client can fix every field in one round.
func writeValidationError(w http.ResponseWriter, err error) {
	fields := botteam.FieldErrors(err)
	if fields == nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{
		"error":  err.Error(),
		"code":   "invalid_request",
		"fields": fields,
	})
}
