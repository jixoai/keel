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
// wrong family, provider not executable) instead of being reported as "not
// found". Targets store the provider/model metadata only: for image/video the
// credential is resolved and the wire client constructed when the route is
// actually used, so building this route map (and a host republish) never touches
// the secret store; TTS/STT/decision keep their existing Build-time preflight.
//
// The default route keeps the pre-media behaviour: the tenant's selection (or
// first enabled family model) is what a run without a Bot choice uses, and a
// missing credential is the typed missing_credentials failure. A Bot route is
// stricter because the reference is the Bot's configuration: a missing
// credential there is a config error too.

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

// mediaRouteTarget is one model's static route metadata. reason is set when the
// target cannot execute for a configuration reason known without resolving a
// credential (demo provider, non-executable provider, disabled model).
type mediaRouteTarget struct {
	provider modelcfg.ProviderView
	model    modelcfg.ModelView
	reason   string
}

// mediaRouteMap resolves one family's provider for an attempt.
type mediaRouteMap[P any] struct {
	family  string
	target  *mediaRouteTarget // default route (tenant family default)
	targets map[mediaModelKey]mediaRouteTarget
	// catalog maps every resolved image/video model to its family so a Bot
	// reference to another family gets the family error, not "missing".
	catalog map[mediaModelKey]string
	opts    Options
	build   func(modelcfg.ProviderView, modelcfg.ModelView, string) (P, error)
	// missing is the default-route stand-in for a provider whose credential
	// cannot be resolved: it implements P and returns the typed
	// missing_credentials error without a request.
	missing func(string) P
}

func newMediaRouteMap[P any](
	family string,
	catalog map[mediaModelKey]string,
	opts Options,
	build func(modelcfg.ProviderView, modelcfg.ModelView, string) (P, error),
	missing func(string) P,
) *mediaRouteMap[P] {
	return &mediaRouteMap[P]{
		family:  family,
		targets: make(map[mediaModelKey]mediaRouteTarget),
		catalog: catalog,
		opts:    opts,
		build:   build,
		missing: missing,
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
		if m.target == nil {
			return zero, botMediaConfigError(m.family,
				fmt.Sprintf("no executable %s model is configured", m.family))
		}
		return m.materialize(*m.target, false)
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
	return m.materialize(target, true)
}

// materialize resolves one target's credential and constructs its wire client
// at call time. botRoute selects the error shape: a Bot's own configuration
// problem is a config error, while the default route keeps the historical
// missing_credentials provider.
func (m *mediaRouteMap[P]) materialize(target mediaRouteTarget, botRoute bool) (P, error) {
	var zero P
	if target.reason != "" {
		return zero, botMediaConfigError(m.family, target.reason)
	}
	apiKey, reason := credential(m.opts, target.provider)
	if reason != "" {
		if botRoute {
			return zero, botMediaConfigError(m.family, fmt.Sprintf(
				"provider %s has no usable credential: %s", target.provider.ProviderID, reason))
		}
		if m.missing == nil {
			return zero, botMediaConfigError(m.family, reason)
		}
		return m.missing(reason), nil
	}
	wire, err := m.build(target.provider, target.model, apiKey)
	if err != nil {
		return zero, botMediaConfigError(m.family, fmt.Sprintf(
			"provider %s cannot be built: %s", target.provider.ProviderID, err.Error()))
	}
	return wire, nil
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

// buildMediaRouteMap records every declared model of one family with its static
// route metadata. It resolves no credential and constructs no wire client: a
// host republish must stay IO-free, and the credential is resolved when the
// route is actually used. build and missing are the family's lazy
// materialization hooks.
func buildMediaRouteMap[P any](
	resolved resolved,
	opts Options,
	family string,
	catalog map[mediaModelKey]string,
	build func(modelcfg.ProviderView, modelcfg.ModelView, string) (P, error),
	missing func(string) P,
) *mediaRouteMap[P] {
	routes := newMediaRouteMap(family, catalog, opts, build, missing)
	for _, provider := range resolved.resolution.Providers {
		for _, model := range provider.Models {
			if model.ProviderType != family {
				continue
			}
			key := mediaModelKey{ProviderID: provider.ProviderID, ModelID: model.ModelID}
			target := mediaRouteTarget{provider: provider, model: model}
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
			}
			routes.targets[key] = target
		}
	}
	return routes
}
