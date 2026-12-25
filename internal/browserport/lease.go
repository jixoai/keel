package browserport

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Lease policy. A lease is ephemeral: bounded idle TTL, bounded total lifetime,
// and never persisted. There is no durable lease across an adapter restart.
const (
	// DefaultLeaseTTL is the idle lifetime between heartbeats/commands.
	DefaultLeaseTTL = 5 * time.Minute
	// DefaultLeaseMaxLifetime bounds a lease's total life even with heartbeats,
	// so a leaked lease id cannot hold a profile forever.
	DefaultLeaseMaxLifetime = 60 * time.Minute
	// minLeaseTTL is the smallest accepted TTL; anything smaller is a config
	// mistake that would make leases unusably short.
	minLeaseTTL = 5 * time.Second
	// DefaultBusyRetryAfter is the profile_busy hint when the busy holder's
	// remaining TTL is unknown.
	DefaultBusyRetryAfter = 2 * time.Second
	// maxBusyRetryAfter bounds the retry hint.
	maxBusyRetryAfter = 30 * time.Second
	// maxLeaseIDBytes bounds inbound lease ids before any lookup.
	maxLeaseIDBytes = 128
)

// leaseKey is the single-active namespace: one tenant and profile identity.
// AccountID, BotID, session and plugin are recorded on the Lease and checked on
// lookup/release, but they are not part of the key: one profile must not be
// opened twice just because the caller's account id or plugin id differs.
type leaseKey struct {
	TenantID   string
	AccountRef AccountRef
	ProfileRef ProfileRef
}

func (k leaseKey) String() string {
	return k.TenantID + "|" + string(k.AccountRef) + "|" + string(k.ProfileRef)
}

// Lease is one active profile lease.
type Lease struct {
	leaseID   string
	key       leaseKey
	pluginID  string
	botID     string
	accountID string
	sessionID string
	toolCall  string
	createdAt time.Time
	at        time.Time // last activity
	expiresAt time.Time // idle deadline
	deadline  time.Time // absolute lifetime deadline
	state     LeaseState
}

// LeaseMinter produces lease ids. Tests inject a deterministic minter; the
// default is 128 random bits.
type LeaseMinter func() (string, error)

// NewLeaseID returns a random, opaque lease id.
func NewLeaseID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "lease-" + hex.EncodeToString(buf), nil
}

// LeaseEvent is one host-observable lease state transition that has no wire
// call of its own: idle/absolute expiry and adapter restart. Acquire, release,
// close and heartbeat are audited by the wire from their command results; the
// registry publishes only the transitions a caller cannot report.
type LeaseEvent struct {
	// At is the observation time that first noticed the transition.
	At     time.Time
	Reason LeaseState
	// Identity is the lease's recorded trusted invocation.
	LeaseID    string
	TenantID   string
	BotID      string
	AccountID  string
	SessionID  string
	ToolCallID string
	PluginID   string
	AccountRef AccountRef
	ProfileRef ProfileRef
}

// LeaseEventSink receives lease transitions. A sink is invoked after the
// registry lock is released; it must not call back into the registry.
type LeaseEventSink func(LeaseEvent)

// LeaseEventDrainer is the adapter capability the host wire uses to collect
// lease transitions for audit without writing the audit ledger while the
// adapter holds its own lock. An adapter that owns leases MUST implement it;
// Peek must not remove events, and Ack removes only events whose audit row was
// already written. The mock also sweeps its clock on peek so natural expiry is
// observable without a command.
type LeaseEventDrainer interface {
	// PeekLeaseEvents returns a snapshot of the queued transition events in
	// order. It may also advance the adapter's clock-based expiry check.
	PeekLeaseEvents() []LeaseEvent
	// AckLeaseEvents removes the first count events after their audit rows
	// were written. A count <= 0 is a no-op; a count beyond the queue clears it.
	AckLeaseEvents(count int)
}

// LeaseRegistry owns the single-active lease invariant. It is safe for
// concurrent use.
type LeaseRegistry struct {
	mu     sync.Mutex
	now    func() time.Time
	mint   LeaseMinter
	ttl    time.Duration
	maxAge time.Duration
	active map[string]*Lease   // by lease id
	byKey  map[leaseKey]*Lease // by profile identity; no string concatenation
	sink   LeaseEventSink
}

// SetEventSink installs the expiry/lost observer. Nil removes it.
func (r *LeaseRegistry) SetEventSink(sink LeaseEventSink) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sink = sink
}

// NewLeaseRegistry builds a registry. ttl <= 0 uses DefaultLeaseTTL; maxAge <= 0
// uses DefaultLeaseMaxLifetime (and must be >= ttl).
func NewLeaseRegistry(now func() time.Time, mint LeaseMinter, ttl, maxAge time.Duration) *LeaseRegistry {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	if mint == nil {
		mint = NewLeaseID
	}
	if ttl <= 0 {
		ttl = DefaultLeaseTTL
	}
	if ttl < minLeaseTTL {
		ttl = minLeaseTTL
	}
	if maxAge <= 0 {
		maxAge = DefaultLeaseMaxLifetime
	}
	if maxAge < ttl {
		maxAge = ttl
	}
	return &LeaseRegistry{
		now:    now,
		mint:   mint,
		ttl:    ttl,
		maxAge: maxAge,
		active: make(map[string]*Lease),
		byKey:  make(map[leaseKey]*Lease),
	}
}

// Acquire takes the single active lease for key. It returns the lease and nil
// on success; an existing live lease yields profile_busy with retryAfterMs.
// A lease that has passed its idle or absolute deadline is expired first, so a
// stale holder never blocks a new caller forever.
func (r *LeaseRegistry) Acquire(inv Invocation, accountRef AccountRef, profileRef ProfileRef) (*Lease, *Error) {
	if err := inv.Validate(); err != nil {
		return nil, err
	}
	if err := accountRef.Validate(); err != nil {
		return nil, err
	}
	if err := profileRef.Validate(); err != nil {
		return nil, err
	}
	key := leaseKey{
		TenantID: inv.TenantID, AccountRef: accountRef, ProfileRef: profileRef,
	}
	r.mu.Lock()
	at := r.now()
	expired := r.expireLocked(at)
	if existing, ok := r.byKey[key]; ok {
		remaining := existing.expiresAt.Sub(at)
		if remaining > maxBusyRetryAfter {
			remaining = maxBusyRetryAfter
		}
		if remaining < time.Millisecond {
			remaining = time.Millisecond
		}
		sink := r.sink
		r.mu.Unlock()
		emitLeaseEvents(sink, expired)
		return nil, &Error{
			Code:         CodeProfileBusy,
			Message:      "the profile already has an active lease",
			Retryable:    true,
			RetryAfterMs: remaining.Milliseconds(),
		}
	}
	leaseID, err := r.mint()
	if err != nil {
		sink := r.sink
		r.mu.Unlock()
		emitLeaseEvents(sink, expired)
		return nil, &Error{Code: CodeAdapterUnavailable, Message: "the lease id could not be generated"}
	}
	lease := &Lease{
		leaseID:   leaseID,
		key:       key,
		pluginID:  inv.PluginID,
		botID:     inv.BotID,
		accountID: inv.AccountID,
		sessionID: inv.SessionID,
		toolCall:  inv.ToolCallID,
		createdAt: at,
		at:        at,
		expiresAt: at.Add(r.ttl),
		deadline:  at.Add(r.maxAge),
		state:     LeaseActive,
	}
	r.active[leaseID] = lease
	r.byKey[key] = lease
	sink := r.sink
	r.mu.Unlock()
	emitLeaseEvents(sink, expired)
	return lease, nil
}

// validateLeaseQuery checks the caller binding and lease id shape before any
// registry lookup. It performs no locking.
func validateLeaseQuery(inv Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID string) *Error {
	if err := inv.Validate(); err != nil {
		return err
	}
	if err := accountRef.Validate(); err != nil {
		return err
	}
	if err := profileRef.Validate(); err != nil {
		return err
	}
	if leaseID == "" || len(leaseID) > maxLeaseIDBytes {
		return &Error{Code: CodeLeaseLost, Message: "the lease id is missing or malformed"}
	}
	return nil
}

// Lookup returns the live lease for an id belonging to the caller's exact
// binding. An unknown id, a released/expired lease, or a lease of another
// tenant/account/session is lease_lost; a lease presented with different refs
// is policy_denied. The returned lease is a snapshot copy.
func (r *LeaseRegistry) Lookup(inv Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID string) (LeaseInfo, *Error) {
	if typed := validateLeaseQuery(inv, accountRef, profileRef, leaseID); typed != nil {
		return LeaseInfo{}, typed
	}
	r.mu.Lock()
	at := r.now()
	expired := r.expireLocked(at)
	sink := r.sink
	info, typed := r.lookupLocked(inv, accountRef, profileRef, leaseID)
	r.mu.Unlock()
	emitLeaseEvents(sink, expired)
	return info, typed
}

// lookupLocked implements Lookup with the registry lock already held. The
// caller expires stale leases and emits their events after unlocking; keeping
// the lookup lock-free of the clock makes that ordering explicit.
func (r *LeaseRegistry) lookupLocked(inv Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID string) (LeaseInfo, *Error) {
	lease, ok := r.active[leaseID]
	if !ok {
		return LeaseInfo{}, &Error{Code: CodeLeaseLost, Message: "the lease is not active"}
	}
	if lease.state != LeaseActive {
		return LeaseInfo{}, &Error{Code: CodeLeaseLost, Message: "the lease is no longer active"}
	}
	if lease.key.TenantID != inv.TenantID || lease.accountID != inv.AccountID ||
		lease.botID != inv.BotID || lease.pluginID != inv.PluginID ||
		lease.sessionID != inv.SessionID {
		return LeaseInfo{}, &Error{Code: CodePolicyDenied, Message: "the lease belongs to another tenant, Bot, account, plugin or session"}
	}
	if lease.key.AccountRef != accountRef || lease.key.ProfileRef != profileRef {
		return LeaseInfo{}, &Error{Code: CodePolicyDenied, Message: "the lease belongs to another profile binding"}
	}
	return lease.info(), nil
}

// Touch records activity on a live lease and renews its idle deadline. It
// returns the refreshed info or the typed loss reason.
func (r *LeaseRegistry) Touch(inv Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID string) (LeaseInfo, *Error) {
	if typed := validateLeaseQuery(inv, accountRef, profileRef, leaseID); typed != nil {
		return LeaseInfo{}, typed
	}
	r.mu.Lock()
	at := r.now()
	expired := r.expireLocked(at)
	if _, typed := r.lookupLocked(inv, accountRef, profileRef, leaseID); typed != nil {
		sink := r.sink
		r.mu.Unlock()
		emitLeaseEvents(sink, expired)
		return LeaseInfo{}, typed
	}
	lease := r.active[leaseID]
	// Renewal never extends past the absolute lifetime.
	expires := at.Add(r.ttl)
	if expires.After(lease.deadline) {
		expires = lease.deadline
	}
	if !expires.After(at) {
		expired = append(expired, leaseEventOf(lease, LeaseLost, at))
		r.releaseLocked(lease, LeaseLost)
		sink := r.sink
		r.mu.Unlock()
		emitLeaseEvents(sink, expired)
		return LeaseInfo{}, &Error{Code: CodeLeaseLost, Message: "the lease has reached its maximum lifetime"}
	}
	lease.at = at
	lease.expiresAt = expires
	sink := r.sink
	r.mu.Unlock()
	emitLeaseEvents(sink, expired)
	return lease.info(), nil
}

// Live reports whether leaseID is still an active lease after expiring idle
// and absolute deadlines. Evidence refs are readable only while their producing
// lease is live.
func (r *LeaseRegistry) Live(leaseID string) bool {
	if leaseID == "" {
		return false
	}
	r.mu.Lock()
	expired := r.expireLocked(r.now())
	sink := r.sink
	_, ok := r.active[leaseID]
	r.mu.Unlock()
	emitLeaseEvents(sink, expired)
	return ok
}

// Release drops a lease. It is idempotent: an unknown or already released id
// still returns the same released state, never an error. A lease of another
// binding is policy_denied, so a caller cannot release someone else's profile.
func (r *LeaseRegistry) Release(inv Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID string) (LeaseInfo, *Error) {
	if err := inv.Validate(); err != nil {
		return LeaseInfo{}, err
	}
	if err := accountRef.Validate(); err != nil {
		return LeaseInfo{}, err
	}
	if err := profileRef.Validate(); err != nil {
		return LeaseInfo{}, err
	}
	if leaseID == "" || len(leaseID) > maxLeaseIDBytes {
		return LeaseInfo{}, &Error{Code: CodeLeaseLost, Message: "the lease id is missing or malformed"}
	}
	r.mu.Lock()
	at := r.now()
	existing, existed := r.active[leaseID]
	expired := r.expireLocked(at)
	lease, ok := r.active[leaseID]
	if !ok {
		sink := r.sink
		r.mu.Unlock()
		emitLeaseEvents(sink, expired)
		// An id that was live and just expired/lost is not an idempotent
		// release: reporting "released" here would fabricate a transition that
		// never happened.
		if existed && (existing.state == LeaseExpired || existing.state == LeaseLost) {
			return LeaseInfo{}, &Error{Code: CodeLeaseLost, Message: "the lease is no longer active"}
		}
		// Idempotent: the binding is identical by construction, and a second
		// release of this id cannot distinguish "already released" from
		// "never issued". Neither is a security question.
		return LeaseInfo{
			LeaseID: leaseID, TenantID: inv.TenantID, BotID: inv.BotID,
			AccountID: inv.AccountID, SessionID: inv.SessionID,
			AccountRef: accountRef, ProfileRef: profileRef,
			State: LeaseReleased,
		}, nil
	}
	if lease.key.TenantID != inv.TenantID || lease.accountID != inv.AccountID ||
		lease.botID != inv.BotID || lease.pluginID != inv.PluginID ||
		lease.sessionID != inv.SessionID ||
		lease.key.AccountRef != accountRef || lease.key.ProfileRef != profileRef {
		sink := r.sink
		r.mu.Unlock()
		emitLeaseEvents(sink, expired)
		return LeaseInfo{}, &Error{Code: CodePolicyDenied, Message: "the lease belongs to another binding"}
	}
	r.releaseLocked(lease, LeaseReleased)
	info := lease.info()
	sink := r.sink
	r.mu.Unlock()
	emitLeaseEvents(sink, expired)
	return info, nil
}

// Restart invalidates every lease, as an adapter process restart does. It
// returns the number of leases lost. A restart never replays an in-flight
// side effect.
func (r *LeaseRegistry) Restart() int {
	r.mu.Lock()
	at := r.now()
	count := 0
	var events []LeaseEvent
	for _, lease := range r.active {
		if lease.state == LeaseActive {
			lease.state = LeaseLost
			events = append(events, leaseEventOf(lease, LeaseLost, at))
			count++
		}
	}
	r.active = make(map[string]*Lease)
	r.byKey = make(map[leaseKey]*Lease)
	sink := r.sink
	r.mu.Unlock()
	emitLeaseEvents(sink, events)
	return count
}

// Sweep expires idle and absolute deadlines at at and returns the observed
// transitions. It lets a host scheduler audit natural expiry even when no
// command arrives; the returned events must be emitted outside the lock (the
// wire's adapter drainer owns that path). A second sweep after a transition is
// a no-op because the lease was removed.
func (r *LeaseRegistry) Sweep(at time.Time) []LeaseEvent {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.expireLocked(at)
}

// expireLocked marks expired leases lost and frees their keys. It runs on every
// lookup/acquisition so no background goroutine is needed. It returns the
// transitions for the caller to publish after releasing the lock.
func (r *LeaseRegistry) expireLocked(at time.Time) []LeaseEvent {
	var events []LeaseEvent
	for _, lease := range r.active {
		if lease.state != LeaseActive {
			continue
		}
		if at.After(lease.expiresAt) || at.After(lease.deadline) {
			state := LeaseExpired
			if at.After(lease.deadline) {
				state = LeaseLost
			}
			events = append(events, leaseEventOf(lease, state, at))
			r.releaseLocked(lease, state)
		}
	}
	return events
}

// leaseEventOf snapshots a lease's identity before releaseLocked deletes it.
func leaseEventOf(lease *Lease, state LeaseState, at time.Time) LeaseEvent {
	return LeaseEvent{
		At:         at,
		Reason:     state,
		LeaseID:    lease.leaseID,
		TenantID:   lease.key.TenantID,
		BotID:      lease.botID,
		AccountID:  lease.accountID,
		SessionID:  lease.sessionID,
		ToolCallID: lease.toolCall,
		PluginID:   lease.pluginID,
		AccountRef: lease.key.AccountRef,
		ProfileRef: lease.key.ProfileRef,
	}
}

// emitLeaseEvents invokes a captured sink outside the registry lock.
func emitLeaseEvents(sink LeaseEventSink, events []LeaseEvent) {
	if sink == nil {
		return
	}
	for _, event := range events {
		sink(event)
	}
}

// releaseLocked removes a lease from both indexes.
func (r *LeaseRegistry) releaseLocked(lease *Lease, state LeaseState) {
	lease.state = state
	delete(r.active, lease.leaseID)
	if current, ok := r.byKey[lease.key]; ok && current == lease {
		delete(r.byKey, lease.key)
	}
}

// info returns a non-secret snapshot of the lease.
func (l *Lease) info() LeaseInfo {
	return LeaseInfo{
		LeaseID: l.leaseID, TenantID: l.key.TenantID, PluginID: l.pluginID, BotID: l.botID,
		AccountID: l.accountID, SessionID: l.sessionID,
		AccountRef: l.key.AccountRef, ProfileRef: l.key.ProfileRef,
		CreatedAt: l.createdAt, ExpiresAt: l.expiresAt, State: l.state,
	}
}

// ID returns the opaque lease id.
func (l *Lease) ID() string { return l.leaseID }

// Key describes the lease namespace without exposing the refs' meaning.
func (l *Lease) Key() string { return l.key.String() }
