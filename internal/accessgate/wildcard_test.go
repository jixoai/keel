package accessgate_test

// The trailing "{name...}" wildcard shape (issue #132, T4): the session file
// content route is a resource-key route whose remainder is the file path, so
// the matrix matcher must consume one or more segments and keep the slash-joined
// path for the handler, while the literal manifest route keeps winning for its
// own exact path.

import (
	"net/http"
	"testing"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
)

func TestWildcardRouteMatchesOneOrMoreSegments(t *testing.T) {
	match, ok := accessgate.Match(http.MethodGet, "/v1/sessions/s1/files/a/b.html")
	if !ok {
		t.Fatal("no rule matched the wildcard file route")
	}
	if match.Rule.Pattern != "/v1/sessions/{id}/files/{path...}" {
		t.Fatalf("pattern = %q, want the file content rule", match.Rule.Pattern)
	}
	if match.Rule.Key != access.KeySessionRead || match.Rule.Mode != accessgate.ModeResourceKey {
		t.Fatalf("rule = %+v, want session.read resource key", match.Rule)
	}
	if match.Params["id"] != "s1" {
		t.Fatalf("id param = %q, want s1", match.Params["id"])
	}
	if match.Params["path"] != "a/b.html" {
		t.Fatalf("path param = %q, want a/b.html", match.Params["path"])
	}

	// One trailing segment is the minimum: a deeper path is the same route.
	deep, ok := accessgate.Match(http.MethodGet, "/v1/sessions/s1/files/a/b/c/d.txt")
	if !ok || deep.Params["path"] != "a/b/c/d.txt" || deep.Rule.Pattern != match.Rule.Pattern {
		t.Fatalf("deep match = %+v, ok=%v", deep, ok)
	}
}

func TestWildcardRouteRequiresASegment(t *testing.T) {
	// "/files" is the manifest list route, never the content route.
	match, ok := accessgate.Match(http.MethodGet, "/v1/sessions/s1/files")
	if !ok {
		t.Fatal("manifest list route stopped matching")
	}
	if match.Rule.Pattern != "/v1/sessions/{id}/files" {
		t.Fatalf("pattern = %q, want the literal manifest rule", match.Rule.Pattern)
	}
	// A trailing slash names no file: the gate fails closed instead of letting
	// the wildcard match an empty remainder.
	if _, ok := accessgate.Match(http.MethodGet, "/v1/sessions/s1/files/"); ok {
		t.Fatal("a trailing slash matched the wildcard content route")
	}
	if _, ok := accessgate.Match(http.MethodGet, "/v1/sessions//files/a"); ok {
		t.Fatal("an empty id segment matched the wildcard content route")
	}
}

func TestLiteralRoutesStillRankAboveTheWildcard(t *testing.T) {
	// The file-preview route and the manifest route are literals at the same
	// depth; neither may be shadowed by the files wildcard.
	for path, want := range map[string]string{
		"/v1/sessions/s1/file-preview": "/v1/sessions/{id}/file-preview",
		"/v1/sessions/s1/files":        "/v1/sessions/{id}/files",
		"/v1/sessions/s1/tasks":        "/v1/sessions/{id}/tasks",
	} {
		match, ok := accessgate.Match(http.MethodGet, path)
		if !ok {
			t.Fatalf("%s: no match", path)
		}
		if match.Rule.Pattern != want {
			t.Fatalf("%s matched %q, want %q", path, match.Rule.Pattern, want)
		}
	}
}

func TestWildcardMatrixValidates(t *testing.T) {
	// The whole matrix, including the wildcard rule, must stay shape-consistent:
	// duplicate, malformed and unknown-mode declarations fail here.
	if err := accessgate.Validate(); err != nil {
		t.Fatal(err)
	}
}
