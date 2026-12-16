package sandboxguardian

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sandbox"
)

// TestGuardianPromptNamesTheDeclaringSandbox pins the inherited-protection
// prompt: when a sibling run is intercepted by another definition's guardian,
// the declaring owner sees both the running sandbox and the definition that
// declared the rule.
func TestGuardianPromptNamesTheDeclaringSandbox(t *testing.T) {
	sourceID := uuid.New()
	prompt := guardianPrompt(sandbox.GuardianRequest{
		ID:                "req-1",
		SandboxID:         uuid.New(),
		SandboxName:       "sibling",
		SourceSandboxID:   sourceID,
		SourceSandboxName: "guarded",
		Kind:              "file",
		Rule:              "/host/secret.txt",
		Subject:           "/host/secret.txt",
		CallerBot:         "bot-b",
		CallerSessionID:   uuid.New(),
	})
	for _, want := range []string{
		"Sandbox: sibling",
		"Declared by sandbox: guarded (" + sourceID.String() + ")",
		`Rule: guardian file "/host/secret.txt"`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt %q does not contain %q", prompt, want)
		}
	}

	own := guardianPrompt(sandbox.GuardianRequest{
		ID: "req-2", SandboxID: uuid.New(), SandboxName: "guarded",
		Kind: "file", Rule: "/host/secret.txt", Subject: "/host/secret.txt",
		CallerBot: "bot-a", CallerSessionID: uuid.New(),
	})
	if strings.Contains(own, "Declared by sandbox:") {
		t.Fatalf("own-rule prompt unexpectedly names a declaring sandbox: %q", own)
	}
}
