// Media-selection context (issue jixoai/keel#133, PR2).
//
// The runner resolves the attempt's execution binding once and stamps its media
// choice on the tool-execution context. The media tools read it here; the value
// is a transient transport fact, never persisted. The type is plain data (two
// provider/model pairs) on purpose: the kernel loop must not import the product
// domain package that owns a Bot document, the same split SurfaceModelBinding
// already follows. The product layer projects botteam.ModelRef onto these
// strings.
//
// Absence means "the Bot declared no model for this family": the media tool
// then uses the tenant family default. A present but half reference is carried
// as-is; the media tool validates it against the live resolution and fails
// closed.

package agentcore

import "context"

// MediaModelRef is one media family's selected provider and wire model. It
// carries no credential.
type MediaModelRef struct {
	ProviderID string
	ModelID    string
}

// IsZero reports whether neither half is set.
func (r MediaModelRef) IsZero() bool { return r.ProviderID == "" && r.ModelID == "" }

// Complete reports whether both halves are set.
func (r MediaModelRef) Complete() bool { return r.ProviderID != "" && r.ModelID != "" }

// MediaSelection is one attempt's image/video model choice. The zero value
// means the Bot declared no media model; each family is independent.
type MediaSelection struct {
	Image MediaModelRef
	Video MediaModelRef
}

// IsZero reports whether neither family names a model.
func (s MediaSelection) IsZero() bool { return s.Image.IsZero() && s.Video.IsZero() }

type mediaSelectionKey struct{}

// WithMediaSelection returns a context carrying the attempt's media model
// choice. A zero selection leaves the context unchanged: absence is the tenant
// family default, not an explicit empty choice.
func WithMediaSelection(ctx context.Context, selection MediaSelection) context.Context {
	if selection.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, mediaSelectionKey{}, selection)
}

// MediaSelectionFromContext returns the attempt's media model choice. ok is
// false when no selection was stamped on the context.
func MediaSelectionFromContext(ctx context.Context) (MediaSelection, bool) {
	selection, ok := ctx.Value(mediaSelectionKey{}).(MediaSelection)
	return selection, ok
}
