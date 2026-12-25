package main

// End-to-end kill -9 durability for a multi-question decision (change
// keel-decision-batch-skip): the child process runs the real `keel serve` over
// a SQLite lite project, the parent opens a batch decision and locks one
// question (skipped), then SIGKILLs the child. A second child over the same
// project finds the unanswered decision and continues it to `answered`.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/deploymentconfig"
)

const (
	decisionServeChildRootEnv = "KEEL_DECISION_SERVE_CHILD_ROOT"
	decisionServeChildAddrEnv = "KEEL_DECISION_SERVE_CHILD_ADDR_FILE"
)

// TestDecisionServeChild is the re-executed lite `keel serve` process. It
// writes its bound address to the requested file once ready, then serves until
// the parent SIGKILLs it.
func TestDecisionServeChild(t *testing.T) {
	root := strings.TrimSpace(os.Getenv(decisionServeChildRootEnv))
	if root == "" {
		t.Skip("decision serve child process only")
	}
	addrFile := strings.TrimSpace(os.Getenv(decisionServeChildAddrEnv))
	if addrFile == "" {
		t.Fatal("decision serve child has no address file")
	}
	loaded, err := deploymentconfig.LoadProject(root,
		deploymentconfig.WithGlobalPath(filepath.Join(filepath.Dir(root), "no-global.toml")))
	if err != nil {
		t.Fatalf("child load project: %v", err)
	}
	opts, err := applyProjectConfig(defaultServeOptions(), loaded)
	if err != nil {
		t.Fatalf("child apply project: %v", err)
	}
	opts.WebDir = filepath.Join(root, "web")
	if err := os.MkdirAll(opts.WebDir, 0o755); err != nil {
		t.Fatalf("child web dir: %v", err)
	}
	opts.CASDir = filepath.Join(root, "cas")
	opts.NoSignal = true
	opts.NoWorker = true
	opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("child listen: %v", err)
	}
	opts.Listener = listener
	opts.Addr = listener.Addr().String()
	opts.OnReady = func() {
		if err := os.WriteFile(addrFile, []byte(opts.Addr), 0o600); err != nil {
			slog.Error("child write address", "err", err)
		}
	}
	if err := runServe(context.Background(), opts); err != nil {
		t.Fatalf("child serve: %v", err)
	}
}

type decisionServeChild struct {
	cmd      *exec.Cmd
	done     chan error
	stderr   *bytes.Buffer
	stopOnce sync.Once
	stopped  bool
}

// startDecisionServeChild starts the re-executed `keel serve` and waits for
// its bound address to be ready.
func startDecisionServeChild(t *testing.T, project liteProject) (string, *decisionServeChild) {
	t.Helper()
	addrFile := filepath.Join(t.TempDir(), "serve-addr")
	cmd := exec.Command(os.Args[0], "-test.run=^TestDecisionServeChild$")
	cmd.Dir = project.root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	cmd.Env = append(os.Environ(),
		decisionServeChildRootEnv+"="+project.root,
		decisionServeChildAddrEnv+"="+addrFile,
	)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start decision serve child: %v", err)
	}
	child := &decisionServeChild{cmd: cmd, done: make(chan error, 1), stderr: &stderr}
	go func() { child.done <- cmd.Wait() }()
	t.Cleanup(func() { child.kill(t) })

	deadline := time.Now().Add(20 * time.Second)
	for {
		if raw, err := os.ReadFile(addrFile); err == nil && strings.TrimSpace(string(raw)) != "" {
			addr := strings.TrimSpace(string(raw))
			client := &http.Client{Timeout: 2 * time.Second}
			healthDeadline := time.Now().Add(10 * time.Second)
			for {
				res, err := client.Get("http://" + addr + "/v1/health")
				if err == nil {
					res.Body.Close()
					if res.StatusCode == http.StatusOK {
						return addr, child
					}
				}
				if time.Now().After(healthDeadline) {
					t.Fatalf("child health never became ready: %v\n%s", err, stderr.String())
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
		select {
		case err := <-child.done:
			child.stopped = true
			t.Fatalf("child exited before ready: %v\n%s", err, stderr.String())
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("child did not become ready within 20s\n%s", stderr.String())
		}
	}
}

// kill sends SIGKILL (Process.Kill) and reaps the child.
func (c *decisionServeChild) kill(t *testing.T) {
	t.Helper()
	c.stopOnce.Do(func() {
		if c.stopped {
			return
		}
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		select {
		case <-c.done:
			c.stopped = true
		case <-time.After(10 * time.Second):
			t.Error("decision serve child did not exit after SIGKILL")
		}
	})
}

func decisionServeJSON(t *testing.T, client *http.Client, method, url string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("content-type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, payload
}

func TestLiteServeDecisionBatchSurvivesKill9(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	client := liteClient(t)

	addr, first := startDecisionServeChild(t, project)
	base := "http://" + addr
	features := liteCapabilities(t, client, base)
	if !features["decision.batchClarify"] || !features["decision.skip"] {
		t.Fatalf("decision features missing from capabilities: %+v", features)
	}

	status, body := decisionServeJSON(t, client, http.MethodPost, base+"/v1/sessions", map[string]any{})
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create session = %d %s", status, body)
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.SessionID == "" {
		t.Fatalf("create session body = %s err=%v", body, err)
	}
	session := created.SessionID
	decisionsURL := base + "/v1/sessions/" + session + "/decisions"

	status, body = decisionServeJSON(t, client, http.MethodPost, decisionsURL, map[string]any{
		"requestId": "kill-9-batch", "kind": "clarify", "prompt": "A few questions",
		"questions": []map[string]any{
			{"questionId": "q1", "prompt": "Environment?", "options": []map[string]string{{"id": "prod", "label": "Prod"}, {"id": "stage", "label": "Stage"}}, "skipAllowed": true},
			{"questionId": "q2", "prompt": "Region?", "options": []map[string]string{{"id": "eu", "label": "EU"}, {"id": "us", "label": "US"}}, "skipAllowed": true},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("open batch = %d %s", status, body)
	}
	var opened struct {
		Decision struct {
			DecisionID string                    `json:"decisionId"`
			Status     string                    `json:"status"`
			Remaining  int                       `json:"remaining"`
			Questions  []map[string]any          `json:"questions"`
			Answers    map[string]map[string]any `json:"answers"`
		} `json:"decision"`
	}
	if err := json.Unmarshal(body, &opened); err != nil || opened.Decision.DecisionID == "" || opened.Decision.Remaining != 2 {
		t.Fatalf("open response = %s err=%v", body, err)
	}
	decisionURL := decisionsURL + "/" + opened.Decision.DecisionID

	// Lock q1 as skipped; the decision stays open with one remaining.
	status, body = decisionServeJSON(t, client, http.MethodPost, decisionURL, map[string]any{
		"questionId": "q1", "skip": true,
	})
	if status != http.StatusOK {
		t.Fatalf("partial skip = %d %s", status, body)
	}
	var partial struct {
		Status    string `json:"status"`
		Remaining int    `json:"remaining"`
		Decision  struct {
			Status    string                    `json:"status"`
			Remaining int                       `json:"remaining"`
			Answers   map[string]map[string]any `json:"answers"`
		} `json:"decision"`
	}
	if err := json.Unmarshal(body, &partial); err != nil || partial.Status != "open" || partial.Remaining != 1 ||
		partial.Decision.Remaining != 1 || partial.Decision.Answers["q1"]["skipped"] != true {
		t.Fatalf("partial skip response = %s err=%v", body, err)
	}

	// SIGKILL: no graceful shutdown, no in-process state survives.
	first.kill(t)

	addr2, second := startDecisionServeChild(t, project)
	base2 := "http://" + addr2
	decisionURL2 := base2 + "/v1/sessions/" + session + "/decisions/" + opened.Decision.DecisionID

	status, body = decisionServeJSON(t, client, http.MethodGet, decisionURL2, nil)
	if status != http.StatusOK {
		t.Fatalf("get after kill -9 = %d %s", status, body)
	}
	var reloaded struct {
		Decision struct {
			DecisionID string                    `json:"decisionId"`
			Status     string                    `json:"status"`
			Remaining  int                       `json:"remaining"`
			Questions  []map[string]any          `json:"questions"`
			Answers    map[string]map[string]any `json:"answers"`
		} `json:"decision"`
	}
	if err := json.Unmarshal(body, &reloaded); err != nil || reloaded.Decision.Status != "open" ||
		reloaded.Decision.Remaining != 1 || len(reloaded.Decision.Questions) != 2 ||
		reloaded.Decision.Answers["q1"]["skipped"] != true {
		t.Fatalf("decision after kill -9 lost partial lock: %s err=%v", body, err)
	}

	// Continue the remaining question after restart; the last answer settles.
	status, body = decisionServeJSON(t, client, http.MethodPost, decisionURL2, map[string]any{
		"questionId": "q2", "optionId": "eu",
	})
	if status != http.StatusOK {
		t.Fatalf("final answer after kill -9 = %d %s", status, body)
	}
	var settled struct {
		Status    string `json:"status"`
		Remaining int    `json:"remaining"`
		Decision  struct {
			Status  string                    `json:"status"`
			Answers map[string]map[string]any `json:"answers"`
		} `json:"decision"`
	}
	if err := json.Unmarshal(body, &settled); err != nil || settled.Status != "answered" || settled.Remaining != 0 ||
		settled.Decision.Answers["q1"]["skipped"] != true || settled.Decision.Answers["q2"]["optionId"] != "eu" {
		t.Fatalf("settled after kill -9 = %s err=%v", body, err)
	}
	// Replay after restart is idempotent.
	status, body = decisionServeJSON(t, client, http.MethodPost, decisionURL2, map[string]any{
		"questionId": "q2", "optionId": "eu",
	})
	var replay struct {
		Duplicate bool `json:"duplicate"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &replay) != nil || !replay.Duplicate {
		t.Fatalf("duplicate after kill -9 = %d %s", status, body)
	}
	second.kill(t)
}
