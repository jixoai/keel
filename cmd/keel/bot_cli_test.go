package main

// CLI contract tests for the Bot/TeamBot product surface (A4.2b3a): the
// commands speak /v1/bots and /v1/team-bots, carry the account login + CSRF
// (or a bot key), and the retired `keel agent` / `keel team` names are unknown
// commands, not aliases.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBotCLIListsAndShowsOverBotEndpoints(t *testing.T) {
	fake := newFakeProductAPI(t)
	fake.bots["support-1"] = map[string]any{
		"botId": "support-1", "name": "Support One", "profileId": "p-1",
		"modelKind": "text", "defaultModel": map[string]any{"providerId": "magpie", "modelId": "qwen"},
		"harness": map[string]any{"tools": []any{"bash"}, "context": map[string]any{"permissions": []any{"session.read"}}},
	}
	setAccountEnv(t, "owner", "correct horse")
	code, stdout, stderr := runCLI(t, "bot", "list", "--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "support-1") || !strings.Contains(stdout, "magpie/qwen") {
		t.Fatalf("list output:\n%s", stdout)
	}
	fake.lastRequest(t, "GET", "/v1/bots")

	code, stdout, stderr = runCLI(t, "bot", "show", "support-1", "--server", fake.server.URL)
	if code != 0 || !strings.Contains(stdout, "permissions: session.read") {
		t.Fatalf("show exit=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
}

func TestBotCLICreateCarriesHarnessAndDefaultModel(t *testing.T) {
	fake := newFakeProductAPI(t)
	setAccountEnv(t, "owner", "correct horse")
	code, _, stderr := runCLI(t, "bot", "create",
		"--server", fake.server.URL,
		"--name", "Support One",
		"--profile", "11111111-1111-1111-1111-111111111111",
		"--model-kind", "text",
		"--provider", "magpie",
		"--model", "qwen",
		"--tools", "bash,read",
		"--permissions", "session.read,session.write",
		"--instruction", "Be kind.",
	)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	request := fake.lastRequest(t, "POST", "/v1/bots")
	if !strings.HasPrefix(request.Auth, "Bearer keel_sess_") {
		t.Fatalf("the write carried no human session bearer: %q", request.Auth)
	}
	var body struct {
		Name         string            `json:"name"`
		ProfileID    string            `json:"profileId"`
		ModelKind    string            `json:"modelKind"`
		DefaultModel map[string]string `json:"defaultModel"`
		Harness      struct {
			Tools   []string `json:"tools"`
			Context struct {
				Instruction string   `json:"instruction"`
				Permissions []string `json:"permissions"`
			} `json:"context"`
		} `json:"harness"`
	}
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatalf("body %s: %v", request.Body, err)
	}
	if body.Name != "Support One" || body.ProfileID != "11111111-1111-1111-1111-111111111111" ||
		body.ModelKind != "text" {
		t.Fatalf("identity body = %+v", body)
	}
	if body.DefaultModel["providerId"] != "magpie" || body.DefaultModel["modelId"] != "qwen" {
		t.Fatalf("model = %+v", body.DefaultModel)
	}
	if len(body.Harness.Tools) != 2 || body.Harness.Tools[0] != "bash" || body.Harness.Tools[1] != "read" {
		t.Fatalf("tools = %+v", body.Harness.Tools)
	}
	if body.Harness.Context.Instruction != "Be kind." || len(body.Harness.Context.Permissions) != 2 {
		t.Fatalf("context = %+v", body.Harness.Context)
	}
}

func TestBotCLIStartInvokesTheBot(t *testing.T) {
	fake := newFakeProductAPI(t)
	fake.bots["support-1"] = map[string]any{"botId": "support-1", "name": "Support One"}
	setAccountEnv(t, "owner", "correct horse")
	code, stdout, stderr := runCLI(t, "bot", "start", "support-1", "--server", fake.server.URL, "--text", "hello")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	request := fake.lastRequest(t, "POST", "/v1/bots/support-1/invoke")
	var body map[string]any
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body["text"] != "hello" {
		t.Fatalf("invoke body = %+v", body)
	}
	if !strings.Contains(stdout, "11111111-1111-1111-1111-111111111111") {
		t.Fatalf("start output:\n%s", stdout)
	}
}

func TestBotCLIBotKeyNeedsNoLogin(t *testing.T) {
	fake := newFakeProductAPI(t)
	setBotKeyEnv(t, "keel_bot_abcdefgh_secret")
	code, _, stderr := runCLI(t, "bot", "list", "--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	fake.mu.Lock()
	for _, request := range fake.requests {
		if request.Path == "/v1/auth/login" {
			fake.mu.Unlock()
			t.Fatal("a bot key performed an account login")
		}
	}
	fake.mu.Unlock()
	request := fake.lastRequest(t, "GET", "/v1/bots")
	if request.Auth != "Bearer keel_bot_abcdefgh_secret" {
		t.Fatalf("Authorization = %q", request.Auth)
	}
}

func TestBotKeyCreatePrintsThePlaintextOnce(t *testing.T) {
	fake := newFakeProductAPI(t)
	setAccountEnv(t, "owner", "correct horse")
	code, stdout, stderr := runCLI(t, "bot", "key-create", "support-1", "--server", fake.server.URL, "--label", "ci")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if strings.Count(stdout, "keel_bot_abcdefgh_plaintext") != 1 {
		t.Fatalf("the key plaintext must appear exactly once:\n%s", stdout)
	}
}

func TestTeamBotCLICreateRosterStart(t *testing.T) {
	fake := newFakeProductAPI(t)
	fake.teamBots["support-team"] = map[string]any{
		"teamBotId": "support-team", "name": "Support", "mission": "Resolve",
		"roster": []any{map[string]any{"botId": "captain", "role": "captain"}}, "revision": float64(1),
	}
	setAccountEnv(t, "owner", "correct horse")

	code, _, stderr := runCLI(t, "team-bot", "create", "--server", fake.server.URL,
		"--name", "Support", "--mission", "Resolve tickets",
		"--roster", "captain:captain,member:member")
	if code != 0 {
		t.Fatalf("create exit %d: %s", code, stderr)
	}
	request := fake.lastRequest(t, "POST", "/v1/team-bots")
	if !strings.Contains(string(request.Body), `"roster"`) {
		t.Fatalf("create body = %s", request.Body)
	}

	code, _, stderr = runCLI(t, "team-bot", "roster", "support-team", "--bot", "member",
		"--role", "member", "--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("roster exit %d: %s", code, stderr)
	}
	request = fake.lastRequest(t, "POST", "/v1/team-bots/support-team/roster")
	if !strings.Contains(string(request.Body), `"expectedRevision":1`) {
		t.Fatalf("roster body = %s", request.Body)
	}

	code, stdout, stderr := runCLI(t, "team-bot", "start", "support-team",
		"--server", fake.server.URL, "--text", "go")
	if code != 0 {
		t.Fatalf("start exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "bot_captain") {
		t.Fatalf("start output:\n%s", stdout)
	}
	fake.lastRequest(t, "POST", "/v1/team-bots/support-team/start")
}

func TestRetiredAgentAndTeamCommandsAreUnknown(t *testing.T) {
	for _, retired := range [][]string{
		{"agent", "list"},
		{"team", "list"},
	} {
		code, stdout, stderr := runCLI(t, retired...)
		if code != 2 {
			t.Fatalf("%v exit = %d, want 2 (stdout=%q)", retired, code, stdout)
		}
		if !strings.Contains(stderr, "unknown command") {
			t.Fatalf("%v stderr = %q, want an unknown-command refusal", retired, stderr)
		}
		if strings.Contains(stderr, "keel bot") && strings.Contains(stderr, "Manage the Agent") {
			t.Fatalf("%v still advertises the old surface: %s", retired, stderr)
		}
	}
}

func TestBotCLIUpdatePreservesUnchangedHarnessAndModel(t *testing.T) {
	fake := newFakeProductAPI(t)
	fake.bots["support-1"] = map[string]any{
		"botId": "support-1", "name": "Support One", "profileId": "p-1",
		"modelKind": "text", "defaultModel": map[string]any{"providerId": "magpie", "modelId": "qwen"},
		"harness": map[string]any{
			"tools":   []any{"bash", "read"},
			"context": map[string]any{"instruction": "old", "permissions": []any{"session.read"}},
		},
	}
	setAccountEnv(t, "owner", "correct horse")
	code, _, stderr := runCLI(t, "bot", "update", "support-1", "--instruction", "new",
		"--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	request := fake.lastRequest(t, "PATCH", "/v1/bots/support-1")
	var body struct {
		Harness struct {
			Tools   []string `json:"tools"`
			Context struct {
				Instruction string   `json:"instruction"`
				Permissions []string `json:"permissions"`
			} `json:"context"`
		} `json:"harness"`
		DefaultModel map[string]string `json:"defaultModel"`
	}
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatalf("body %s: %v", request.Body, err)
	}
	if len(body.Harness.Tools) != 2 || body.Harness.Context.Instruction != "new" ||
		len(body.Harness.Context.Permissions) != 1 {
		t.Fatalf("merged harness = %+v", body.Harness)
	}
	if _, present := body.DefaultModel["providerId"]; present {
		t.Fatalf("an untouched default model was rewritten: %+v", body.DefaultModel)
	}
}

// TestBotCLIMediaModels pins the two CLI facts this change adds: `bot show`
// prints the media references when the Bot declares them (and prints nothing
// when it does not), and `bot update --image-model` carries the untouched
// family over from the current document instead of erasing it.
func TestBotCLIMediaModels(t *testing.T) {
	fake := newFakeProductAPI(t)
	fake.bots["media-1"] = map[string]any{
		"botId": "media-1", "name": "Media One", "profileId": "p-1",
		"modelKind": "text", "defaultModel": map[string]any{"providerId": "magpie", "modelId": "qwen"},
		"media": map[string]any{
			"image": map[string]any{"providerId": "imgprov", "modelId": "img-1"},
			"video": map[string]any{"providerId": "vidprov", "modelId": "vid-1"},
		},
		"harness": map[string]any{"tools": []any{}, "context": map[string]any{"permissions": []any{}}},
	}
	setAccountEnv(t, "owner", "correct horse")
	code, stdout, stderr := runCLI(t, "bot", "show", "media-1", "--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("show exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "image model: imgprov/img-1") ||
		!strings.Contains(stdout, "video model: vidprov/vid-1") {
		t.Fatalf("show output lost the media lines:\n%s", stdout)
	}

	// Changing only the image model keeps the stored video reference (a media
	// edit replaces the whole document, so the CLI must carry the other family
	// over itself).
	code, _, stderr = runCLI(t, "bot", "update", "media-1",
		"--image-provider", "imgprov", "--image-model", "img-2",
		"--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("update exit=%d stderr=%s", code, stderr)
	}
	request := fake.lastRequest(t, "PATCH", "/v1/bots/media-1")
	var body struct {
		Media map[string]map[string]string `json:"media"`
	}
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatalf("body %s: %v", request.Body, err)
	}
	if body.Media["image"]["modelId"] != "img-2" || body.Media["image"]["providerId"] != "imgprov" {
		t.Fatalf("image family = %+v", body.Media["image"])
	}
	if body.Media["video"]["providerId"] != "vidprov" || body.Media["video"]["modelId"] != "vid-1" {
		t.Fatalf("video family was not carried over: %+v", body.Media["video"])
	}

	// An explicitly emptied family is the clear.
	code, _, stderr = runCLI(t, "bot", "update", "media-1",
		"--image-provider", "", "--image-model", "",
		"--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("clear exit=%d stderr=%s", code, stderr)
	}
	request = fake.lastRequest(t, "PATCH", "/v1/bots/media-1")
	body.Media = nil
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatalf("body %s: %v", request.Body, err)
	}
	if body.Media["image"]["providerId"] != "" || body.Media["image"]["modelId"] != "" {
		t.Fatalf("clear image = %+v", body.Media["image"])
	}

	// The JSON projection mirrors the HTTP shape: media is absent when unset
	// (the CLI view uses omitzero, like the server view).
	fake.bots["media-none"] = map[string]any{
		"botId": "media-none", "name": "Media None", "profileId": "p-1",
		"modelKind": "text", "defaultModel": map[string]any{"providerId": "magpie", "modelId": "qwen"},
		"harness": map[string]any{"tools": []any{}, "context": map[string]any{"permissions": []any{}}},
	}
	code, stdout, stderr = runCLI(t, "bot", "show", "media-none", "--json", "--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("show json exit=%d stderr=%s", code, stderr)
	}
	var shown struct {
		Bot map[string]json.RawMessage `json:"bot"`
	}
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil {
		t.Fatalf("show json %s: %v", stdout, err)
	}
	if _, present := shown.Bot["media"]; present {
		t.Fatalf("unset media leaked into the CLI JSON projection: %s", stdout)
	}

	// list --json uses the same view: a pre-media Bot must not grow "media":{}.
	code, stdout, stderr = runCLI(t, "bot", "list", "--json", "--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("list json exit=%d stderr=%s", code, stderr)
	}
	var listed struct {
		Bots []map[string]json.RawMessage `json:"bots"`
	}
	if err := json.Unmarshal([]byte(stdout), &listed); err != nil {
		t.Fatalf("list json %s: %v", stdout, err)
	}
	for _, entry := range listed.Bots {
		var id string
		_ = json.Unmarshal(entry["botId"], &id)
		if id == "media-none" {
			if _, present := entry["media"]; present {
				t.Fatalf("unset media leaked into the CLI list JSON: %s", stdout)
			}
		}
	}
}

// TestBotCLICreateRejectsHalfMediaReference pins that create never sends a half
// reference: there is no stored document to carry the other half from, so the
// CLI refuses the flag combination locally instead of letting the API 400.
func TestBotCLICreateRejectsHalfMediaReference(t *testing.T) {
	fake := newFakeProductAPI(t)
	setAccountEnv(t, "owner", "correct horse")
	code, _, stderr := runCLI(t, "bot", "create",
		"--name", "Half", "--profile", "p-1", "--model-kind", "text",
		"--provider", "magpie", "--model", "qwen",
		"--image-provider", "imgprov",
		"--server", fake.server.URL)
	if code != 2 {
		t.Fatalf("create half exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "--image-provider and --image-model must be set together") {
		t.Fatalf("stderr = %s", stderr)
	}
	if count := fake.countRequests("POST", "/v1/bots"); count != 0 {
		t.Fatalf("CLI sent %d create request(s) for a half reference", count)
	}
}

// TestBotCLIMediaModelHalfRepoint pins the CLI parity with defaultModel: a
// single-half edit (--image-model only) carries the other half over, so a
// repoint is never sent as the half reference the API would refuse. An
// explicitly emptied flag still clears.
func TestBotCLIMediaModelHalfRepoint(t *testing.T) {
	fake := newFakeProductAPI(t)
	fake.bots["media-2"] = map[string]any{
		"botId": "media-2", "name": "Media Two", "profileId": "p-1",
		"modelKind": "text", "defaultModel": map[string]any{"providerId": "magpie", "modelId": "qwen"},
		"media": map[string]any{
			"image": map[string]any{"providerId": "imgprov", "modelId": "img-1"},
			"video": map[string]any{"providerId": "vidprov", "modelId": "vid-1"},
		},
		"harness": map[string]any{"tools": []any{}, "context": map[string]any{"permissions": []any{}}},
	}
	setAccountEnv(t, "owner", "correct horse")

	code, _, stderr := runCLI(t, "bot", "update", "media-2", "--image-model", "img-2",
		"--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("update exit=%d stderr=%s", code, stderr)
	}
	request := fake.lastRequest(t, "PATCH", "/v1/bots/media-2")
	var body struct {
		Media map[string]map[string]string `json:"media"`
	}
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatalf("body %s: %v", request.Body, err)
	}
	if body.Media["image"]["providerId"] != "imgprov" || body.Media["image"]["modelId"] != "img-2" {
		t.Fatalf("half repoint image = %+v", body.Media["image"])
	}
	if body.Media["video"]["modelId"] != "vid-1" {
		t.Fatalf("untouched video = %+v", body.Media["video"])
	}

	// An explicitly emptied half clears the whole family: a half reference is a
	// shape the API refuses, so the CLI never sends one.
	code, _, stderr = runCLI(t, "bot", "update", "media-2", "--image-provider", "",
		"--server", fake.server.URL)
	if code != 0 {
		t.Fatalf("clear exit=%d stderr=%s", code, stderr)
	}
	request = fake.lastRequest(t, "PATCH", "/v1/bots/media-2")
	body.Media = nil
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatalf("body %s: %v", request.Body, err)
	}
	if body.Media["image"]["providerId"] != "" || body.Media["image"]["modelId"] != "" {
		t.Fatalf("clear image = %+v, want both halves empty", body.Media["image"])
	}
	if body.Media["video"]["modelId"] != "vid-1" {
		t.Fatalf("clear disturbed the other family: %+v", body.Media["video"])
	}
}

// TestBotCLIUpdateHalfMediaOnEmptyFamilyFails pins the P2 boundary: a
// half-supplied family cannot be completed from an empty stored family, so the
// CLI refuses it locally (incomplete_model, both flags named) instead of
// silently clearing the family and discarding the flag.
func TestBotCLIUpdateHalfMediaOnEmptyFamilyFails(t *testing.T) {
	fake := newFakeProductAPI(t)
	fake.bots["media-empty"] = map[string]any{
		"botId": "media-empty", "name": "Media Empty", "profileId": "p-1",
		"modelKind": "text", "defaultModel": map[string]any{"providerId": "magpie", "modelId": "qwen"},
		"harness": map[string]any{"tools": []any{}, "context": map[string]any{"permissions": []any{}}},
	}
	setAccountEnv(t, "owner", "correct horse")
	code, _, stderr := runCLI(t, "bot", "update", "media-empty", "--video-model", "vid-2",
		"--server", fake.server.URL)
	if code == 0 {
		t.Fatalf("half media update on an empty family exited 0 (silent clear): stderr=%s", stderr)
	}
	if !strings.Contains(stderr, "incomplete_model") {
		t.Fatalf("stderr does not name incomplete_model: %s", stderr)
	}
	if !strings.Contains(stderr, "--video-provider") || !strings.Contains(stderr, "--video-model") {
		t.Fatalf("stderr does not name both video flags: %s", stderr)
	}
	if count := fake.countRequests("PATCH", "/v1/bots/media-empty"); count != 0 {
		t.Fatalf("CLI sent %d PATCH request(s) for a half reference", count)
	}
}
