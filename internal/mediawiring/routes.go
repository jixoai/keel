package mediawiring

// Media route map (issue jixoai/keel#133, PR2).
//
// The tenant document still decides which families are wired and what the
// family default is. A Bot's stored media document is a per-attempt override:
// when it names a complete image/video reference, the route map resolves that
// exact provider/model against the same live resolution, and an unusable
// target is a typed config failure. It never falls back to the family default
// and never calls a provider while resolving the selection.
//
// Each family keeps a map of every declared family model, including disabled
// and incomplete ones, so a Bot reference gets a precise failure (disabled,
// wrong family, not executable) instead of being reported as "not found". The
// default route is built with the pre-media behaviour (including the typed
// missing_credentials failure when the provider's credential cannot be
// resolved); the Bot route is stricter because the reference is the Bot's
// configuration, so a missing credential there is a config error too.

import (
	"context"
	"fmt"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/mediaadapter"
	"github.com/jixoai/keel/internal/modelcfg"
)

// mediaModelKey is one resolved (provider, model) identity.
type mediaModelKey struct {
	ProviderID string
	ModelID    string
}

// mediaRouteTarget is one model's runtime route. ok is false when the target
// cannot execute; reason is then a sanitized explanation safe to show a model
// or an operator.
type mediaRouteTarget[P any] struct {
	provider P
	ok       bool
	reason   string
}

// mediaRouteMap resolves one family's provider for an attempt.
type mediaRouteMap[P any] struct {
	family  string
	target  mediaRouteTarget[P] // default route (tenant family default)
	targets map[mediaModelKey]mediaRouteTarget[P]
	// catalog maps every resolved image/video model to its family so a Bot
	// reference to another family gets the family error, not "missing".
	catalog map[mediaModelKey]string
}

func newMediaRouteMap[P any](family string, catalog map[mediaModelKey]string) *mediaRouteMap[P] {
	return &mediaRouteMap[P]{
		family:  family,
		targets: make(map[mediaModelKey]mediaRouteTarget[P]),
		catalog: catalog,
	}
}

// resolve returns the provider for this tool call. A selection naming no model
// for the family uses the tenant default. A selection naming a model uses that
// exact target or fails closed with *mediaadapter.Error{Kind: config}; any
// failure leaves the provider untouched, so no request can reach the wire.
func (m *mediaRouteMap[P]) resolve(ctx context.Context) (P, error) {
	var zero P
	selection, _ := agentcore.MediaSelectionFromContext(ctx)
	reference := mediaSelectionRef(selection, m.family)
	if reference.IsZero() {
		if m.target.ok {
			return m.target.provider, nil
		}
		reason := m.target.reason
		if reason == "" {
			reason = fmt.Sprintf("no executable %s model is configured", m.family)
		}
		return zero, botMediaConfigError(m.family, reason)
	}
	if !reference.Complete() {
		return zero, botMediaConfigError(m.family,
			"reference is incomplete; providerId and modelId must be set together")
	}
	key := mediaModelKey{ProviderID: reference.ProviderID, ModelID: reference.ModelID}
	family, found := m.catalog[key]
	if !found {
		return zero, botMediaConfigError(m.family, fmt.Sprintf(
			"model %s/%s does not exist in this deployment's model catalog",
			reference.ProviderID, reference.ModelID))
	}
	if family != m.family {
		return zero, botMediaConfigError(m.family, fmt.Sprintf(
			"model %s/%s is a %s model; the %s slot only accepts %s models",
			reference.ProviderID, reference.ModelID, family, m.family, m.family))
	}
	target, found := m.targets[key]
	if !found {
		return zero, botMediaConfigError(m.family, fmt.Sprintf(
			"model %s/%s has no %s route", reference.ProviderID, reference.ModelID, m.family))
	}
	if !target.ok {
		return zero, botMediaConfigError(m.family, target.reason)
	}
	return target.provider, nil
}

// mediaSelectionRef returns the reference the family names. The zero value is
// "this family was not selected".
func mediaSelectionRef(selection agentcore.MediaSelection, family string) agentcore.MediaModelRef {
	switch family {
	case FamilyImage:
		return selection.Image
	case FamilyVideo:
		return selection.Video
	default:
		return agentcore.MediaModelRef{}
	}
}

// botMediaConfigError is the fail-closed answer for a Bot media reference that
// cannot execute. It is a deployment/configuration fact of the Bot, not a
// request the caller can retry unchanged; the message never carries a
// credential.
func botMediaConfigError(family, reason string) *mediaadapter.Error {
	return &mediaadapter.Error{
		Family:  family,
		Op:      "generate",
		Kind:    mediaadapter.KindConfig,
		Message: fmt.Sprintf("bot media.%s: %s", family, reason),
	}
}

// resolvedMediaCatalog maps every resolved image/video model to its family.
func resolvedMediaCatalog(resolved resolved) map[mediaModelKey]string {
	catalog := make(map[mediaModelKey]string)
	for _, provider := range resolved.resolution.Providers {
		for _, model := range provider.Models {
			if model.ProviderType != FamilyImage && model.ProviderType != FamilyVideo {
				continue
			}
			key := mediaModelKey{ProviderID: provider.ProviderID, ModelID: model.ModelID}
			if _, exists := catalog[key]; !exists {
				catalog[key] = model.ProviderType
			}
		}
	}
	return catalog
}

// familyDeclared reports whether the tenant document declares at least one
// routable (non-demo) model of the family, regardless of enabled state. It
// decides whether a family tool must exist to fail closed for a Bot reference;
// an absent family still produces no tool, matching the pre-media behaviour.
func familyDeclared(resolved resolved, family string) bool {
	for _, provider := range resolved.resolution.Providers {
		if provider.API.Type == modelcfg.APITypeDemo {
			continue
		}
		for _, model := range provider.Models {
			if model.ProviderType == family {
				return true
			}
		}
	}
	return false
}

// routingImageProvider is the image provider a media tool holds: it resolves
// the attempt's media selection on every call and delegates to the selected
// provider. Resolution failures are typed config errors and never touch the
// wire.
type routingImageProvider struct {
	routes *mediaRouteMap[mediaadapter.ImageProvider]
}

func (p *routingImageProvider) GenerateImage(ctx context.Context, req mediaadapter.ImageRequest) (mediaadapter.ImageBatch, error) {
	if p == nil || p.routes == nil {
		return mediaadapter.ImageBatch{}, botMediaConfigError(FamilyImage, "no image route is configured")
	}
	provider, err := p.routes.resolve(ctx)
	if err != nil {
		return mediaadapter.ImageBatch{}, err
	}
	return provider.GenerateImage(ctx, req)
}

// routingVideoProvider is the video counterpart.
type routingVideoProvider struct {
	routes *mediaRouteMap[mediaadapter.VideoProvider]
}

func (p *routingVideoProvider) GenerateVideo(ctx context.Context, req mediaadapter.VideoRequest) (mediaadapter.VideoBatch, error) {
	if p == nil || p.routes == nil {
		return mediaadapter.VideoBatch{}, botMediaConfigError(FamilyVideo, "no video route is configured")
	}
	provider, err := p.routes.resolve(ctx)
	if err != nil {
		return mediaadapter.VideoBatch{}, err
	}
	return provider.GenerateVideo(ctx, req)
}

// buildMediaRouteMap resolves every declared model of one family. build is the
// family's wire constructor; it is called only for targets that pass the
// provider/credential gate. A target that fails any gate is kept with a reason
// so a Bot reference to it is a precise config failure.
func buildMediaRouteMap[P any](
	resolved resolved,
	opts Options,
	family string,
	catalog map[mediaModelKey]string,
	build func(modelcfg.ProviderView, modelcfg.ModelView, string) (P, error),
) *mediaRouteMap[P] {
	routes := newMediaRouteMap[P](family, catalog)
	for _, provider := range resolved.resolution.Providers {
		for _, model := range provider.Models {
			if model.ProviderType != family {
				continue
			}
			key := mediaModelKey{ProviderID: provider.ProviderID, ModelID: model.ModelID}
			target := mediaRouteTarget[P]{}
			switch {
			case provider.API.Type == modelcfg.APITypeDemo:
				target.reason = fmt.Sprintf(
					"provider %s is the demo provider and cannot execute a bot media selection",
					provider.ProviderID)
			case !provider.Executable:
				target.reason = fmt.Sprintf(
					"provider %s is not executable; model %s/%s cannot run",
					provider.ProviderID, provider.ProviderID, model.ModelID)
			case !model.Enabled:
				target.reason = fmt.Sprintf(
					"model %s/%s is disabled", provider.ProviderID, model.ModelID)
			default:
				apiKey, reason := credential(opts, provider)
				if reason != "" {
					target.reason = fmt.Sprintf(
						"provider %s has no usable credential: %s", provider.ProviderID, reason)
				} else {
					wire, err := build(provider, model, apiKey)
					if err != nil {
						target.reason = fmt.Sprintf(
							"provider %s cannot be built: %s", provider.ProviderID, err.Error())
					} else {
						target.provider = wire
						target.ok = true
					}
				}
			}
			routes.targets[key] = target
		}
	}
	return routes
}
