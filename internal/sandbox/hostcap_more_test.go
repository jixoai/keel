package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

func TestHostCommandMappingValidationAndSymlinkSwap(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	executable := writeMappedExecutable(t, execRoot, "emit", "printf 'ok\\n'\n")

	catalog, err := NewCatalogWithHost([]string{hostRoot}, nil, []string{execRoot}, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	tenant := uuid.New()
	owner := Owner{TenantID: tenant, BotID: "bot-owner"}

	// A virtual sandbox cannot map host executables.
	virtual := Definition{
		Name: "v", Kind: KindVirtual, Owner: owner,
		Commands: CommandPolicy{Default: ModeDeny, Rules: []CommandRule{
			{Mode: ModeAllow, Name: "emit", Executable: executable},
		}},
	}
	if _, err := catalog.Validate(virtual); CodeOf(err) != CodeInvalid {
		t.Fatalf("virtual host command = %v, want invalid", err)
	}
	// A deny rule cannot carry an executable.
	denyDef := hostCommandSandbox(tenant, hostRoot, CommandRule{Mode: ModeDeny, Name: "emit", Executable: executable})
	if _, err := catalog.Validate(denyDef); CodeOf(err) != CodeInvalid {
		t.Fatalf("deny executable = %v, want invalid", err)
	}
	// An executable outside the configured host command roots is refused.
	outside := t.TempDir()
	outsideExec := writeMappedExecutable(t, outside, "outside", "exit 0\n")
	bad := hostCommandSandbox(tenant, hostRoot, CommandRule{Mode: ModeAllow, Name: "outside", Executable: outsideExec})
	if _, err := catalog.Validate(bad); CodeOf(err) != CodeHostCommandDenied {
		t.Fatalf("outside executable = %v, want %v", err, CodeHostCommandDenied)
	}
	// A non-executable file is refused.
	plain := filepath.Join(execRoot, "plain")
	if err := os.WriteFile(plain, []byte("not exec"), 0o644); err != nil {
		t.Fatal(err)
	}
	nonExec := hostCommandSandbox(tenant, hostRoot, CommandRule{Mode: ModeAllow, Name: "plain", Executable: plain})
	if _, err := catalog.Validate(nonExec); CodeOf(err) != CodeInvalid {
		t.Fatalf("non-executable = %v, want invalid", err)
	}

	// Run-time symlink swap: the executable stored at create is replaced by a
	// symlink to a binary outside the allowed roots; run must refuse before the
	// session is built.
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(tenant)
	def := hostCommandSandbox(tenant, hostRoot, CommandRule{Mode: ModeAllow, Name: "emit", Executable: executable})
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	stored := created.Commands.Rules[0].Executable
	if err := os.Remove(stored); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/bin/sh", stored); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "emit"}); CodeOf(err) != CodeHostCommandDenied {
		t.Fatalf("symlink swap = %v, want %v", err, CodeHostCommandDenied)
	}
}
