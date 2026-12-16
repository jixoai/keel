package modelcfg

import (
	"sort"
)

// Effective pricing resolution for the models-json baseline + context tiers
// shape. Prices are display/metering metadata only; this helper never affects
// executability and is never placed in a request patch.

// BasePriceLine returns the model's baseline price line. When the models-json
// shape carried an explicit baseline it is authoritative; legacy flat pricing
// blocks (input/output/cacheRead/cacheWrite) are projected into the same line
// so both document generations resolve through one helper. Absent fields stay
// nil: missing upstream price is never turned into zero.
func (p *Pricing) BasePriceLine() PriceLine {
	if p == nil {
		return PriceLine{}
	}
	var line PriceLine
	if p.Baseline != nil {
		line = clonePriceLine(*p.Baseline)
	}
	// The legacy flat fields are the executable/display mirror of the base
	// line; when set they are the effective base values (a legacy exact rule
	// may override only the flat key while a snapshot baseline stays beside
	// it). Nil fields keep the baseline value instead of inventing zero.
	if p.Input != nil {
		line.Input = copyPriceValue(p.Input)
	}
	if p.Output != nil {
		line.Output = copyPriceValue(p.Output)
	}
	if p.CacheRead != nil {
		line.CacheRead = copyPriceValue(p.CacheRead)
	}
	if p.CacheWrite != nil {
		line.CacheWrite = copyPriceValue(p.CacheWrite)
	}
	return line
}

// EffectivePrice resolves the price line that applies at contextTokens. It
// uses the highest tier whose MinContextTokens is <= contextTokens, falling
// back field-by-field to lower applicable tiers and finally to the baseline;
// a context below the first threshold returns the baseline. A negative context
// is treated as below every threshold.
func (p *Pricing) EffectivePrice(contextTokens int) PriceLine {
	line := p.BasePriceLine()
	if p == nil || len(p.Tiers) == 0 {
		return line
	}
	tiers := append([]PriceTier(nil), p.Tiers...)
	sort.SliceStable(tiers, func(i, j int) bool {
		return tiers[i].MinContextTokens < tiers[j].MinContextTokens
	})
	for _, tier := range tiers {
		if tier.MinContextTokens > contextTokens {
			break
		}
		line = overlayPriceLine(line, tier.Baseline)
	}
	return line
}

// EffectivePrice is EffectivePriceForContext for a resolved model view. A
// model without a pricing block yields an all-nil line (no declared price),
// never a fabricated zero.
func (m ModelView) EffectivePrice(contextTokens int) PriceLine {
	return m.Pricing.EffectivePrice(contextTokens)
}

// EffectivePriceForContext is the package-level form for a raw pricing block.
func EffectivePriceForContext(pricing *Pricing, contextTokens int) PriceLine {
	return pricing.EffectivePrice(contextTokens)
}

func overlayPriceLine(base, tier PriceLine) PriceLine {
	if tier.Input != nil {
		base.Input = copyPriceValue(tier.Input)
	}
	if tier.Output != nil {
		base.Output = copyPriceValue(tier.Output)
	}
	if tier.CacheRead != nil {
		base.CacheRead = copyPriceValue(tier.CacheRead)
	}
	if tier.CacheWrite != nil {
		base.CacheWrite = copyPriceValue(tier.CacheWrite)
	}
	if tier.Reasoning != nil {
		base.Reasoning = copyPriceValue(tier.Reasoning)
	}
	if tier.InputAudio != nil {
		base.InputAudio = copyPriceValue(tier.InputAudio)
	}
	if tier.OutputAudio != nil {
		base.OutputAudio = copyPriceValue(tier.OutputAudio)
	}
	return base
}

func copyPriceValue(value *float64) *float64 {
	if value == nil {
		return nil
	}
	out := *value
	return &out
}

func clonePriceLine(line PriceLine) PriceLine {
	return PriceLine{
		Input:       copyPriceValue(line.Input),
		Output:      copyPriceValue(line.Output),
		CacheRead:   copyPriceValue(line.CacheRead),
		CacheWrite:  copyPriceValue(line.CacheWrite),
		Reasoning:   copyPriceValue(line.Reasoning),
		InputAudio:  copyPriceValue(line.InputAudio),
		OutputAudio: copyPriceValue(line.OutputAudio),
	}
}
