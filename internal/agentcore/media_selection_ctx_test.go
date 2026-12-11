package agentcore

import (
	"context"
	"testing"
)

// TestWithMediaSelectionClearsInheritedSelection pins the attempt boundary: a
// zero selection is a real fact and must replace, not preserve, a parent
// context's choice. Otherwise an out-of-band tool call could inherit a previous
// attempt's Bot media model.
func TestWithMediaSelectionClearsInheritedSelection(t *testing.T) {
	parent := WithMediaSelection(context.Background(), MediaSelection{
		Image: MediaModelRef{ProviderID: "img-bot", ModelID: "img-bot-1"},
		Video: MediaModelRef{ProviderID: "vid-bot", ModelID: "vid-bot-1"},
	})
	child := WithMediaSelection(parent, MediaSelection{})
	got, ok := MediaSelectionFromContext(child)
	if !ok {
		t.Fatal("a zero selection must still be stamped on the child context")
	}
	if !got.IsZero() {
		t.Fatalf("child selection = %+v, want the zero value", got)
	}
}
