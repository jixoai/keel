package fileplugin_test

// The cross-session artifact read (issue #132, T4): read's optional sessionId
// resolves the named session's layerfs scope, while the ambient scope stays the
// caller's. The HTTP route is tested in internal/harnessapi; these tests pin
// the model tool's own argument contract.

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/fileplugin"
	"github.com/jixoai/keel/internal/kernel"
)

func TestReadNamedSessionReturnsThatSessionsArtifact(t *testing.T) {
	h := newHarness(t)
	child := uuid.New()
	h.mem.CreateSession(h.scope.TenantID, child)
	h.mem.EnqueueRun(h.scope.TenantID, child)
	if _, err := h.kernel.ClaimScope(h.ctx, kernel.Scope{TenantID: h.scope.TenantID, SessionID: child},
		"child-writer", time.Hour); err != nil {
		t.Fatal(err)
	}
	childScope := fileplugin.Scope{TenantID: h.scope.TenantID, SessionID: child}
	writeCtx := fileplugin.WithScope(h.ctx, childScope)
	writeCtx = fileplugin.WithCallID(writeCtx, "child-write-1")
	content := "<html>pelican bike</html>\n"
	written, err := h.service.Write(writeCtx, mustJSON(t, map[string]any{
		"path": "artifacts/pelican-bike.html", "content": content,
	}))
	if err != nil {
		t.Fatalf("write child artifact: %v", err)
	}

	// The ambient (parent) view does not contain the child's artifact. This is
	// the isolation the retrieval primitive exists to cross explicitly.
	if _, err := h.service.Read(h.call("parent-read"), mustJSON(t, map[string]any{
		"path": "artifacts/pelican-bike.html",
	})); fileplugin.CodeOf(err) != fileplugin.CodeNotFound {
		t.Fatalf("ambient read err = %v, want not_found", err)
	}

	page, err := h.service.Read(h.call("parent-read-named"), mustJSON(t, map[string]any{
		"path": "artifacts/pelican-bike.html", "sessionId": child.String(),
	}))
	if err != nil {
		t.Fatalf("named-session read: %v", err)
	}
	if page.Content != content {
		t.Fatalf("content = %q, want %q", page.Content, content)
	}
	if page.Hash != written.Hash {
		t.Fatalf("hash = %q, want the child manifest hash %q", page.Hash, written.Hash)
	}
}

func TestReadNamedSessionRejectsBadArguments(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name string
		args map[string]any
		code string
	}{
		{
			name: "invalid session id",
			args: map[string]any{"path": "a.txt", "sessionId": "not-a-uuid"},
			code: fileplugin.CodeInvalid,
		},
		{
			name: "oversized limit",
			args: map[string]any{"path": "a.txt", "limit": fileplugin.MaxReadLines + 1},
			code: fileplugin.CodeInvalid,
		},
		{
			name: "oversized path",
			args: map[string]any{"path": strings.Repeat("a", 1025)},
			code: fileplugin.CodeInvalid,
		},
		{
			name: "traversal",
			args: map[string]any{"path": "../secret"},
			code: fileplugin.CodeInvalid,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := h.service.Read(h.call("bad-"+tc.name), mustJSON(t, tc.args))
			if got := fileplugin.CodeOf(err); got != tc.code {
				t.Fatalf("code = %q, want %q (%v)", got, tc.code, err)
			}
		})
	}
}
