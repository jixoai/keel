package main

// P1 #118: task / employee / team surfaces must update after another process
// writes, over SSE, without a manual refresh or restart.
//
// The board surface already polls the board file's head (keel-board's Wait,
// 50ms), so its subtest is a regression guard. The identity surface (Bots and
// TeamBots, plus accounts and permission groups) used to publish only in the
// process that handled the write; the tenant file's data_version probe now
// wakes the identity stream with the coarse `all` fact.
//
// The writer is a real child OS process (the test binary re-executed as a
// helper). It opens the same control/tenant/board files serve opened, reports
// ready, then performs the write on command. That is the two-process topology
// the issue describes: only the filesystem is shared.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	boardlog "github.com/jixoai/keel-board/log"
	"github.com/jixoai/keel-board/protocol"
	sqlitelogstore "github.com/jixoai/keel-board/sqliteadapter/logstore"
	"github.com/jixoai/keel/internal/store"
)

const (
	rtControlDSNEnv = "KEEL_RT_CONTROL_DSN"
	rtTenantDirEnv  = "KEEL_RT_TENANT_DIR"
	rtTenantIDEnv   = "KEEL_RT_TENANT_ID"
	rtTeamIDEnv     = "KEEL_RT_TEAM_ID"
	rtBoardPathEnv  = "KEEL_RT_BOARD_PATH"
	rtWriteEnv      = "KEEL_RT_WRITE"
)

// TestEntityRealtimeChildWriter is the second OS process. It is skipped in a
// normal run and only executes when the parent passes the file paths.
func TestEntityRealtimeChildWriter(t *testing.T) {
	dsn := os.Getenv(rtControlDSNEnv)
	if dsn == "" {
		t.Skip("helper process only")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend:         store.BackendSQLite,
		DSN:             dsn,
		SQLiteTenantDir: os.Getenv(rtTenantDirEnv),
	})
	if err != nil {
		t.Fatalf("child open store: %v", err)
	}
	defer st.Close()
	tenantID := uuid.MustParse(os.Getenv(rtTenantIDEnv))

	var board *boardlog.Board
	if path := os.Getenv(rtBoardPathEnv); path != "" {
		logStore, err := sqlitelogstore.OpenLog(ctx, sqlitelogstore.LogOptions{Path: path})
		if err != nil {
			t.Fatalf("child open board: %v", err)
		}
		defer logStore.Close()
		board = boardlog.New(boardlog.Options{Store: logStore})
	}
	// Warm the tenant file before ready: its first open applies migrations and
	// trigger refreshes, and those commits must not be mistaken for the write
	// the parent measures.
	if _, err := st.ListTeamBots(ctx, tenantID, false, 1); err != nil {
		t.Fatalf("child warm tenant file: %v", err)
	}
	// Ready only after every handle is open: the parent drains its stream
	// before the write, so an open's own commit cannot be mistaken for it.
	fmt.Println("ready")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		t.Fatalf("child wait for write command: %v", err)
	}

	switch os.Getenv(rtWriteEnv) {
	case "team":
		_, err = st.CreateTeamBot(ctx, store.TeamBotRecord{
			TenantID: tenantID, ID: os.Getenv(rtTeamIDEnv), Name: "Child Team",
			Mission: "cross-process realtime probe", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
			Revision: 1, ContentHash: "child-team-hash",
		})
	case "board":
		if board == nil {
			t.Fatal("board write needs KEEL_RT_BOARD_PATH")
		}
		author := protocol.Author{Actor: "account:child-writer", Principal: "account:child-writer"}
		err = board.Update(ctx, tenantID.String(), boardlog.UpdateOptions{}, func(tx *boardlog.Tx) error {
			id := tx.NextID(0)
			tx.Emit(boardlog.EventMessagePosted, &boardlog.MessagePostedPayload{
				ID: id, Channel: "rt", Text: "cross-process board task",
				Thread: boardlog.ThreadKey(id), Labels: map[string]string{}, By: author,
			})
			tx.Emit(boardlog.EventTaskCreated, &boardlog.TaskCreatedPayload{
				ID: id, Thread: boardlog.ThreadKey(id), By: author,
			})
			return nil
		})
	default:
		t.Fatalf("unknown child write %q", os.Getenv(rtWriteEnv))
	}
	if err != nil {
		t.Fatalf("child write: %v", err)
	}
	fmt.Println("wrote")
}

// sseFrames reads one SSE response into a channel of frames (blank-line
// separated). It is deliberately transport-level: the test asserts what the
// browser's EventSource would receive.
type sseFrames struct {
	frames chan string
	body   io.ReadCloser
}

func openSSEFrames(t *testing.T, url string) *sseFrames {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open SSE %s: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("SSE %s = %d: %s", url, resp.StatusCode, body)
	}
	frames := make(chan string, 64)
	go func() {
		defer close(frames)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 4096), 1<<20)
		var frame strings.Builder
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if frame.Len() > 0 {
					frames <- frame.String()
					frame.Reset()
				}
				continue
			}
			frame.WriteString(line)
			frame.WriteByte('\n')
		}
	}()
	return &sseFrames{frames: frames, body: resp.Body}
}

func (s *sseFrames) close() { _ = s.body.Close() }

// drain discards frames that arrive before the measured write.
func (s *sseFrames) drain(window time.Duration) {
	deadline := time.After(window)
	for {
		select {
		case <-s.frames:
		case <-deadline:
			return
		}
	}
}

// waitFor returns the latency until a frame containing needle arrives.
func (s *sseFrames) waitFor(needle string, timeout time.Duration) (time.Duration, string, bool) {
	start := time.Now()
	deadline := time.After(timeout)
	for {
		select {
		case frame, ok := <-s.frames:
			if !ok {
				return 0, "", false
			}
			if strings.Contains(frame, needle) {
				return time.Since(start), frame, true
			}
		case <-deadline:
			return 0, "", false
		}
	}
}

// entityChild is the re-executed test binary that writes after a command.
type entityChild struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	scanner *bufio.Scanner
	stderr  *bytes.Buffer
	ready   bool
}

func startEntityChild(t *testing.T, project liteProject, mode, teamID string) *entityChild {
	t.Helper()
	boardPath := ""
	if mode == "board" {
		boardPath = filepath.Join(project.root, "data", "control.board.db")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestEntityRealtimeChildWriter$")
	cmd.Env = append(os.Environ(),
		rtControlDSNEnv+"="+project.opts.DSN,
		rtTenantDirEnv+"="+project.opts.SQLiteTenantDir,
		rtTenantIDEnv+"="+localTenantID.String(),
		rtTeamIDEnv+"="+teamID,
		rtBoardPathEnv+"="+boardPath,
		rtWriteEnv+"="+mode,
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child writer: %v", err)
	}
	child := &entityChild{cmd: cmd, stdin: stdin, stderr: &stderr}
	t.Cleanup(func() {
		_ = stdin.Close()
		if child.cmd.Process != nil {
			_ = child.cmd.Process.Kill()
		}
		_ = child.cmd.Wait()
		if t.Failed() && stderr.Len() > 0 {
			t.Logf("child stderr:\n%s", stderr.String())
		}
	})
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "ready" {
			child.ready = true
			child.scanner = scanner
			return child
		}
	}
	t.Fatalf("child writer exited before ready: %v\n%s", scanner.Err(), stderr.String())
	return nil
}

func (c *entityChild) write(t *testing.T) {
	t.Helper()
	if !c.ready {
		t.Fatal("child writer is not ready")
	}
	if _, err := io.WriteString(c.stdin, "write\n"); err != nil {
		t.Fatalf("command child writer: %v", err)
	}
}

// waitWrote surfaces a child write failure instead of leaving the parent to
// guess why no frame arrived.
func (c *entityChild) waitWrote(t *testing.T) {
	t.Helper()
	line := make(chan string, 1)
	go func() {
		if c.scanner != nil && c.scanner.Scan() {
			line <- c.scanner.Text()
			return
		}
		line <- ""
	}()
	select {
	case got := <-line:
		if strings.TrimSpace(got) != "wrote" {
			t.Fatalf("child writer output = %q, want \"wrote\"; stderr:\n%s", got, c.stderr.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("child writer did not report the write; stderr:\n%s", c.stderr.String())
	}
}

// seedEntityProject creates the serving tenant and enables the board for it.
// The serve process seeds the local admin and the owner Bot.
func seedEntityProject(t *testing.T, project liteProject) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend:         store.BackendSQLite,
		DSN:             project.opts.DSN,
		SQLiteTenantDir: project.opts.SQLiteTenantDir,
	})
	if err != nil {
		t.Fatalf("open seed store: %v", err)
	}
	defer st.Close()
	if _, err := st.CreateTenantReport(ctx, localTenantID, "entity-rt"); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	if _, err := st.SetTenantConfig(ctx, localTenantID, json.RawMessage(`{"board":{"enabled":true}}`)); err != nil {
		t.Fatalf("seed tenant config: %v", err)
	}
}

func TestEntityRealtimeCrossProcessSSE(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProjectWithModules(t, dir, "\n[modules.board]\nenabled = true\n")
	seedEntityProject(t, project)
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)
	base := "http://" + run.addr
	client := &http.Client{Timeout: 5 * time.Second}

	t.Run("identity team write wakes all", func(t *testing.T) {
		stream := openSSEFrames(t, base+"/v1/identity/events")
		defer stream.close()
		teamID := "team_rt_" + uuid.NewString()[:8]
		child := startEntityChild(t, project, "team", teamID)
		// Drain the connect comment and any boot noise, so the measured frame
		// can only be the child's commit.
		stream.drain(500 * time.Millisecond)
		child.write(t)
		latency, frame, ok := stream.waitFor(`"kind":"all"`, 2*time.Second)
		if !ok {
			t.Fatalf("no `all` identity frame within 2s after the child's TeamBot write")
		}
		if latency > time.Second {
			t.Fatalf("identity wake latency = %v, want <=1s (frame: %s)", latency, frame)
		}
		// The fact is not the delivery: wait for the child's commit receipt,
		// then the row is visible through the serving process's own authorized
		// read.
		child.waitWrote(t)
		deadline := time.Now().Add(time.Second)
		for {
			status, body := liteDo(t, client, http.MethodGet, base+"/v1/team-bots", nil, "")
			if status == http.StatusOK && strings.Contains(string(body), teamID) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("team-bots after the child write = %d %s (want %s)", status, body, teamID)
			}
			time.Sleep(20 * time.Millisecond)
		}
	})

	t.Run("board task write wakes the feed", func(t *testing.T) {
		// The channel is created through the serving process so its owner
		// relation exists and the subscriber may see its events. The child then
		// writes into it directly, from another process.
		status, body := liteDo(t, client, http.MethodPost, base+"/v1/board/channels",
			strings.NewReader(`{"path":"rt"}`), "")
		if status != http.StatusCreated && status != http.StatusOK {
			t.Fatalf("create board channel = %d %s", status, body)
		}
		stream := openSSEFrames(t, base+"/v1/board/events")
		defer stream.close()
		child := startEntityChild(t, project, "board", "")
		stream.drain(500 * time.Millisecond)
		child.write(t)
		latency, frame, ok := stream.waitFor(`"type":"task.created"`, 2*time.Second)
		if !ok {
			child.waitWrote(t)
			t.Fatalf("no task.created board frame within 2s after the child's board write")
		}
		if latency > time.Second {
			t.Fatalf("board wake latency = %v, want <=1s (frame: %s)", latency, frame)
		}
		child.waitWrote(t)
	})
}
