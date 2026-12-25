package store

// Notification delivery device store coverage (change keel-notify-devices,
// #349 stage 1). The exercise functions run against both dialects: the SQLite
// wrappers always run, and the PostgreSQL wrappers run when KEEL_TEST_DSN
// names a database. They pin the four upsert branches, the rebind and re-enable
// rules, idempotence, keyset pagination, account/tenant isolation and disable
// idempotence.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func notificationDeviceTestTimes() (base time.Time) {
	return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
}

func notificationDeviceRecord(tenant, account uuid.UUID, deviceID, endpoint string, at time.Time) NotificationDeviceRecord {
	return NotificationDeviceRecord{
		TenantID: tenant, AccountID: account, DeviceID: deviceID, Platform: "web",
		Endpoint: endpoint, P256DH: "p256dh-material", Auth: "auth-material",
		UserAgent: "Chrome on macOS", Label: "Chrome", CreatedAt: at, LastSeenAt: at,
	}
}

func mustUpsertNotificationDevice(t *testing.T, st *Store, record NotificationDeviceRecord) NotificationDeviceRecord {
	t.Helper()
	stored, err := st.UpsertNotificationDevice(context.Background(), record)
	if err != nil {
		t.Fatalf("upsert %s: %v", record.DeviceID, err)
	}
	return stored
}

func mustListNotificationDevices(t *testing.T, st *Store, tenant, account uuid.UUID, includeDisabled bool) []NotificationDeviceRecord {
	t.Helper()
	records, cursor, err := st.ListNotificationDevices(context.Background(), tenant, account, includeDisabled, nil, 100)
	if err != nil {
		t.Fatalf("list notification devices: %v", err)
	}
	if cursor != "" {
		t.Fatalf("unexpected cursor on a short list: %q", cursor)
	}
	return records
}

func exerciseNotificationDeviceUpsertBranches(t *testing.T, st *Store) {
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "notify-devices-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account1, account2 := uuid.New(), uuid.New()
	base := notificationDeviceTestTimes()

	// Branch 4: first subscribe inserts the row with defaults.
	first := mustUpsertNotificationDevice(t, st, notificationDeviceRecord(
		tenant, account1, "device-a", "https://push.example/one", base))
	if first.AccountID != account1 || first.Platform != "web" || first.DisabledAt != nil {
		t.Fatalf("first subscribe = %+v", first)
	}
	if len(mustListNotificationDevices(t, st, tenant, account1, true)) != 1 {
		t.Fatal("first subscribe did not leave exactly one row")
	}

	// Branch 3 + idempotence: the same device re-subscribes. One row, created_at
	// preserved, last_seen_at bumped, and a changed UA/label is written.
	secondAt := base.Add(time.Minute)
	repeat := notificationDeviceRecord(tenant, account1, "device-a", "https://push.example/one", base)
	repeat.LastSeenAt = secondAt
	repeat.Label = "Chrome stable"
	repeated := mustUpsertNotificationDevice(t, st, repeat)
	if !repeated.CreatedAt.Equal(base) || !repeated.LastSeenAt.Equal(secondAt) {
		t.Fatalf("repeat timestamps = created:%v last:%v", repeated.CreatedAt, repeated.LastSeenAt)
	}
	if repeated.Label != "Chrome stable" {
		t.Fatalf("repeat label = %q", repeated.Label)
	}
	rows := mustListNotificationDevices(t, st, tenant, account1, true)
	if len(rows) != 1 {
		t.Fatalf("repeat left %d rows, want 1", len(rows))
	}

	// Branch 2: the same physical endpoint with a new device id and a different
	// account re-keys that row to the newest subscriber and keeps created_at.
	rebind := notificationDeviceRecord(tenant, account2, "device-b", "https://push.example/one", base.Add(2*time.Minute))
	rebind.LastSeenAt = base.Add(2 * time.Minute)
	rebound := mustUpsertNotificationDevice(t, st, rebind)
	if rebound.DeviceID != "device-b" || rebound.AccountID != account2 {
		t.Fatalf("endpoint rebind = %+v", rebound)
	}
	if !rebound.CreatedAt.Equal(base) {
		t.Fatalf("endpoint rebind created_at = %v, want %v", rebound.CreatedAt, base)
	}
	if got := mustListNotificationDevices(t, st, tenant, account1, true); len(got) != 0 {
		t.Fatalf("old account still sees %d devices after rebind", len(got))
	}
	if got := mustListNotificationDevices(t, st, tenant, account2, true); len(got) != 1 || got[0].DeviceID != "device-b" {
		t.Fatalf("new account list = %+v", got)
	}

	// Branch 3 with a rotated endpoint: same device id, new endpoint.
	rotated := notificationDeviceRecord(tenant, account2, "device-b", "https://push.example/two", base.Add(3*time.Minute))
	rotated.LastSeenAt = base.Add(3 * time.Minute)
	rotatedRow := mustUpsertNotificationDevice(t, st, rotated)
	if rotatedRow.Endpoint != "https://push.example/two" || !rotatedRow.CreatedAt.Equal(base) {
		t.Fatalf("endpoint rotation = %+v", rotatedRow)
	}

	// Branch 1: the device identity exists and the presented endpoint belongs to
	// another row. The endpoint row is deleted and the device row adopts the
	// endpoint; exactly one row keeps that endpoint.
	otherEndpoint := notificationDeviceRecord(tenant, account2, "device-c", "https://push.example/three", base.Add(4*time.Minute))
	otherEndpoint.LastSeenAt = base.Add(4 * time.Minute)
	otherRow := mustUpsertNotificationDevice(t, st, otherEndpoint)
	merge := notificationDeviceRecord(tenant, account2, "device-c", "https://push.example/two", base.Add(5*time.Minute))
	merge.LastSeenAt = base.Add(5 * time.Minute)
	mergedRow := mustUpsertNotificationDevice(t, st, merge)
	if mergedRow.DeviceID != "device-c" || mergedRow.Endpoint != "https://push.example/two" {
		t.Fatalf("both-rows merge = %+v", mergedRow)
	}
	if !mergedRow.CreatedAt.Equal(otherRow.CreatedAt) {
		t.Fatalf("both-rows merge created_at = %v, want %v", mergedRow.CreatedAt, otherRow.CreatedAt)
	}
	rows = mustListNotificationDevices(t, st, tenant, account2, true)
	if len(rows) != 1 || rows[0].DeviceID != "device-c" || rows[0].Endpoint != "https://push.example/two" {
		t.Fatalf("after both-rows merge = %+v", rows)
	}

	// Re-subscribe re-enables a disabled row and preserves created_at.
	disabled := base.Add(10 * time.Minute)
	if _, err := st.DisableNotificationDevice(ctx, tenant, account2, "device-c", disabled, "user"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	reenable := notificationDeviceRecord(tenant, account2, "device-c", "https://push.example/two", base.Add(11*time.Minute))
	reenable.LastSeenAt = base.Add(11 * time.Minute)
	reenabled := mustUpsertNotificationDevice(t, st, reenable)
	if reenabled.DisabledAt != nil || reenabled.DisabledReason != "" {
		t.Fatalf("re-subscribe did not clear disabled: %+v", reenabled)
	}
	if !reenabled.CreatedAt.Equal(otherRow.CreatedAt) {
		t.Fatalf("re-subscribe created_at = %v, want %v", reenabled.CreatedAt, otherRow.CreatedAt)
	}

	// Tenant isolation: the same device id in another tenant is a separate row.
	otherTenant := uuid.New()
	if err := st.CreateTenant(ctx, otherTenant, "notify-devices-other-"+otherTenant.String()[:8]); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	mustUpsertNotificationDevice(t, st, notificationDeviceRecord(
		otherTenant, account1, "device-a", "https://push.example/one", base))
	foreign := mustListNotificationDevices(t, st, otherTenant, account1, true)
	if len(foreign) != 1 || foreign[0].TenantID != otherTenant {
		t.Fatalf("foreign tenant list = %+v", foreign)
	}
	if got := mustListNotificationDevices(t, st, tenant, account1, true); len(got) != 0 {
		t.Fatalf("original tenant sees the foreign row: %+v", got)
	}
}

func exerciseNotificationDeviceListPagination(t *testing.T, st *Store) {
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "notify-devices-page-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account := uuid.New()
	base := notificationDeviceTestTimes()
	var all []NotificationDeviceRecord
	for index := 0; index < 5; index++ {
		at := base.Add(time.Duration(index) * time.Minute)
		record := notificationDeviceRecord(tenant, account,
			fmt.Sprintf("device-%d", index), fmt.Sprintf("https://push.example/%d", index), at)
		record.LastSeenAt = at
		all = append(all, mustUpsertNotificationDevice(t, st, record))
	}
	// Disable the middle device so includeDisabled/active-only differ.
	disabledAt := base.Add(30 * time.Minute)
	disabled, err := st.DisableNotificationDevice(ctx, tenant, account, "device-2", disabledAt, "user")
	if err != nil {
		t.Fatalf("disable middle device: %v", err)
	}
	if disabled.DisabledAt == nil || disabled.DisabledReason != "user" {
		t.Fatalf("disabled row = %+v", disabled)
	}

	// Keyset pages: newest first, no duplicate and no gap; the last page has no
	// cursor.
	seen := map[string]bool{}
	var after *NotificationDeviceCursor
	pages := 0
	for {
		page, next, err := st.ListNotificationDevices(ctx, tenant, account, true, after, 2)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		if len(page) > 2 {
			t.Fatalf("page %d has %d rows, want <= 2", pages, len(page))
		}
		for _, row := range page {
			if seen[row.DeviceID] {
				t.Fatalf("device %s appeared twice", row.DeviceID)
			}
			seen[row.DeviceID] = true
		}
		pages++
		if next == "" {
			if len(page) != 1 {
				t.Fatalf("last page has %d rows, want 1", len(page))
			}
			break
		}
		cursor, err := DecodeNotificationDeviceCursor(next)
		if err != nil {
			t.Fatalf("decode cursor: %v", err)
		}
		after = &cursor
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(seen) != 5 {
		t.Fatalf("pagination saw %d devices, want 5", len(seen))
	}
	if pages != 3 {
		t.Fatalf("pagination made %d pages, want 3", pages)
	}
	// created_at DESC, device_id DESC: device-4 is newest.
	firstPage, _, err := st.ListNotificationDevices(ctx, tenant, account, true, nil, 1)
	if err != nil || len(firstPage) != 1 || firstPage[0].DeviceID != "device-4" {
		t.Fatalf("newest row = %+v err=%v", firstPage, err)
	}

	// activeOnly hides the disabled row; the default view keeps it.
	active := mustListNotificationDevices(t, st, tenant, account, false)
	if len(active) != 4 {
		t.Fatalf("active-only list = %d rows, want 4", len(active))
	}
	for _, row := range active {
		if row.DisabledAt != nil {
			t.Fatalf("active-only list contains disabled %s", row.DeviceID)
		}
	}
	// uuid.Nil is the all-accounts view used by the gated HTTP `all=1`.
	if got := mustListNotificationDevices(t, st, tenant, uuid.Nil, true); len(got) != 5 {
		t.Fatalf("all-accounts list = %d rows, want 5", len(got))
	}
}

func exerciseNotificationDeviceDisableIdempotence(t *testing.T, st *Store) {
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "notify-devices-disable-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account := uuid.New()
	base := notificationDeviceTestTimes()
	mustUpsertNotificationDevice(t, st, notificationDeviceRecord(
		tenant, account, "device-a", "https://push.example/one", base))

	firstAt := base.Add(time.Minute)
	first, err := st.DisableNotificationDevice(ctx, tenant, account, "device-a", firstAt, "user")
	if err != nil {
		t.Fatalf("disable: %v", err)
	}
	if first.DisabledAt == nil || !first.DisabledAt.Equal(firstAt) || first.DisabledReason != "user" {
		t.Fatalf("first disable = %+v", first)
	}
	// A second disable with another reason/time returns the original fact: the
	// row is the audit of why it stopped.
	secondAt := base.Add(2 * time.Minute)
	second, err := st.DisableNotificationDevice(ctx, tenant, account, "device-a", secondAt, "push_gone")
	if err != nil {
		t.Fatalf("repeat disable: %v", err)
	}
	if second.DisabledAt == nil || !second.DisabledAt.Equal(firstAt) || second.DisabledReason != "user" {
		t.Fatalf("repeat disable rewrote the row: %+v", second)
	}
	// A foreign account cannot see or disable the device: 404, not a silent
	// cross-account write.
	if _, err := st.DisableNotificationDevice(ctx, tenant, uuid.New(), "device-a", secondAt, "user"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign account disable err = %v, want ErrNotFound", err)
	}
	if _, err := st.DisableNotificationDevice(ctx, tenant, account, "missing", secondAt, "user"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device disable err = %v, want ErrNotFound", err)
	}
}

func exerciseNotificationDeviceConcurrentUpsert(t *testing.T, st *Store) {
	tenant := uuid.New()
	ctx := context.Background()
	if err := st.CreateTenant(ctx, tenant, "notify-devices-race-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account := uuid.New()
	base := notificationDeviceTestTimes()
	record := notificationDeviceRecord(tenant, account, "device-race", "https://push.example/race", base)

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for index := range errs {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, errs[index] = st.UpsertNotificationDevice(ctx, record)
		}(index)
	}
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("concurrent upsert %d: %v", index, err)
		}
	}
	rows := mustListNotificationDevices(t, st, tenant, account, true)
	if len(rows) != 1 || rows[0].DeviceID != "device-race" {
		t.Fatalf("concurrent upserts left %+v, want one row", rows)
	}
}

func exerciseNotificationDeviceTouchThrottle(t *testing.T, st *Store) {
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "notify-devices-touch-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account, otherAccount := uuid.New(), uuid.New()
	base := notificationDeviceTestTimes()
	mustUpsertNotificationDevice(t, st, notificationDeviceRecord(
		tenant, account, "device-a", "https://push.example/one", base))

	lastSeen := func() time.Time {
		t.Helper()
		rows := mustListNotificationDevices(t, st, tenant, account, true)
		if len(rows) != 1 {
			t.Fatalf("device rows = %d, want 1", len(rows))
		}
		return rows[0].LastSeenAt
	}
	touch := func(at time.Time, want bool) {
		t.Helper()
		wrote, err := st.TouchNotificationDeviceLastSeen(ctx, tenant, account, "device-a", at)
		if err != nil {
			t.Fatalf("touch at %v: %v", at, err)
		}
		if wrote != want {
			t.Fatalf("touch at %v wrote=%v, want %v", at, wrote, want)
		}
	}

	// Inside the five-minute window: no write.
	touch(base.Add(time.Minute), false)
	if got := lastSeen(); !got.Equal(base) {
		t.Fatalf("last_seen inside the window = %v, want %v", got, base)
	}
	// Exactly five minutes old is still inside the window: only strictly older
	// values are refreshed.
	touch(base.Add(5*time.Minute), false)
	if got := lastSeen(); !got.Equal(base) {
		t.Fatalf("last_seen at the boundary = %v, want %v", got, base)
	}
	// Past five minutes: one write.
	firstTouch := base.Add(5*time.Minute + time.Second)
	touch(firstTouch, true)
	if got := lastSeen(); !got.Equal(firstTouch) {
		t.Fatalf("last_seen after the first write = %v, want %v", got, firstTouch)
	}
	// Repeated touches inside the new window stay quiet.
	touch(base.Add(6*time.Minute), false)
	touch(base.Add(9*time.Minute), false)
	if got := lastSeen(); !got.Equal(firstTouch) {
		t.Fatalf("last_seen was rewritten inside the window: %v", got)
	}
	// Crossing another window writes again.
	secondTouch := base.Add(10*time.Minute + 2*time.Second)
	touch(secondTouch, true)
	if got := lastSeen(); !got.Equal(secondTouch) {
		t.Fatalf("last_seen after the second write = %v, want %v", got, secondTouch)
	}

	// A connection authenticated as another account must not move this row.
	wrote, err := st.TouchNotificationDeviceLastSeen(ctx, tenant, otherAccount, "device-a",
		base.Add(20*time.Minute))
	if err != nil {
		t.Fatalf("foreign-account touch: %v", err)
	}
	if wrote {
		t.Fatal("a foreign account moved another account's last_seen_at")
	}
	if got := lastSeen(); !got.Equal(secondTouch) {
		t.Fatalf("foreign-account touch rewrote last_seen: %v", got)
	}

	// A missing row (not subscribed yet) is not an error and writes nothing.
	wrote, err = st.TouchNotificationDeviceLastSeen(ctx, tenant, account, "missing",
		base.Add(20*time.Minute))
	if err != nil || wrote {
		t.Fatalf("missing-device touch wrote=%v err=%v", wrote, err)
	}

	// Another tenant cannot touch this device.
	otherTenant := uuid.New()
	if err := st.CreateTenant(ctx, otherTenant, "notify-devices-touch-other-"+otherTenant.String()[:8]); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	wrote, err = st.TouchNotificationDeviceLastSeen(ctx, otherTenant, account, "device-a",
		base.Add(20*time.Minute))
	if err != nil || wrote {
		t.Fatalf("foreign-tenant touch wrote=%v err=%v", wrote, err)
	}

	// Invalid identity arguments are rejected before any SQL.
	for name, call := range map[string]func() (bool, error){
		"nil tenant": func() (bool, error) {
			return st.TouchNotificationDeviceLastSeen(ctx, uuid.Nil, account, "device-a", base)
		},
		"nil account": func() (bool, error) {
			return st.TouchNotificationDeviceLastSeen(ctx, tenant, uuid.Nil, "device-a", base)
		},
		"empty id": func() (bool, error) { return st.TouchNotificationDeviceLastSeen(ctx, tenant, account, "", base) },
	} {
		if _, err := call(); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s err = %v, want ErrInvalid", name, err)
		}
	}
}

// exerciseNotificationDeviceActiveAndGone pins the delivery-target read and the
// 404/410 auto-disable (change keel-notify-devices #349 stage 3): only the
// account's active rows are targets, MarkNotificationDeviceGone is idempotent,
// never overwrites another reason, and a missing row is not an error.
func exerciseNotificationDeviceActiveAndGone(t *testing.T, st *Store) {
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "notify-devices-active-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account, otherAccount := uuid.New(), uuid.New()
	base := notificationDeviceTestTimes()
	mustUpsertNotificationDevice(t, st, notificationDeviceRecord(
		tenant, account, "device-a", "https://push.example/a", base))
	mustUpsertNotificationDevice(t, st, notificationDeviceRecord(
		tenant, account, "device-b", "https://push.example/b", base.Add(time.Minute)))
	mustUpsertNotificationDevice(t, st, notificationDeviceRecord(
		tenant, otherAccount, "device-x", "https://push.example/x", base))

	active, err := st.ListActiveNotificationDevices(ctx, tenant, account)
	if err != nil {
		t.Fatalf("list active: %v", err)
	}
	if len(active) != 2 || active[0].DeviceID != "device-b" || active[1].DeviceID != "device-a" {
		t.Fatalf("active list = %+v, want newest first device-b, device-a", active)
	}

	// A gone write disables the row and removes it from the target list.
	gone := base.Add(2 * time.Minute)
	if err := st.MarkNotificationDeviceGone(ctx, tenant, "device-b", gone); err != nil {
		t.Fatalf("mark gone: %v", err)
	}
	active, err = st.ListActiveNotificationDevices(ctx, tenant, account)
	if err != nil {
		t.Fatalf("list active after gone: %v", err)
	}
	if len(active) != 1 || active[0].DeviceID != "device-a" {
		t.Fatalf("active list after gone = %+v", active)
	}
	rows := mustListNotificationDevices(t, st, tenant, account, true)
	for _, row := range rows {
		if row.DeviceID != "device-b" {
			continue
		}
		if row.DisabledReason != "push_gone" || row.DisabledAt == nil ||
			!row.DisabledAt.Equal(gone) {
			t.Fatalf("gone row = %+v", row)
		}
	}

	// Idempotent: a second gone (a retried 410) keeps the first instant.
	if err := st.MarkNotificationDeviceGone(ctx, tenant, "device-b", gone.Add(time.Hour)); err != nil {
		t.Fatalf("second mark gone: %v", err)
	}
	for _, row := range mustListNotificationDevices(t, st, tenant, account, true) {
		if row.DeviceID == "device-b" && row.DisabledAt != nil && !row.DisabledAt.Equal(gone) {
			t.Fatalf("second gone rewrote disabled_at to %v", row.DisabledAt)
		}
	}

	// A gone write never overwrites an operator disable with its own reason.
	userAt := base.Add(3 * time.Minute)
	if _, err := st.DisableNotificationDevice(ctx, tenant, account, "device-a", userAt, "user"); err != nil {
		t.Fatalf("disable device-a: %v", err)
	}
	if err := st.MarkNotificationDeviceGone(ctx, tenant, "device-a", gone); err != nil {
		t.Fatalf("mark gone on a user-disabled row: %v", err)
	}
	for _, row := range mustListNotificationDevices(t, st, tenant, account, true) {
		if row.DeviceID == "device-a" && row.DisabledReason != "user" {
			t.Fatalf("gone overwrote the user disable reason: %+v", row)
		}
	}

	// A missing row (an operator removed it) is not an error and writes nothing.
	if err := st.MarkNotificationDeviceGone(ctx, tenant, "device-missing", gone); err != nil {
		t.Fatalf("mark gone on a missing row: %v", err)
	}

	// Another tenant's device is untouched by a same-id gone write.
	otherTenant := uuid.New()
	if err := st.CreateTenant(ctx, otherTenant, "notify-devices-active-other-"+otherTenant.String()[:8]); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	if err := st.MarkNotificationDeviceGone(ctx, otherTenant, "device-x", gone); err != nil {
		t.Fatalf("foreign-tenant mark gone: %v", err)
	}
	for _, row := range mustListNotificationDevices(t, st, tenant, otherAccount, true) {
		if row.DeviceID == "device-x" && row.DisabledAt != nil {
			t.Fatalf("foreign tenant disabled this row: %+v", row)
		}
	}

	// Identity arguments are validated before any SQL.
	if _, err := st.ListActiveNotificationDevices(ctx, uuid.Nil, account); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil tenant list err = %v, want ErrInvalid", err)
	}
	if _, err := st.ListActiveNotificationDevices(ctx, tenant, uuid.Nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil account list err = %v, want ErrInvalid", err)
	}
	if err := st.MarkNotificationDeviceGone(ctx, uuid.Nil, "device-a", gone); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil tenant gone err = %v, want ErrInvalid", err)
	}
	if err := st.MarkNotificationDeviceGone(ctx, tenant, "", gone); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty id gone err = %v, want ErrInvalid", err)
	}
}

func TestSQLiteNotificationDeviceUpsertBranches(t *testing.T) {
	st := openSQLiteTestStore(t, t.TempDir()+"/notify-devices-upsert.db")
	exerciseNotificationDeviceUpsertBranches(t, st)
}

func TestSQLiteNotificationDeviceListPagination(t *testing.T) {
	st := openSQLiteTestStore(t, t.TempDir()+"/notify-devices-page.db")
	exerciseNotificationDeviceListPagination(t, st)
}

func TestSQLiteNotificationDeviceDisableIdempotence(t *testing.T) {
	st := openSQLiteTestStore(t, t.TempDir()+"/notify-devices-disable.db")
	exerciseNotificationDeviceDisableIdempotence(t, st)
}

func TestSQLiteNotificationDeviceTouchThrottle(t *testing.T) {
	st := openSQLiteTestStore(t, t.TempDir()+"/notify-devices-touch.db")
	exerciseNotificationDeviceTouchThrottle(t, st)
}

func TestSQLiteNotificationDeviceConcurrentUpsert(t *testing.T) {
	st := openSQLiteTestStore(t, t.TempDir()+"/notify-devices-race.db")
	exerciseNotificationDeviceConcurrentUpsert(t, st)
}

func TestSQLiteNotificationDeviceActiveAndGone(t *testing.T) {
	st := openSQLiteTestStore(t, t.TempDir()+"/notify-devices-gone.db")
	exerciseNotificationDeviceActiveAndGone(t, st)
}

func TestNotificationDeviceCursorRoundTripAndRejection(t *testing.T) {
	at := notificationDeviceTestTimes()
	encoded := EncodeNotificationDeviceCursor(NotificationDeviceCursor{CreatedAt: at, DeviceID: "device-a"})
	decoded, err := DecodeNotificationDeviceCursor(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !decoded.CreatedAt.Equal(at) || decoded.DeviceID != "device-a" {
		t.Fatalf("decoded = %+v", decoded)
	}
	for _, raw := range []string{"", "%%%", "e30", "eyJ0IjowLCJkIjoiIn0"} {
		if _, err := DecodeNotificationDeviceCursor(raw); !errors.Is(err, ErrInvalid) {
			t.Fatalf("decode(%q) err = %v, want ErrInvalid", raw, err)
		}
	}
}

func TestNotificationDeviceIsRegisteredForRLS(t *testing.T) {
	found := false
	for _, table := range rlsTenantTables {
		if table == "notification_devices" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("notification_devices is missing from rlsTenantTables")
	}
}
