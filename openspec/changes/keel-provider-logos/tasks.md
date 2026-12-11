# Tasks: keel-provider-logos

> Scope: issue #144 / UI track #161. Three surfaces, one mapping, one component,
> local assets with recorded provenance. Layout work (#147) stays out of scope.

## 1. Audit and asset provenance

- [x] 1.1 Locate zcode's provider-logo implementation: builtin `logo.key`
      declarations in `config/provider/zcode-builtin.json` (18 keys) and the
      renderer's `{light, dark}` data-URI/PNG table. Record that the assets sit
      in the proprietary `app.asar` with no redistribution grant in
      `THIRD-PARTY-NOTICES.md`, so they are not copied.
      Evidence: proposal.md §Why; docs/PROVIDER-LOGOS.md §zcode.
- [x] 1.2 Obtain the marks from a licensed source:
      `@lobehub/icons-static-svg@1.107.0` (MIT, Copyright © LobeHub). Keep
      brand-colour marks as published; recolour the single-ink marks to the
      theme foreground for light/dark. Record providerId → file → source URL →
      licence in `docs/PROVIDER-LOGOS.md`.
- [x] 1.3 Add the 17 local SVGs under `web/assets/provider-logos/` (12 vendors;
      the five mono vendors get a `-dark` ink variant).

## 2. Mapping and component

- [x] 2.1 Add `web/src/data/provider-logos.ts`: entries, aliases
      (`gemini`, `kimi`, `bigmodel`, `siliconcloud`, `lm-studio`, …), the
      explicit unbranded list (`apikeyfan`, `wandapi`), and pure lookups. An
      unknown id returns `undefined` — never a fallback to another brand.
- [x] 2.2 Add `web/src/ui/provider-logo.tsx`: `ProviderLogo` with `sm`/`md`/`lg`
      token sizes, `providerLogoBox`, the pure `providerLogoView` decision,
      scheme-aware assets, fixed box, one neutral placeholder, image load/error
      handling, and no drawing on the terminal target.
- [x] 2.3 Kit hooks: `CardHeader.leading` (a mark before the heading column) and
      `Select.triggerLeading` / `Select.renderItemLeading` (the model picker's
      trigger and rows). Defaults render exactly as before.

## 3. Wire the three surfaces

- [x] 3.1 Provider list: `settings.tsx` ProviderCard header (logo beside the
      name), CurrentModelCard (selected provider), and the Add Provider preset
      tiles.
- [x] 3.2 Model cards: `model-picker.tsx` provider group header and every
      `PickerModelRow`.
- [x] 3.3 Bot model picker: `books/bots.tsx` `bot-default-model` trigger and
      options, the create dialog's `bot-create-model`, and the Bot list's model
      column.

## 4. Tests

- [x] 4.1 Mapping coverage: every `PROVIDER_PRESETS` id is either branded or in
      the documented unbranded list; every catalog entry is a preset id; each
      entry carries name/source/licence and non-empty assets.
- [x] 4.2 Unknown ids (`s2api`, `a6api`, `magpie`, `openai-compatible`, empty)
      resolve to the placeholder and never to a catalog entry.
- [x] 4.3 Load-error fallback: a failed asset URL renders the placeholder with
      the same box as the loaded logo for every provider × scheme × size.
- [x] 4.4 Alias resolution and scheme variants (mono entries differ light/dark;
      brand entries share one file).
      Evidence: `nsh test --target tui src/data/provider-logos.test.ts` 5/5.

## 5. Evidence

- [x] 5.1 `nsh check` (web) passes.
- [x] 5.2 `node scripts/kit-size-lint.mjs --web web`,
      `node scripts/kit-icon-lint.mjs --web web`,
      `node scripts/kit-imports.mjs --web web` all clean; no exemption added.
- [x] 5.3 Relevant TUI tests: provider-logos 5/5, settings-models 28/28,
      App.tui 16/16, bots-teams.
- [x] 5.4 Scripted browser evidence: `scripts/provider-logos-evidence.mjs`
      captures Provider list, model cards and Bot model picker at 1280/390 for
      the baseline (`7384f929`) and this change, asserts logo boxes, loading
      and failure placeholders, no horizontal overflow, and writes
      `evidence/index.html` + `report.json`.
- [x] 5.5 `openspec validate keel-provider-logos --strict`.

## 6. Explicitly not in this change

- [ ] 6.1 Vendor press-kit replacements for the MIT-sourced drawings, if a
  vendor objects to the collection's copy (each row in
  `docs/PROVIDER-LOGOS.md` names the file to swap).
- [ ] 6.2 Signed/store logos for the two unbranded relays once they publish a
  licensed press asset.
- [ ] 6.3 Layout work (#147): no layout file is touched here.
