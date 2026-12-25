package boardintegration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	boardaudit "github.com/jixoai/keel-board/audit"
	boardlog "github.com/jixoai/keel-board/log"
	"github.com/jixoai/keel-board/protocol"
	boardsyncstore "github.com/jixoai/keel-board/syncstore"
	keelstore "github.com/jixoai/keel/internal/store"
)

// TestSQLiteBoardStorageMountAndRestart exercises the factory directly: open
// all four board stores on one file, write a channel/task through the board
// log, verify tenant isolation and the 0600 file, then reopen the same file and
// prove the task survived. No PostgreSQL is needed.
func TestSQLiteBoardStorageMountAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "board.db")
	opts := Options{
		Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: path,
		// The automation store should be mounted and usable as well.
		DisableAutomation: false,
	}
	selection, err := resolveStorageOptions(opts)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := preflightStorage(selection); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	opened, err := openBoardStorage(ctx, opts, selection)
	if err != nil {
		t.Fatalf("open board storage: %v", err)
	}
	t.Cleanup(opened.Close)
	if opened.automation == nil {
		t.Fatal("automation store was not opened")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat board.db: %v", err)
	}
	// NTFS exposes no POSIX permission bits (it reports 0666 for every file),
	// so the privacy assertion only holds on a POSIX filesystem.
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("board.db mode = %#o, want 0600", perm)
		}
	}

	const tenant = "tenant-a"
	const otherTenant = "tenant-b"
	author := protocol.Author{Actor: "local:user:alice", Principal: "local:user:alice"}
	var taskID uint64
	board := boardlog.New(boardlog.Options{Store: opened.log})
	if err := board.Update(ctx, tenant, boardlog.UpdateOptions{}, func(tx *boardlog.Tx) error {
		taskID = tx.NextID(0)
		tx.Emit(boardlog.EventMessagePosted, &boardlog.MessagePostedPayload{
			ID: taskID, Channel: "work", Text: "sqlite durable task",
			Thread: boardlog.ThreadKey(taskID), Labels: map[string]string{}, By: author,
		})
		tx.Emit(boardlog.EventTaskCreated, &boardlog.TaskCreatedPayload{
			ID: taskID, Thread: boardlog.ThreadKey(taskID), By: author,
		})
		return nil
	}); err != nil {
		t.Fatalf("append task: %v", err)
	}
	assertSQLiteTask := func(board *boardlog.Board, step string) {
		t.Helper()
		if err := board.Read(tenant, func(snapshot *boardlog.Snapshot) error {
			message := snapshot.Message(taskID)
			if message == nil {
				t.Fatalf("%s: task %d is missing", step, taskID)
			}
			if message.Text != "sqlite durable task" || message.Task == nil {
				t.Fatalf("%s: task = %+v", step, message)
			}
			return nil
		}); err != nil {
			t.Fatalf("%s: read tenant: %v", step, err)
		}
		if err := board.Read(otherTenant, func(snapshot *boardlog.Snapshot) error {
			if snapshot.Message(taskID) != nil || len(snapshot.AllMessages()) != 0 {
				t.Fatalf("%s: tenant B saw tenant A's board", step)
			}
			return nil
		}); err != nil {
			t.Fatalf("%s: read other tenant: %v", step, err)
		}
	}
	assertSQLiteTask(board, "first open")

	// The non-log stores are real SQLite stores on the same file.
	if _, err := opened.sync.UpsertEntry(ctx, boardsyncstore.Entry{
		Tenant: tenant, Key: "slack", Platform: "slack", Enabled: true,
	}); err != nil {
		t.Fatalf("sync upsert: %v", err)
	}
	if entry, found, err := opened.sync.Entry(ctx, tenant, "slack"); err != nil || !found || !entry.Enabled {
		t.Fatalf("sync entry = %+v/%v/%v", entry, found, err)
	}
	if _, err := opened.audit.Append(ctx, boardaudit.Event{
		Tenant: tenant, Kind: boardaudit.KindWebhookAccepted, Status: boardaudit.StatusOK,
	}); err != nil {
		t.Fatalf("audit append: %v", err)
	}
	if recent, err := opened.audit.Recent(ctx, tenant, 5); err != nil || len(recent) != 1 {
		t.Fatalf("audit recent = %d/%v", len(recent), err)
	}
	if ttl := opened.automation.LeaseTTL(); ttl <= 0 {
		t.Fatalf("automation lease TTL = %v", ttl)
	}
	if deliveries, err := opened.automation.LeaseDeliveries(ctx, tenant, 5, "test"); err != nil || len(deliveries) != 0 {
		t.Fatalf("automation lease = %d/%v", len(deliveries), err)
	}

	opened.Close()

	// Reopen the same file: the board log and the adapter-owned schema must
	// already be there, with the task intact.
	reopened, err := openBoardStorage(ctx, opts, selection)
	if err != nil {
		t.Fatalf("reopen board storage: %v", err)
	}
	t.Cleanup(reopened.Close)
	assertSQLiteTask(boardlog.New(boardlog.Options{Store: reopened.log}), "reopen")
	if entry, found, err := reopened.sync.Entry(ctx, tenant, "slack"); err != nil || !found {
		t.Fatalf("sync entry after reopen = %+v/%v/%v", entry, found, err)
	}
	if recent, err := reopened.audit.Recent(ctx, tenant, 5); err != nil || len(recent) != 1 {
		t.Fatalf("audit after reopen = %d/%v", len(recent), err)
	}
}

// TestSQLiteBoardStorageSchemeDSNs opens the factory from sqlite: and file:
// DSNs, with the backend inferred from the scheme rather than Backend.
func TestSQLiteBoardStorageSchemeDSNs(t *testing.T) {
	ctx := context.Background()
	for _, prefix := range []string{"sqlite:", "file:"} {
		for _, name := range []string{"board.db", "a=b.db", "a b.db"} {
			t.Run(prefix+name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), name)
				opts := Options{Profile: ProfileSingle, DSN: prefix + path}
				selection, err := resolveStorageOptions(opts)
				if err != nil {
					t.Fatalf("resolve: %v", err)
				}
				if selection.backend != BackendSQLite || selection.sqlitePath != path {
					t.Fatalf("selection = %+v, want sqlite %s", selection, path)
				}
				if err := preflightStorage(selection); err != nil {
					t.Fatalf("preflight: %v", err)
				}
				opened, err := openBoardStorage(ctx, opts, selection)
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				opened.Close()
				if info, err := os.Stat(path); err != nil {
					t.Fatalf("stat: %v", err)
				} else if runtime.GOOS != "windows" {
					if perm := info.Mode().Perm(); perm != 0o600 {
						t.Fatalf("mode = %#o, want 0600", perm)
					}
				}
			})
		}
	}
}

// TestSQLiteOpenErrorRedactsPath proves the SQLite factory passes its file
// path to openError, so an adapter error cannot echo the storage location.
func TestSQLiteOpenErrorRedactsPath(t *testing.T) {
	paths := []string{
		filepath.Join(t.TempDir(), "missing", "s3cret-token", "board.db"),
		"./s3cret-relative-token/board.db",
		"../s3cret-parent-token/board.db",
	}
	for _, path := range paths {
		opts := Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: path}
		selection, err := resolveStorageOptions(opts)
		if err != nil {
			t.Fatalf("resolve %s: %v", path, err)
		}
		if _, err := openBoardStorage(context.Background(), opts, selection); err == nil {
			t.Fatalf("open unexpectedly succeeded for %s", path)
		} else if strings.Contains(err.Error(), "s3cret") {
			t.Fatalf("open error leaked the path %s: %v", path, err)
		}
	}
}

// TestSQLiteClusterProfileRefusedWithCapability pins the typed reason when the
// adapter is compiled in: cluster requires cross-process leases, and SQLite
// declares none. The refusal happens before the file exists.
func TestSQLiteClusterProfileRefusedWithCapability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cluster-refused.db")
	selection, err := resolveStorageOptions(Options{
		Backend: BackendSQLite, Profile: ProfileCluster, SQLitePath: path,
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	err = preflightStorage(selection)
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("preflight error = %v, want ErrUnsupported", err)
	}
	if !strings.Contains(err.Error(), "cross_process_leases") {
		t.Fatalf("preflight error = %v, want cross_process_leases named", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("preflight created the database file: stat err = %v", statErr)
	}
}

// TestSQLiteBoardMountServesTaskAndRestarts mounts the full board Surface on a
// SQLite board file (keel identity remains PostgreSQL) and drives the real HTTP
// task route. It restarts the Surface on the same file and reads the task back
// through the API; a second tenant must not see it. Skips without KEEL_TEST_DSN
// because keel's own tables are PostgreSQL in this change. The board file is
// selected through an inferred sqlite: DSN so the scheme path is exercised
// end-to-end.
func TestSQLiteBoardMountServesTaskAndRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mount.db")
	env := newTestEnv(t, func(options *Options) {
		options.Backend = ""
		options.Profile = ProfileSingle
		options.SQLitePath = ""
		options.DSN = "sqlite:" + path
		options.Schema = ""
	})
	if env.surf.Backend() != BackendSQLite || env.surf.Profile() != ProfileSingle {
		t.Fatalf("surface backend/profile = %s/%s", env.surf.Backend(), env.surf.Profile())
	}
	server := env.server()
	env.ensureChannel(t, server, "work")

	created := env.do(t, server, "POST", "/v1/board/tasks", "alice",
		map[string]any{"channel": "work", "text": "sqlite mount task"})
	var task struct {
		Task protocol.MessageView `json:"task"`
	}
	env.decode(t, created, &task)
	if task.Task.ID == "" || task.Task.Task == nil {
		t.Fatalf("created task = %+v", task.Task)
	}
	id := string(task.Task.ID)
	readMessage := func(step, messageID, text string) {
		t.Helper()
		resp := env.do(t, server, "GET", "/v1/board/messages/"+messageID, "alice", nil)
		var thread protocol.ThreadView
		env.decode(t, resp, &thread)
		if thread.Message.Text != text || thread.Message.Task == nil {
			t.Fatalf("%s: task = %+v", step, thread.Message)
		}
	}
	readMessage("first mount", id, "sqlite mount task")

	// A root task in a child channel has no channel.created event; the adapter
	// records the implicit creator and the reconciler must repair it from the
	// first message.posted alone.
	implicit := env.do(t, server, "POST", "/v1/board/tasks", "alice",
		map[string]any{"channel": "work/implicit", "text": "sqlite implicit channel task"})
	var implicitTask struct {
		Task protocol.MessageView `json:"task"`
	}
	env.decode(t, implicit, &implicitTask)
	if implicitTask.Task.ID == "" || implicitTask.Task.Task == nil {
		t.Fatalf("implicit created task = %+v", implicitTask.Task)
	}
	implicitID := string(implicitTask.Task.ID)
	readMessage("first mount implicit", implicitID, "sqlite implicit channel task")

	if resp := env.do(t, server, "GET", "/v1/board/tasks?channel=work&state=all", "dave", nil); resp.status != 404 && resp.status != 200 {
		t.Fatalf("other tenant list = %d: %s", resp.status, resp.body)
	} else if resp.status == 200 && strings.Contains(string(resp.body), id) {
		t.Fatalf("other tenant saw the task: %s", resp.body)
	}

	// Restart the mount on the same file, exactly like a process restart: the
	// old Surface stops its workers and closes every adapter. Removing the
	// owner relation before the restart proves the SQLite reconciler reads the
	// board log through the adapter's tenant-scoped History and repairs it.
	env.surf.Close()
	for _, channel := range []string{"work", "work/implicit"} {
		if err := env.st.DeleteResourceRelation(context.Background(), env.tenant,
			BoardChannelResourceType, channel, keelstore.RelationOwner,
			keelstore.RelationSubjectAccount, env.alice.record.ID.String()); err != nil {
			t.Fatalf("delete owner relation for %s: %v", channel, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reopened, err := New(ctx, env.options)
	if err != nil {
		t.Fatalf("restart board surface: %v", err)
	}
	t.Cleanup(reopened.Close)
	env.surf = reopened
	// The deleted relation removed Alice's read authority; the startup scan
	// must restore it from the board log before the HTTP read is authorized.
	for _, channel := range []string{"work", "work/implicit"} {
		owned := false
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			owned, err = env.st.HasResourceRelation(context.Background(), env.tenant,
				BoardChannelResourceType, channel, keelstore.RelationOwner,
				keelstore.RelationSubjectAccount, env.alice.record.ID.String())
			if err != nil {
				t.Fatalf("read owner relation for %s: %v", channel, err)
			}
			if owned {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !owned {
			t.Fatalf("the SQLite owner reconciler did not restore %s", channel)
		}
	}
	readMessage("after restart", id, "sqlite mount task")
	readMessage("after restart implicit", implicitID, "sqlite implicit channel task")
	if resp := env.do(t, server, "GET", "/v1/board/messages/"+id, "dave", nil); resp.status != 404 {
		t.Fatalf("other tenant read after restart = %d: %s", resp.status, resp.body)
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatalf("stat after restart: %v", err)
	} else if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("board.db mode after restart = %#o, want 0600", perm)
		}
	}
}
