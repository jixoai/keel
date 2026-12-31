package main

// Issue #762 lite-serve acceptance: the real `keel serve` project assembly
// (SQLite core, auth=off loopback local admin, real Owner Bot seed) exposes the
// built-in manuals on the settings wire, the CLI and the seeded Owner Bot
// without any manual install.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/builtinskills"
	"github.com/jixoai/keel/internal/skilllib"
)

func TestLiteServeBuiltinSkillsVisibleAndReadOnlyE2E(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	serveRun := startLiteServe(t, project.opts)
	base := "http://" + serveRun.addr
	waitLiteReady(t, serveRun)
	client := liteClient(t)
	csrf := liteCSRF(t, client, base)

	// Settings list: every built-in with builtin trust/source and logical path.
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/settings/skills", nil, "")
	if status != http.StatusOK {
		t.Fatalf("GET /v1/settings/skills = %d %s", status, body)
	}
	var listed struct {
		Skills []skilllib.Record `json:"skills"`
		Policy struct {
			TrustValues []string `json:"trustValues"`
		} `json:"policy"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatalf("decode skills list: %v: %s", err, body)
	}
	names := builtinskills.Names()
	if len(listed.Skills) != len(names) {
		t.Fatalf("settings listed %d skills, want %d builtins", len(listed.Skills), len(names))
	}
	seen := make(map[string]bool, len(names))
	for _, record := range listed.Skills {
		seen[record.Name] = true
		if record.Trust != skilllib.TrustBuiltin || record.Source != skilllib.TrustBuiltin || record.Path != "builtin/"+record.Name {
			t.Fatalf("builtin record = %+v, want trust/source builtin with logical path", record)
		}
	}
	for _, name := range names {
		if !seen[name] {
			t.Fatalf("settings list missing built-in %q", name)
		}
	}
	hasBuiltinTrust := false
	for _, value := range listed.Policy.TrustValues {
		if value == skilllib.TrustBuiltin {
			hasBuiltinTrust = true
		}
	}
	if !hasBuiltinTrust {
		t.Fatalf("policy.trustValues = %v, want builtin", listed.Policy.TrustValues)
	}

	// Settings detail returns the manual body.
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/settings/skills/keel-overview", nil, "")
	if status != http.StatusOK {
		t.Fatalf("GET builtin detail = %d %s", status, body)
	}
	var detail skilllib.Detail
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatalf("decode builtin detail: %v: %s", err, body)
	}
	if detail.Trust != skilllib.TrustBuiltin || detail.Source != skilllib.TrustBuiltin || !strings.Contains(detail.Body, "## What it is") {
		t.Fatalf("builtin detail = %+v", detail)
	}

	// Write operations on a built-in are refused 409 builtin_read_only.
	for _, probe := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/v1/settings/skills/keel-overview/update"},
		{http.MethodPost, "/v1/settings/skills/keel-overview/pin"},
		{http.MethodDelete, "/v1/settings/skills/keel-overview"},
	} {
		status, body := liteDo(t, client, probe.method, base+probe.path, strings.NewReader(`{}`), csrf)
		if status != http.StatusConflict || !strings.Contains(string(body), skilllib.CodeBuiltinReadOnly) {
			t.Fatalf("%s %s = %d %s, want 409 builtin_read_only", probe.method, probe.path, status, body)
		}
	}

	// The CLI reads the same server: `keel skills list` shows builtin rows and
	// `keel skills show` prints the builtin source line and body.
	var stdout, stderr bytes.Buffer
	if code := run([]string{"skills", "list", "--server", base}, &stdout, &stderr); code != 0 {
		t.Fatalf("keel skills list = %d: %s", code, stderr.String())
	}
	listOutput := stdout.String()
	if !strings.Contains(listOutput, "keel-overview") || !strings.Contains(listOutput, skilllib.TrustBuiltin) {
		t.Fatalf("keel skills list output missing builtins:\n%s", listOutput)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skills", "show", "keel-overview", "--server", base}, &stdout, &stderr); code != 0 {
		t.Fatalf("keel skills show = %d: %s", code, stderr.String())
	}
	showOutput := stdout.String()
	for _, want := range []string{"trust:       builtin", "source:      builtin", "## What it is", "Built-in Keel manual"} {
		if !strings.Contains(showOutput, want) {
			t.Fatalf("keel skills show output missing %q:\n%s", want, showOutput)
		}
	}

	// The seeded Owner Bot (default local product) has the skills and owner tools
	// in its Harness and carries the built-in manual guidance in its instruction.
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/bots", nil, "")
	if status != http.StatusOK {
		t.Fatalf("GET /v1/bots = %d %s", status, body)
	}
	var bots struct {
		Bots []struct {
			BotID   string `json:"botId"`
			Harness struct {
				Tools   []string `json:"tools"`
				Context struct {
					Instruction string `json:"instruction"`
				} `json:"context"`
			} `json:"harness"`
		} `json:"bots"`
	}
	if err := json.Unmarshal(body, &bots); err != nil {
		t.Fatalf("decode bots: %v: %s", err, body)
	}
	var ownerFound bool
	for _, bot := range bots.Bots {
		if bot.BotID != ownerBotID {
			continue
		}
		ownerFound = true
		tools := make(map[string]bool, len(bot.Harness.Tools))
		for _, tool := range bot.Harness.Tools {
			tools[tool] = true
		}
		if !tools["skills"] || !tools["owner"] {
			t.Fatalf("seeded Owner Bot tools = %v, want skills and owner", bot.Harness.Tools)
		}
		if !strings.Contains(bot.Harness.Context.Instruction, "keel-overview") {
			t.Fatalf("seeded Owner Bot instruction lacks built-in guidance: %q", bot.Harness.Context.Instruction)
		}
	}
	if !ownerFound {
		t.Fatalf("seeded Owner Bot %q missing from /v1/bots: %+v", ownerBotID, bots.Bots)
	}
}
