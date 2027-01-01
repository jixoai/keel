// Slice 1 smoke: the vendored Solid Glass layer renders through its barrel and
// its theme file is the stock one nsh loads (upstream brand, radii 14/11).
// The import gate is `scripts/solid-glass-imports.mjs`; this test is the render
// half of the same door.
import { setColorScheme, token } from "nsh";
import { expect, open, test } from "nsh/test";
import * as solidGlass from "./solid-glass";

const STOCK_BRAND = { light: "#2eb184", dark: "#54d2a4" } as const;

const brandOf = (scheme: "light" | "dark") => {
  setColorScheme(scheme);
  return String(token("brand")).replace(/ff$/, "");
};

test("TUI: vendored Solid Glass renders through the barrel and loads the stock theme in both schemes", async () => {
  // Scheme coverage is asserted through token(), the same read the harness does.
  // A single default-scheme render cannot pass this: each scheme is checked.
  expect(brandOf("light")).toBe(STOCK_BRAND.light);
  expect(brandOf("dark")).toBe(STOCK_BRAND.dark);
  expect(STOCK_BRAND.light).not.toBe(STOCK_BRAND.dark);

  setColorScheme("dark");
  const app = await open("./solid-glass.smoke.harness.tsx", { colorScheme: "dark" });
  const texts = app.texts();
  expect(texts).toContain("solid-glass smoke");
  expect(texts).toContain("Solid Glass Btn");
  // Stock Solid Glass dark brand; nsh normalises to 8-digit hex, so accept both.
  const brand = texts.find((text) => text.startsWith("brand="));
  expect([STOCK_BRAND.dark, `${STOCK_BRAND.dark}ff`].some((hex) => brand === `brand=${hex}`)).toBe(true);
  // Solid Glass's own radii (14 card / 11 control).
  expect(texts.find((text) => text.startsWith("radii="))).toBe("radii=14/11");
  // `sg-v2.14.1` publishes the three layout entries, the generic kit, the
  // Batch 1 families (date/time, color, emoji, data collections, toolbar,
  // drawer/scrollbar) and the Batch 2 families (editors; split/dock/nav/title
  // bar; menu): the barrel must forward them; the smoke checks one
  // representative per family, not every upstream symbol.
  expect(texts).toContain("appShell=function");
  expect(texts).toContain("nativeShell=function");
  expect(texts).toContain("unifiedShell=function");
  expect(texts).toContain("button=function");
  expect(texts).toContain("badge=function");
  expect(texts).toContain("calendar=function");
  expect(texts).toContain("colorPicker=function");
  expect(texts).toContain("emojiPicker=function");
  expect(texts).toContain("dataTable=function");
  expect(texts).toContain("toolbar=function");
  expect(texts).toContain("menuBar=function");
  expect(texts).toContain("drawer=function");
  expect(texts).toContain("scrollbar=function");
  expect(texts).toContain("accordionTrigger=function");
  expect(texts).toContain("accordionPanel=function");
  expect(texts).toContain("sgVersion=2.14.1");
  // sg-v2.1.0 additive surface (HUD primitives, HUD material, frameless
  // Windows caption helpers): absent on sg-v1.11.1, so these fail there.
  // sg-v2.1.0 GlassSwitch accessibilityLabel prop: names a bare/visible row by
  // its explicit label; on sg-v1.11.1 the prop is ignored and only the visible
  // label names the switch.
  expect(app.shows("label:smoke-switch-label")).toBe(true);
  expect(app.shows("label:visible-switch-label")).toBe(false);
  expect(texts).toContain("waveform=function");
  expect(texts).toContain("inlineConfirm=function");
  expect(texts).toContain("hudSurface=function");
  // sg-v2.1.1 additive RingMeter HUD instrument: absent on sg-v2.1.0, so
  // these fail on the previous pin.
  expect(texts).toContain("ringMeter=function");
  expect(texts).toContain("ringMeterTicks=function");
  // sg-v2.2.0 additive surface: SmallWindow layout + consumer components
  // (issue #135) + MenuSectionHeading. Absent on sg-v2.1.1, so these fail on
  // the previous pin.
  expect(texts).toContain("smallWindow=function");
  expect(texts).toContain("smallWindowTier=function");
  expect(texts).toContain("smallWindowLabel=function");
  expect(texts).toContain("itemGroup=function");
  expect(texts).toContain("listbox=function");
  expect(texts).toContain("status=function");
  expect(texts).toContain("passwordInput=function");
  expect(texts).toContain("pageHeader=function");
  expect(texts).toContain("menuSectionHeading=function");
  expect(texts).toContain("inputGroup=function");
  // sg-v2.3.0 additive surface: GradientText (tone gradient clipped to the
  // glyphs) and the streaming AI surfaces that adopt the shimmer tone
  // (`TurnStatus` label, streaming `Reasoning` summary). Absent on sg-v2.2.0,
  // so these fail on the previous pin.
  expect(texts).toContain("gradientText=function");
  expect(texts).toContain("Gradient smoke");
  // The gradient ink is transparent so the clipped gradient shows; the words
  // stay real text (screen readers and `shows` read them).
  expect(app.spanStyle("text:Gradient smoke")?.color).toBe("#00000000");
  expect(app.shows("text:smoke turn")).toBe(true);
  expect(app.spanStyle("text:smoke turn")?.color).toBe("#00000000");
  expect(app.shows("text:smoke reasoning")).toBe(true);
  expect(app.spanStyle("text:smoke reasoning")?.color).toBe("#00000000");
  // sg-v2.4.0 additive surface: AIChatView (the 36th public module
  // `src/sg/views/ai-chat/`) is barrel-exported alongside its provider/hook and
  // controller factory. Absent on sg-v2.3.2, so these fail on the previous pin.
  expect(texts).toContain("aiChatView=function");
  setColorScheme("dark");
});

test("TUI: sg-v2.11.0 Collapsible faces — framed one panel face, bare adds none", async () => {
  // sg-v2.11.0 additive optional `variant` (PR #186 `fix-sg-collapsible-bare`;
  // type `CollapsibleVariant` via the existing `export * from "./kit/navigation"`
  // — the barrel diff is empty). Rendered through Keel's barrel:
  // framed (default) root paints one panel() face (14 pt corners + the panel
  // shadow layers) with the row inset concentric at `concentric(R.card, 6)`
  // = 8; bare paints no root face (no fill, no shadow, no corners) and the
  // row takes `R.control` = 11. Non-vacuous: on sg-v2.10.0 `variant` is
  // ignored (the bare root becomes a framed 14 pt panel and the row 8), so
  // the bare assertions fail on the previous pin.
  const app = await open("./solid-glass.collapsible.harness.tsx", { colorScheme: "dark" });
  const framedRoot = app.viewStyle("id:smoke-collapsible-framed");
  expect(framedRoot?.cornerRadii).toEqual([14, 14, 14, 14]);
  expect((framedRoot?.boxShadow ?? []).length).toBe(3);
  const framedRow = app.viewStyle("id:smoke-collapsible-framed >> role:button[Framed smoke]");
  expect(framedRow?.cornerRadii).toEqual([8, 8, 8, 8]);
  expect(framedRow?.boxShadow ?? []).toEqual([]);
  const bareRoot = app.viewStyle("id:smoke-collapsible-bare");
  expect(bareRoot?.backgroundColor ?? null).toBe(null);
  expect(bareRoot?.boxShadow ?? []).toEqual([]);
  expect(bareRoot?.cornerRadii ?? null).toBe(null);
  const bareRow = app.viewStyle("id:smoke-collapsible-bare >> role:button[Bare smoke]");
  expect(bareRow?.cornerRadii).toEqual([11, 11, 11, 11]);
  expect(bareRow?.boxShadow ?? []).toEqual([]);
  // The host Card owns the only outer face.
  const host = app.viewStyle("id:smoke-collapsible-host");
  expect(host?.cornerRadii).toEqual([14, 14, 14, 14]);
  expect((host?.boxShadow ?? []).length).toBeGreaterThanOrEqual(1);
  // Both variants still toggle through their real triggers.
  expect(app.accessibility("role:button[Bare smoke]")?.expanded).toBe(true);
  setColorScheme("dark");
});

test("TUI: the Solid Glass barrel forwards the upstream public export surface", () => {
  // `export *` mirrors the upstream public index, so version metadata, the AI
  // kit and the effects kit are transitively available through Keel's barrel.
  // Assert one representative per group (not an exhaustive name list) so a
  // dropped public re-export fails without tying the test to every upstream
  // symbol.
  expect(solidGlass.SG_VERSION).toBe("2.14.1");
  expect(solidGlass.SG_RELEASE).toBe(`sg-v${solidGlass.SG_VERSION}`);
  expect(typeof solidGlass.SG_RELEASES_URL).toBe("string");
  expect(typeof solidGlass.Bubble).toBe("function");
  expect(typeof solidGlass.Aurora).toBe("function");
  // Batch 1 families the S3 batches will consume (sg-v1.8.0, pinned here as
  // sg-v2.11.0): keep one representative per family so a dropped re-export
  // fails without freezing every symbol.
  expect(typeof solidGlass.Toolbar).toBe("function");
  expect(typeof solidGlass.DataTable).toBe("function");
  expect(typeof solidGlass.Drawer).toBe("function");
  expect(typeof solidGlass.Scrollbar).toBe("function");
  expect(typeof solidGlass.Calendar).toBe("function");
  // Batch 2 families (sg-v1.10.0, included in sg-v2.11.0): editors,
  // layout/navigation wrappers,
  // Accordion parts and Menu.
  expect(typeof solidGlass.Editor).toBe("function");
  expect(typeof solidGlass.RichEditor).toBe("function");
  expect(typeof solidGlass.TextView).toBe("function");
  expect(typeof solidGlass.SplitView).toBe("function");
  expect(typeof solidGlass.DockArea).toBe("function");
  expect(typeof solidGlass.NavStack).toBe("function");
  expect(typeof solidGlass.NavPage).toBe("function");
  expect(typeof solidGlass.TitleBar).toBe("function");
  expect(typeof solidGlass.createNavStack).toBe("function");
  expect(typeof solidGlass.Menu).toBe("function");
  expect(typeof solidGlass.AccordionHeader).toBe("function");
  expect(typeof solidGlass.AccordionItem).toBe("function");
  expect(typeof solidGlass.AccordionTrigger).toBe("function");
  expect(typeof solidGlass.AccordionPanel).toBe("function");
  // sg-v1.11.0 additive exports from page-transition (barrel), kept in sg-v2.11.0: the outgoing
  // clone scroll anchor helper and the reduced-motion settle rule. Absent on
  // sg-v1.10.1, so these fail on the previous pin.
  expect(typeof solidGlass.cloneTop).toBe("function");
  expect(typeof solidGlass.settleSelection).toBe("function");
  expect(solidGlass.cloneTop(320)).toBe(-320);
  expect(solidGlass.cloneTop(-40)).toBe(0);
  expect(solidGlass.settleSelection("b", "a", "up")).toEqual({ last: "b", direction: "down", changed: true });
  expect(solidGlass.settleSelection("a", "a", "up")).toEqual({ last: "a", direction: "up", changed: false });
  // sg-v2.1.0 additive exports: HUD primitives (issues #104–#108, #123),
  // HUD material/window helpers and the Windows frameless caption helpers
  // (PR #126). Absent on sg-v1.11.1, so these fail on the previous pin.
  expect(typeof solidGlass.Waveform).toBe("function");
  expect(typeof solidGlass.AudioLevel).toBe("object");
  expect(typeof solidGlass.LiveTranscript).toBe("function");
  expect(typeof solidGlass.InlineConfirm).toBe("function");
  expect(typeof solidGlass.isForbiddenConfirmKey).toBe("function");
  expect(typeof solidGlass.WAVEFORM_BAR_ALPHA).toBe("number");
  expect(typeof solidGlass.hudSurface).toBe("function");
  expect(typeof solidGlass.hudBackdrop).toBe("function");
  expect(typeof solidGlass.hudWindow).toBe("function");
  expect(solidGlass.HUD_BLUR).toBe("blur(30px) saturate(168%)");
  expect(typeof solidGlass.appWindowControls).toBe("function");
  expect(solidGlass.WINDOW_CAPTION_BUTTON).toBe(46);
  expect(solidGlass.WINDOW_CAPTION_WIDTH).toBe(138);
  expect(solidGlass.appWindowControls({ os: "windows", desktop: true, idiom: "app", nativeRight: 0 }).shown).toBe(true);
  expect(solidGlass.appWindowControls({ os: "macos", desktop: true, idiom: "app", nativeRight: 0 }).shown).toBe(false);
  // sg-v2.1.0 ShellLabels gained the frameless Windows caption keys.
  expect(solidGlass.DEFAULT_SHELL_LABELS.minimizeWindow).toBe("Minimize window");
  expect(solidGlass.DEFAULT_SHELL_LABELS.maximizeWindow).toBe("Maximize window");
  expect(solidGlass.DEFAULT_SHELL_LABELS.restoreWindow).toBe("Restore window");
  expect(solidGlass.DEFAULT_SHELL_LABELS.closeWindow).toBe("Close window");
  // sg-v2.1.1 additive exports: the RingMeter HUD instrument (issue #109,
  // PR #128) and its one-source tick helper. Absent on sg-v2.1.0, so these
  // fail on the previous pin.
  expect(typeof solidGlass.RingMeter).toBe("function");
  expect(typeof solidGlass.ringMeterTicks).toBe("function");
  expect(solidGlass.RING_METER_TICKS).toBe(60);
  expect(solidGlass.RING_METER_SIZES).toEqual([96, 196]);
  expect(solidGlass.RING_METER_MARK_ALPHA).toBe(1);
  const ringTicks = solidGlass.ringMeterTicks({ count: 4, progress: 0.4, still: true });
  expect(ringTicks.length).toBe(4);
  expect(ringTicks.map((tick) => tick.status)).toEqual(["done", "current", "pending", "pending"]);
  expect(ringTicks[0].fill).toBe(1);
  expect(ringTicks[1].fill > 0.59 && ringTicks[1].fill < 0.61).toBe(true);
  expect(ringTicks[2].fill).toBe(0);
  expect(ringTicks[3].fill).toBe(0);
  // sg-v2.2.0 additive exports: SmallWindow layout + pure helpers (PR #133,
  // feat-sg-small-window) and the consumer components (issue #135, PR #136:
  // Item family, Listbox, Status, PasswordInput, PageHeader) plus
  // MenuSectionHeading. Also added: InputGroup's `orientation: "inline"`
  // form mode — the InputGroup symbol itself existed on sg-v2.1.1 via
  // kit/ai, so this assertion is a presence check, not a v2.2.0-only check.
  // The other symbols are absent on sg-v2.1.1, so those fail on the previous
  // pin.
  expect(typeof solidGlass.SmallWindow).toBe("function");
  expect(typeof solidGlass.ItemGroup).toBe("function");
  expect(typeof solidGlass.Listbox).toBe("function");
  expect(typeof solidGlass.Status).toBe("function");
  expect(typeof solidGlass.PasswordInput).toBe("function");
  expect(typeof solidGlass.PageHeader).toBe("function");
  expect(typeof solidGlass.MenuSectionHeading).toBe("function");
  expect(typeof solidGlass.InputGroup).toBe("function");
  expect(typeof solidGlass.smallWindowTier).toBe("function");
  expect(typeof solidGlass.smallWindowWindow).toBe("function");
  expect(typeof solidGlass.smallWindowLabel).toBe("function");
  expect(solidGlass.SMALL_WINDOW_TOP_BAND).toBe(44);
  expect(solidGlass.SMALL_WINDOW_BOTTOM_BAND).toBe(64);
  expect(solidGlass.SMALL_WINDOW_FACE_INSET).toBe(4);
  expect(solidGlass.smallWindowTier({ os: "macos", version: "26.0", nativeGlass: true })).toBe("mac26");
  expect(solidGlass.smallWindowTier({ os: "macos", version: "15.0", nativeGlass: true })).toBe("macpre");
  expect(solidGlass.smallWindowTier({ os: "windows", windowBackdrop: "window", nativeGlass: true })).toBe("windows-mica");
  expect(solidGlass.smallWindowTier({ os: "windows", nativeGlass: true })).toBe("windows-acrylic");
  expect(solidGlass.smallWindowTier({ os: "web" })).toBe("web");
  expect(solidGlass.smallWindowTier({ os: "linux" })).toBe("fallback");
  // sg-v2.10.0 public type change (PR #179): `SmallWindowTier` narrows and
  // drops `"android"`; Android is blur-less at every API level in nsh 0.11.1
  // (longbridge/nsh#8715), so `smallWindowTier()` returns `"fallback"`.
  expect(solidGlass.smallWindowTier({ os: "android" })).toBe("fallback");
  expect(solidGlass.smallWindowTier({ os: "android", version: "35" })).toBe("fallback");
  expect(solidGlass.smallWindowLabel(undefined, "closeWindow")).toBe("Close window");
  // sg-v2.3.0 additive exports: GradientText + gradientTextStyle (theme-token
  // gradient clipped to the glyphs, `backgroundClip: "text"`, transparent
  // ink). Absent on sg-v2.2.0, so these fail on the previous pin. The
  // shimmer tone matches upstream's `.status-shimmer` 35/50/65% stops.
  expect(typeof solidGlass.GradientText).toBe("function");
  expect(typeof solidGlass.gradientTextStyle).toBe("function");
  const brand = solidGlass.gradientTextStyle({ tone: "brand" });
  expect(brand.backgroundClip).toBe("text");
  expect(brand.color).toBe("transparent");
  expect(String(brand.backgroundImage)).toContain("linear-gradient(90deg,");
  expect(solidGlass.gradientTextStyle({ tone: "signal" }).backgroundImage).not.toBe(brand.backgroundImage);
  const shimmer = solidGlass.gradientTextStyle({ tone: "shimmer" });
  expect(shimmer.backgroundClip).toBe("text");
  expect(String(shimmer.backgroundImage)).toContain("linear-gradient(100deg,");
  expect(String(shimmer.backgroundImage)).toContain(" 35%,");
  expect(String(shimmer.backgroundImage)).toContain(" 50%,");
  expect(String(shimmer.backgroundImage)).toContain(" 65%)");
  expect(String(shimmer.backgroundImage).includes("token(")).toBe(false);
  // sg-v2.4.0 additive exports: the AI Chat View public module
  // (`src/sg/views/ai-chat/`, barrel-exported): AIChatView, AIChatProvider,
  // useAIChat, createAIChat, DEFAULT_AI_CHAT_LABELS, resolveAIChatLabels.
  // Absent on sg-v2.3.2, so these fail on the previous pin.
  expect(typeof solidGlass.AIChatView).toBe("function");
  expect(typeof solidGlass.AIChatProvider).toBe("function");
  expect(typeof solidGlass.useAIChat).toBe("function");
  expect(typeof solidGlass.createAIChat).toBe("function");
  expect(typeof solidGlass.DEFAULT_AI_CHAT_LABELS).toBe("object");
  expect(typeof solidGlass.resolveAIChatLabels).toBe("function");
  expect(solidGlass.DEFAULT_AI_CHAT_LABELS.statusIdle).toBe("Ready");
  expect(solidGlass.resolveAIChatLabels({ statusIdle: "Idle" }).statusIdle).toBe("Idle");
  expect(solidGlass.DEFAULT_AI_CHAT_LABELS.messageCount(1)).toBe("1 message");
  expect(solidGlass.DEFAULT_AI_CHAT_LABELS.messageCount(3)).toBe("3 messages");
  // sg-v2.9.1 7-tag additive surface (from sg-v2.4.2): DecisionCard (new 37th
  // public module), AIChatCommandView + aiChatCommandSlice, GlassShortcutInput
  // (with its ShortcutInput alias) and MessageScroller's virtualized List body
  // (props on the existing component; ModelSelector slots likewise). Absent on
  // sg-v2.4.2, so these fail on the previous pin.
  expect(typeof solidGlass.DecisionCard).toBe("function");
  expect(typeof solidGlass.AIChatCommandView).toBe("function");
  expect(typeof solidGlass.aiChatCommandSlice).toBe("function");
  expect(typeof solidGlass.GlassShortcutInput).toBe("function");
  expect(typeof solidGlass.ShortcutInput).toBe("function");
  // sg-v2.9.2 (field/OTP contrast gate script/docs) and sg-v2.9.3 (Submenu
  // keyboard verification test/docs-only) add NO new barrel export. sg-v2.9.4
  // changes only Segmented's runtime semantics (radio group/radio roles,
  // checked state; same look/API, no new export) and sg-v2.9.5 adds the
  // derived `-light` testID on SpotlightCard's inner light layer (test/docs +
  // that testID; no new export). sg-v2.9.6 is lint/docs-only: `scripts/
  // lint-solid-glass.mjs` consumer lint hardening (type-only imports and
  // re-exports skipped; namespace imports/uses flagged; named/aliased/
  // multiline and wildcard re-exports flagged; ignore comment still opts out
  // the file; self-tests 7 -> 28) plus docs; no new barrel export and no
  // `src/sg` source change beyond `src/sg/version.ts` (`SG_VERSION`
  // "2.9.5" -> "2.9.6"). sg-v2.9.7 is an additive minor: the new 38th public
  // module `src/sg/preview/` exports `PreviewPanel` plus the host-owned
  // catalog types and pure helpers (15 new value exports, 11 new type
  // exports; upstream counts 669 tests / 72 files · 138 Preview entries / 278
  // components / 38 modules · contract gate 533 self-checks); no breaking
  // change, theme/lint/nsh unchanged. sg-v2.9.8 is an additive minor: NO new
  // barrel export (`src/sg/index.ts` diff empty; `SG_VERSION` is the only
  // runtime-visible export change, "2.9.7" -> "2.9.8"). Additive public props
  // (optional, look/behaviour unchanged when omitted; not runtime-inspectable
  // on the component functions, so noted rather than asserted here):
  // `onItemIntent?: (id: string) => void` on `AppShell`/`NativeShell`/
  // `UnifiedShell`, `onEntryIntent?: (entryId: string) => void` on
  // `PreviewPanel`, `onMouseEnter`/`onFocusIn`/`testID` on `Btn`; upstream
  // demo/preview lazy page/specimen loading + web bundle split (demo-only,
  // Keel consumes `src/sg/**` via the barrel), Solid Glass web boot spinner;
  // upstream counts 685 tests / 75 files · 138 Preview entries / 278
  // components / 38 modules · contract gate 539 self-checks. sg-v2.9.9 is a
  // test/docs-only patch: NO production code, NO public API, NO new barrel
  // export (`src/sg/index.ts` diff empty), NO theme/motion/runtime change;
  // `SG_VERSION` is the only runtime-visible export change, "2.9.8" ->
  // "2.9.9". Upstream adds 3 live headless `onItemIntent` intent tests in
  // `src/sg/intent.test.tsx` (+109/−4; fixture +15/−2 with an
  // `NSH_SG_INTENT_MOBILE=1` `forceMobile` switch): NativeShell Windows nav
  // strip hover + Tab focus + press (first Tab stop is the appearance
  // toggle), phone bottom bar hover + Tab focus + press with the phone layout
  // forced via `forceMobile` on a desktop engine, and phone-idiom press-only
  // navigation; mutation-checked; plus docs/README and the archived OpenSpec
  // change `2026-12-26-test-sg-intent-paths`; upstream counts 688 tests / 75
  // files · contract gate 539 self-checks unchanged · contrast gate 85
  // unchanged. This release does NOT contain the #167 Sheet/drawer fix (a
  // later upstream fix release will follow). sg-v2.9.10 is the fix patch that
  // lands the two Owner-reported fixes: Sheet now renders on the `nsh/base`
  // Dialog layer (the native modal layer) instead of an in-tree popup Sheet,
  // clearing the desktop title-bar band on every top-edge panel (fullscreen,
  // top, left, right) via the new `sheetWindowInset` export — `SheetProps` is
  // unchanged (Drawer inherits); BubbleReactions becomes an in-flow flat glass
  // pill row (no absolute overlay; BubbleContent alignment defaults from
  // Bubble via BubbleAlignContext). Public surface: `src/sg/window.ts` +29
  // adds the new named export `sheetWindowInset`, re-exported through the
  // existing `export * from "./window"` in `src/sg/index.ts` (`index.ts` diff
  // empty; barrel module already exported; one new named export); `SG_VERSION`
  // "2.9.9" -> "2.9.10". Upstream delta 8 commits / 39 files +1519/−181;
  // new tests `src/sg/kit/sheet-native.test.tsx` (11) + `sheet-native.fixture.tsx`,
  // `window.test.ts` +1; contract gate 586 self-checks (rule (t) Sheet 42
  // probes + 28 self-test negatives → 567; rule (u) BubbleReactions → 586),
  // ai-parity 114; counts 701 tests / 76 files · 138 Preview entries / 278
  // components / 38 modules · nsh runtime 0.11.0 unchanged; theme/ and
  // `scripts/lint-solid-glass.mjs` diffs empty. Keel has no call-site change
  // (`<Sheet>` API unchanged; no `sheetWindowInset` call site in web/src;
  // `BubbleReactions` not used by Keel; `BubbleContent` call site in
  // `screens/messages.tsx` passes explicit `align="end"` so unchanged).
  // sg-v2.9.11 is a docs/CI/chips-only patch on top of sg-v2.9.10: the sg
  // tree's runtime pin moves to nsh 0.11.1 (9b9260c) — CI, README x12, AGENTS,
  // INTEGRATION, runtime chips, locales, research notes and `src/sg/**`
  // comments only. No production code, no public API (no new export, no prop
  // change; `sheetWindowInset` still exported), no theme/motion change, no
  // test-count change; `SG_VERSION` "2.9.10" -> "2.9.11" is the only
  // runtime-visible export change. Upstream delta 5 commits / 51 files
  // +295/−133; counts 701 tests / 76 files unchanged · contract gate 586
  // unchanged · ai-parity 114 unchanged · contrast gate 85 unchanged. Keel's
  // own nsh pin is untouched (web/nsh.json + web/kit/nsh.json require
  // nsh-extra ^0.11.0; both nsh.lock files resolve 0.11.0; CI/release
  // setup-nsh v0.11.0; local nsh 0.11.0 (02c8f4f) — the requirement is on
  // sg's own dev tree). sg-v2.9.12 is a patch on top of sg-v2.9.11 with two
  // additive/fix changes: (a) `SearchField` — a glass search field on the kit
  // `Input` with a leading search mark, `role="search"` (opt-out `textbox`),
  // conditional clear `IconButton` (Escape clears a focused non-empty query
  // and restores focus), `Spinner` + `accessibilityState.busy` while
  // `loading`, `onSubmit`, controlled/uncontrolled, sm/md — exported from
  // `src/sg/kit/consumer.tsx` as `SearchField` plus the `SearchFieldProps` /
  // `SearchFieldLabels` types through the barrel; (b) the progressive-blur
  // ramp rework — MagicUI four-stop band masks (`buildRows`, last layer
  // `transparent (N-1)/N%, black 100%`), scroll-driven translate reveal on
  // `ProgressiveBlur` via new optional `reveal?: () => number` / `dir?`
  // (root opacity stays 1 so nested masked backdrops keep sampling), new pure
  // exports `rampMounted` / `rampProgress` / `rampBaseStyle` (opaque band
  // underlay on token-fill + in-app blur hosts only; skipped on floating /
  // Mica / native material / blur-less fallback) and host adaptation in
  // `shell-core.tsx` (`SidebarBlurBase`), `layout.tsx`, `native-shell.tsx`,
  // `unified-shell.tsx`, `preview/panel.tsx` — fixes the Owner-reported
  // dark-mode ramp white haze. `SG_VERSION` "2.9.11" -> "2.9.12"; upstream
  // delta 11 commits / 68 files +2197/−284; counts 715 tests / 77 files ·
  // 139 Preview entries / 279 components / 38 modules · state matrix
  // 60/98/158 · contract gate 640 (rule (v) SearchField 598; rule (w) ramps
  // 640) · ai-parity 114 · theme/ and `scripts/lint-solid-glass.mjs` diffs
  // empty; sg's dev tree still requires nsh 0.11.1+ (Keel's own nsh pin
  // untouched). Keel has no product call-site change for the new exports
  // (`SearchField` unused in web/src; no direct `ramp*` call site) — the
  // existing `NativeShell`/`AppShell`/`UnifiedShell`/`ProgressiveBlur`
  // consumers receive the reworked ramp masks/reveal/underlay from the
  // pinned shell source itself. The additive surface above is unchanged at
  // the current pin except the new `SearchField` and ramp helpers asserted
  // below. sg-v2.9.13 is a patch on top of sg-v2.9.12 with one production
  // change: `SearchField` now computes its accessible name with the new
  // `fieldLabel()` helper (`props.accessibilityLabel?.trim() ||
  // props.placeholder?.trim() || "Search"`), so an empty-string or
  // whitespace-only label/placeholder falls through to "Search" instead of an
  // empty accessible name (rule (v) contract probe/self-test stays 12 + 12 →
  // 640 self-checks, tightened to require `fieldLabel()` and the trim chain
  // plus a new negative for an `??` chain; new SearchField fixture cases
  // `search-empty-placeholder` / `search-blank-placeholder` and tests +5/0).
  // `SG_VERSION` "2.9.12" -> "2.9.13"; `src/sg/index.ts` diff empty (no new
  // export); upstream delta 5 commits / 23 files +138/−56; counts 715 tests /
  // 77 files · 139 Preview entries / 279 components / 38 modules · state
  // matrix 60/98/158 · contract gate 640 · ai-parity 114 · theme/ and
  // `scripts/lint-solid-glass.mjs` diffs empty. Keel has no `SearchField`
  // product call site (`web/src` product hits 0), so the accessible-name
  // fallback changes nothing in Keel's product code or tests; the fallback is
  // documented here (component function not rendered in this smoke test).
  // sg-v2.12.0 is an additive minor on top of sg-v2.11.0 (PR #193 release;
  // delta 9 commits / 47 files +3166/−214; no breaking change, no
  // theme/motion/runtime change; theme/ and scripts/lint-solid-glass.mjs
  // diffs empty). Two upstream changes: (a) PR #191 (#189)
  // `fix-sg-preview-bay-scroll-and-scoped-dialog`: PreviewPanel's specimen bay
  // is a bounded scroll (`BAY_MIN_HEIGHT` 170 / `BAY_MAX_HEIGHT` 420, inner
  // `Scroll` `${prefix}-bay-scroll`, bounded root/mid-row/right-column flex
  // chain, wide rail natural height up to 540) and Dialog/ConfirmDialog/
  // AlertDialog/Sheet gain the additive `layer?: DialogLayer` (`"window" |
  // "container"`, default `"window"` unchanged; `"container"` renders
  // `ScopedDialog`/`ScopedSheet` in-tree over the nearest positioned ancestor,
  // focus Close/Cancel, Escape keymap, backdrop press, no desktop title-bar
  // band; container layer ignores `animation`; nsh 0.11.1 has no scoped modal
  // host — Tab trap/focus restore/aria-modal inerting stay upstream, tracked
  // on nsh-solid-glass#189); (b) PR #192 (#190) `feat-sg-chart-stat-card`: the
  // 39th public module `src/sg/kit/stats.tsx` `ChartStatCard` (whole-card
  // button, 40 pt Canvas mini bars, read-only detail Dialog, no-series renders
  // nothing, empty window hint), with `utcDayStartMs`/`utcDayKey`/
  // `usagePointsFromSeries`/`buildUsageSeriesWindow` and types
  // `ChartStatCardProps`/`ChartStatCardLabels`/`UsageSeriesBucket`/
  // `UsageSeriesPoint` exported from the barrel. Upstream counts: 731 tests /
  // 78 files, contract gate 782 self-checks (rule (z) 32 probes + 25 self-test
  // cases → 749 at the PR; rule (aa) 46 probes + 33 self-test cases → 782),
  // 140 Preview entries / 280 components / 39 modules, state matrix 61/99/160.
  // Keel call sites: PreviewPanel bay scroll requires no change; Keel adapters
  // Dialog/AlertDialog/Sheet forward `layer`; ComponentsPreview canvas cards
  // pass `layer="container"` inside a positioned stage (see the canvas tests).
  // `ChartStatCard` has no Keel product call site yet (the pure helpers are
  // asserted below).
  // sg-v2.11.0 is an additive minor on top of sg-v2.10.0: `Collapsible` (PR
  // #186, `fix-sg-collapsible-bare`) gains optional `variant?: "framed" |
  // "bare"` (type `CollapsibleVariant`, re-exported through the existing
  // `export * from "./kit/navigation"` in `src/sg/index.ts`; the barrel diff
  // is empty because the module was already exported):
  // `"framed"` (default) draws one `panel()` face with the trigger row inset
  // 6 pt (`COLLAPSIBLE_FRAME_INSET`) and concentric at `concentric(R.card, 6)`
  // = 8, icon tile 7; `"bare"` draws no root panel/padding/ring, the row takes
  // `R.control` = 11 — for embedding in a caller `Card`/dialog that already
  // provides the outer face (#713 Q7 nested frames). Props/a11y/content
  // mount/motion unchanged; no theme/motion/runtime change; preview variants
  // `framed`/`bare`; rule (y) 11 probes + 11 self-test cases → 724
  // self-checks; 717 tests / 77 files. Keel call-site migration (this bump):
  // settings.tsx 4 Card-hosted disclosures (`settings-advanced`,
  // `settings-models-diagnostics`, `settings-plugin-diagnostics`,
  // `settings-update-advanced`) pass `variant="bare"`; `ModelMetadataDialog`
  // (`model-advanced`, in a FieldGroup, no outer Card) keeps the default
  // `framed`. The two rendered smoke disclosures below assert the face
  // difference (non-vacuous: a framed-only Collapsible fails the bare
  // assertions, and a bare-default fails the framed assertions).
  // sg-v2.10.0 is an additive minor on top of sg-v2.9.13 with one explicit
  // breaking removal (PR #181 `fix-sg-progressive-blur-regression`, PR #180
  // `fix-sg-small-window-material`, PR #179 `fix-shell-android-back-fallback`,
  // PR #178 `feat-sg-github-link`, PR #177 `research-macos-blur-sampling`):
  // (a) **breaking removal of public `rampBaseStyle`** (public in
  // sg-v2.9.12–v2.9.13) and `SidebarBlurBase`, together with all injected
  // band-base overlay Views; host surfaces ground themselves internally
  // through `src/sg/ground.tsx` (`groundedFill`/`groundedSurface`,
  // `PageGroundProvider`/`pageGround()`, `PageStack.ground`), per-shell
  // `railBlurBase`/`sidebarBlurBase` helpers gone; Keel has no
  // `rampBaseStyle`/`SidebarBlurBase`/`railBlurBase`/`sidebarBlurBase` product
  // call site (`web/src` product grep = 0; only this smoke test asserted the
  // removed export, and the removed assertions are replaced by the removal
  // note here); `rampMounted`/`rampProgress` remain exported. (b) SmallWindow
  // floating-canvas material + whole-surface `windowDrag` (additive
  // `windowDrag?: boolean`, default true). (c) Android always blur-less in
  // nsh 0.11.1 (longbridge/nsh#8715) + opaque non-native drawer/overlay
  // fallback (web included) + **public type change: `SmallWindowTier` narrows
  // and drops `"android"`** (`smallWindowTier()` returns `"fallback"` for
  // Android) + additive shell `onBack?: () => boolean` on AppShell/NativeShell/
  // UnifiedShell (Keel passes no `onBack`; no Keel call-site change required).
  // (d) demo GitHub link + additive `IconName` `github` (Keel's exhaustive
  // `glassIconName` map covers its own 56-icon union; no new Keel icon).
  // `SG_VERSION` "2.9.13" -> "2.10.0"; `src/sg/index.ts` diff empty (no new
  // export); upstream delta 22 commits / 113 files +3563/−993; counts 715
  // tests / 77 files · 139 Preview entries / 279 components / 38 modules ·
  // contract gate 705 self-checks · nsh 0.11.1 (9b9260c) in sg tree, Keel's
  // own nsh pin untouched; theme/ and `scripts/lint-solid-glass.mjs` diffs
  // empty. Prior sg-v2.9.13 is a patch on top of sg-v2.9.12 with one
  // production change (`SearchField` accessible-name fallback); sg-v2.9.12
  // additive exports on the barrel: `SearchField` (consumer.tsx) and the
  // progressive-blur reveal helpers (progressive-blur.tsx, re-exported by
  // `export * from "./progressive-blur"` in index.ts). Absent on sg-v2.9.11,
  // so these fail on the previous pin. sg-v2.10.0 removes `rampBaseStyle`;
  // `rampMounted`/`rampProgress` remain.
  expect(typeof solidGlass.SearchField).toBe("function");
  expect(typeof solidGlass.rampMounted).toBe("function");
  expect(typeof solidGlass.rampProgress).toBe("function");
  // Breaking removal on sg-v2.10.0: public `rampBaseStyle` is gone (PR #181).
  // No Keel product call site existed; the former barrel/`rampBaseStyle`
  // assertions are deliberately dropped (it is no longer exported).
  // Non-vacuous pure checks: the reveal predicate and progress.
  expect(solidGlass.rampMounted({ mode: "auto", offsetY: 0, contentHeight: 1000, viewportHeight: 500 })).toBe(true);
  expect(solidGlass.rampMounted({ mode: "auto", offsetY: 0, contentHeight: 500, viewportHeight: 500 })).toBe(false);
  expect(solidGlass.rampProgress({ mode: "auto", offsetY: 0, contentHeight: 1000, viewportHeight: 500, height: 18, dir: "top" })).toBe(0);
  expect(solidGlass.rampProgress({ mode: "auto", offsetY: 9, contentHeight: 1000, viewportHeight: 500, height: 18, dir: "top" })).toBe(0.5);
  expect(solidGlass.rampProgress({ mode: "auto", offsetY: 0, contentHeight: 1000, viewportHeight: 500, height: 18, dir: "bottom" })).toBe(1);
  const bandRows = solidGlass.buildRows({ count: 3, maxBlur: 18, dir: "bottom", mode: "blur" });
  expect(bandRows.length).toBe(3);
  expect((bandRows[2].style as { maskImage?: string }).maskImage).toBe("linear-gradient(to bottom, transparent 66.67%, black 100%)");
  // New named export on the barrel: `sheetWindowInset` (window.ts, re-exported
  // by `export * from "./window"` in index.ts). Absent on sg-v2.9.9, so this
  // fails on the previous pin. Behaviour: 0 for non-top-edge (bottom) panels,
  // the desktop band (windowBarHeight(true, titleBarHeight, 0), min 44) + safe
  // top for top-edge panels on desktops, 0 band + safe top off the desktops.
  expect(typeof solidGlass.sheetWindowInset).toBe("function");
  expect(solidGlass.sheetWindowInset({ desktop: true, titleBarHeight: 44, safeTop: 0, topEdge: true })).toEqual({ top: 44 });
  expect(solidGlass.sheetWindowInset({ desktop: true, titleBarHeight: 52, safeTop: 0, topEdge: true })).toEqual({ top: 52 });
  expect(solidGlass.sheetWindowInset({ desktop: true, titleBarHeight: 0, safeTop: 0, topEdge: true })).toEqual({ top: 44 });
  expect(solidGlass.sheetWindowInset({ desktop: true, titleBarHeight: 44, safeTop: 0, topEdge: false })).toEqual({ top: 0 });
  expect(solidGlass.sheetWindowInset({ desktop: false, titleBarHeight: 0, safeTop: 47, topEdge: true })).toEqual({ top: 47 });
  expect(solidGlass.sheetWindowInset({ desktop: false, titleBarHeight: 0, safeTop: 0, topEdge: true })).toEqual({ top: 0 });
  expect(typeof solidGlass.PreviewPanel).toBe("function");
  expect(typeof solidGlass.DEFAULT_PREVIEW_PANEL_LABELS).toBe("object");
  expect(Array.isArray(solidGlass.PREVIEW_STATES)).toBe(true);
  expect(solidGlass.PREVIEW_STATES).toEqual(["default", "hover", "focus", "disabled", "loading", "empty", "error"]);
  expect(typeof solidGlass.resolvePreviewPanelLabels).toBe("function");
  expect(typeof solidGlass.previewGroupEntries).toBe("function");
  // sg-v2.11.0 additive optional `Collapsible` `variant` (PR #186): the
  // component is still a function and the variant is a prop only (no new
  // runtime export — `CollapsibleVariant` is a type, not runtime-inspectable).
  // The rendered behaviour is asserted in the first test above.
  expect(typeof solidGlass.Collapsible).toBe("function");
  // sg-v2.12.0 additive surface (PR #192 `ChartStatCard` + its pure series
  // helpers): absent on sg-v2.11.0, so these fail on the previous pin. The
  // helpers are non-vacuously exercised here; the card itself has no Keel
  // harness (no product call site yet), so it is asserted by export identity
  // only.
  expect(typeof solidGlass.ChartStatCard).toBe("function");
  expect(typeof solidGlass.utcDayStartMs).toBe("function");
  expect(typeof solidGlass.utcDayKey).toBe("function");
  expect(typeof solidGlass.usagePointsFromSeries).toBe("function");
  expect(typeof solidGlass.buildUsageSeriesWindow).toBe("function");
  expect(solidGlass.buildUsageSeriesWindow(undefined, 7, new Date("2026-12-30T12:00:00Z"))).toBe(undefined);
  const seriesWindow = solidGlass.buildUsageSeriesWindow([{ day: "2026-12-29", total: 3, delivered: 2, failed: 1, deliveryFailed: 1, segments: 4 }], 2, new Date("2026-12-30T12:00:00Z"));
  expect(seriesWindow?.map((point) => point.day).join(",")).toBe("2026-12-29,2026-12-30");
  expect(seriesWindow?.[0]?.failed).toBe(2);
  expect(seriesWindow?.[1]?.total).toBe(0);
  const points = solidGlass.usagePointsFromSeries([{ day: "2026-12-29", total: -1, delivered: 2, failed: 0, deliveryFailed: 1, segments: 4 }]);
  expect(points[0].total).toBe(0);
  expect(points[0].failed).toBe(1);
  expect(solidGlass.utcDayKey(new Date("2026-12-30T23:59:59Z"))).toBe("2026-12-30");
  expect(solidGlass.utcDayStartMs(new Date("2026-12-30T23:59:59Z"))).toBe(Date.UTC(2026, 11, 30));
  // sg-v2.14.1 is a patch on sg-v2.14.0 (12 commits / 54 files +1859/−419; no
  // breaking public API change; no theme/motion/runtime change; theme/ and
  // scripts/lint-solid-glass.mjs diffs empty; nsh.json 2.14.1). It lands two
  // merged PRs plus docs:
  // (a) PR #217 `feat(sg): NativeShell top-bar brand, Windows adaptive sidebar
  // band, capsule ...` (issue #214; Owner 2027-01-01): NativeShell renders the
  // brand block (`native-toolbar-brand`) in the MAIN toolbar row on every mode
  // — expanded `full` included, collapsed, drawer and phone; the sidebar
  // `TitleBar` pane keeps only the collapse toggle and the optional
  // `sidebarHeader` slot (`native-sidebar-brand` / `sidebarBrandMode`
  // removed), `nativeToolbarBrandShown` keeps its signature and now returns
  // `true` for every mode, `brandMode` (`none`/`logo`/`full`) and the narrow
  // shrink still drive the toolbar brand, `shellSidebarBrandForm` stays
  // exported for UnifiedShell. Narrow-width safety: the toolbar brand wrapper
  // carries `minWidth: 24` and the title region a 72 pt floor. The Windows
  // sidebar top band reserves no macOS traffic-lights room —
  // `native-sidebar-header` uses `paddingLeft: nativePanelPadding(true)` (8
  // pt), NativeShell no longer reads `titleBar().left` into its layout (the
  // runtime `TitleBar` owns `title_bar_insets`). New internal
  // `src/sg/capsule.tsx` (`CapsuleGroupProvider` / `inCapsule()` /
  // `capsuleSelectedRadius()` = `concentric(R.pill, 3)` = 996) makes every
  // `Btn`/`Button`/`IconButton` inside the `toolbarActions`/`toolbarLeading`
  // capsule pill-radius (selected and unselected/hover share the capsule
  // outline; outside a capsule the default `R.control` 11 is unchanged); no
  // public export change. Contract gate rule (ad) 70 self-test cases, new rule
  // (ag) 16 probes + 19 self-test cases → 985 self-checks; `shell-brand.test.tsx`
  // 57 live tests; suite 1098 tests / 82 files.
  // (b) PR #216 `fix(sg): PreviewPanel syncStateToVariant — variant picker
  // syncs the State tab to the variant's mapped state` (issue #215): new pure
  // `previewVariantState(variant)` in `src/sg/preview/catalog.ts` (exported
  // from the barrel): returns `variant.props.previewState` only when it is a
  // string in `PREVIEW_STATES`, else `undefined`; additive
  // `syncStateToVariant?: boolean` (default `false`) on `PreviewPanelProps`
  // sets `variantId` and `stateId` in one batch when true and the mapped state
  // is declared by the entry (`entry.states.includes`); unmapped variant or an
  // undeclared mapped state leaves the State tab unchanged; picker-only scope.
  // Keel call sites: no product code consumes `brandMode` except the
  // deliberate `brandMode="logo"` on the product NativeShell (Owner
  // 2027-01-01: brand in the top bar as the logo only); nowhere calls
  // `liquidTint`/`liquid*` controls, `edgeFade` stays the default false; no
  // Keel source renders `native-sidebar-brand` / `native-toolbar-brand`
  // selectors — only tests do: `header-layout` asserts the toolbar brand
  // (full mode included, never the sidebar pane/body) at 1280/768 and the
  // toolbar brand mark-only at 390; `windows-nav` asserts the toolbar brand in
  // full mode, the collapse handoff, the 700 drawer and the 390 phone toolbar
  // brand, plus the Windows sidebar band toggle x = bar.x + 8; `ComponentsPreview`
  // passes `syncStateToVariant` to the public PreviewPanel so a Weight Variant
  // pick syncs the State tab (#215); `weight-catalog` keeps its pair-diff
  // fallback for unmapped variants/pins without the sync.
  expect(typeof solidGlass.nativeToolbarBrandShown).toBe("function");
  expect(solidGlass.nativeToolbarBrandShown("full", false, false)).toBe(true);
  expect(solidGlass.nativeToolbarBrandShown("full", true, true)).toBe(true);
  expect(solidGlass.nativeToolbarBrandShown("mobile", false, false)).toBe(true);
  expect(solidGlass.nativeToolbarBrandShown("drawer", false, false)).toBe(true);
  expect(solidGlass.nativeToolbarBrandShown("drawer", false, true)).toBe(true);
  expect(solidGlass.nativeToolbarBrandShown("drawer", true, false)).toBe(true);
  expect(solidGlass.nativeToolbarBrandShown("collapsed", false, false)).toBe(true);
  expect(solidGlass.nativeToolbarBrandShown("collapsed", true, true)).toBe(true);
  // sg-v2.14.1 #215 pure helper: `previewVariantState` returns a valid
  // PreviewStateId from `variant.props.previewState` only; anything else maps
  // to undefined (the panel then leaves the State tab unchanged).
  expect(typeof solidGlass.previewVariantState).toBe("function");
  expect(solidGlass.previewVariantState({ id: "a", label: "a", props: { previewState: "loading" } })).toBe("loading");
  expect(solidGlass.previewVariantState({ id: "b", label: "b", props: { previewState: "nope" } })).toBeUndefined();
  expect(solidGlass.previewVariantState({ id: "c", label: "c", props: { previewState: 1 } })).toBeUndefined();
  expect(solidGlass.previewVariantState({ id: "d", label: "d" })).toBeUndefined();
  expect(solidGlass.previewVariantState(undefined)).toBeUndefined();
  // sg-v2.14.0 brandMode contract: the default is `full` and the resolver
  // passes explicit modes through.
  expect(solidGlass.DEFAULT_BRAND_MODE).toBe("full");
  expect(solidGlass.shellBrandMode(undefined)).toBe("full");
  expect(solidGlass.shellBrandMode("logo")).toBe("logo");
  expect(solidGlass.shellBrandMode("none")).toBe("none");
  expect(solidGlass.shellBrandMode("full")).toBe("full");
  // shellSidebarBrandForm (pure): since sg-v2.14.1 NativeShell no longer calls
  // it (its sidebar pane carries no brand; UnifiedShell's control row is the
  // caller). The helper's contract is unchanged: the 192 pt pane keeps the full
  // block only when the left inset is 0 and there is no slot; the macOS 77 pt
  // traffic-light inset or a sidebarHeader slot shrinks it to the mark; none
  // stays none, logo stays logo, narrow always shrinks to logo.
  const nativeBrandPane = { paneWidth: 192, toggleWidth: 31, pad: 16, slot: false };
  expect(solidGlass.shellSidebarBrandForm({ ...nativeBrandPane, mode: "full", narrow: false, leftInset: 0 })).toBe("full");
  expect(solidGlass.shellSidebarBrandForm({ ...nativeBrandPane, mode: "full", narrow: false, leftInset: 77 })).toBe("logo");
  expect(solidGlass.shellSidebarBrandForm({ ...nativeBrandPane, mode: "full", narrow: false, leftInset: 0, slot: true })).toBe("logo");
  expect(solidGlass.shellSidebarBrandForm({ ...nativeBrandPane, mode: "none", narrow: false, leftInset: 0 })).toBe("none");
  expect(solidGlass.shellSidebarBrandForm({ ...nativeBrandPane, mode: "logo", narrow: false, leftInset: 0 })).toBe("logo");
  expect(solidGlass.shellSidebarBrandForm({ ...nativeBrandPane, mode: "full", narrow: true, leftInset: 0 })).toBe("logo");
  // edgeFade helpers (pure): percentage-only mask, 0/0 undefined, overflow
  // scroll state semantics (bottom only at top, both mid-scroll, top only at
  // the end), fit/unmeasured none, and edgeFadeViewStyle adds maskImage only
  // when a mask exists.
  expect(typeof solidGlass.EdgeFade).toBe("function");
  expect(solidGlass.edgeFadeMask({ top: 0, bottom: 0 })).toBeUndefined();
  expect(solidGlass.edgeFadeMask({ top: 12, bottom: 18 })).toBe("linear-gradient(to bottom, transparent 0%, black 12%, black 82%, transparent 100%)");
  expect(solidGlass.edgeFadeMask({ top: 0, bottom: 18 })).toBe("linear-gradient(to bottom, black 0%, black 82%, transparent 100%)");
  expect(solidGlass.edgeFadeMaskFor({ offsetY: 0, contentHeight: 1000, viewportHeight: 500, height: 18 })).toBe("linear-gradient(to bottom, black 0%, black 96.4%, transparent 100%)");
  expect(solidGlass.edgeFadeMaskFor({ offsetY: 9, contentHeight: 1000, viewportHeight: 500, height: 18 })).toBe("linear-gradient(to bottom, transparent 0%, black 1.8%, black 96.4%, transparent 100%)");
  expect(solidGlass.edgeFadeMaskFor({ offsetY: 500, contentHeight: 1000, viewportHeight: 500, height: 18 })).toBe("linear-gradient(to bottom, transparent 0%, black 3.6%, black 100%)");
  expect(solidGlass.edgeFadeMaskFor({ offsetY: 0, contentHeight: 500, viewportHeight: 500, height: 18 })).toBeUndefined();
  const edgeMask = solidGlass.edgeFadeMask({ top: 0, bottom: 5.2 });
  expect(solidGlass.edgeFadeViewStyle(edgeMask, { flex: 1 })).toEqual({ flex: 1, maskImage: "linear-gradient(to bottom, black 0%, black 94.8%, transparent 100%)" });
  expect("maskImage" in solidGlass.edgeFadeViewStyle(undefined, { flex: 1 })).toBe(false);
  // Liquid Glass nsh#9376 tuning: the tint table and caps, the calibrated
  // native tints, the own-edge shadow and the button-control seam. `liquidTint`
  // is a semantic change (calibrated tint instead of token("glass-control")).
  expect(solidGlass.LIQUID_TINT_TABLE.menu).toEqual({ light: 0.34, dark: 0.42 });
  expect(solidGlass.LIQUID_TINT_TABLE.composerTyping).toEqual({ light: 0.5, dark: 0.64 });
  expect(solidGlass.LIQUID_TINT_TABLE.main).toEqual({ light: 0.88, dark: 0.88 });
  expect(solidGlass.LIQUID_GLASS_TINT_MAX).toBe(0.8);
  expect(solidGlass.LIQUID_GLASS_TINT_MAIN_MAX).toBe(0.9);
  expect(solidGlass.liquidTintFor("quiet", false)).toBe("rgba(255, 255, 255, 0.56)");
  expect(solidGlass.liquidTintFor("quiet", true)).toBe("rgba(255, 255, 255, 0.08)");
  expect(solidGlass.liquidTintFor("composer", false, true)).toBe("rgba(255, 255, 255, 0.5)");
  expect(solidGlass.liquidTintFor("main", false)).toBe("rgba(0, 0, 0, 0.88)");
  expect(solidGlass.liquidTintFor("main", true)).toBe("rgba(255, 255, 255, 0.88)");
  expect(String(solidGlass.liquidTintFor("tone", false))).toBe(`color-mix(in oklab, ${token("destructive")} 20%, transparent)`);
  expect(solidGlass.liquidTint("glass", undefined, false)).toBe("rgba(255, 255, 255, 0.56)");
  expect(solidGlass.liquidTint("glass", undefined, false)).not.toBe(token("glass-control"));
  expect(solidGlass.liquidTint("glass", "custom-tint")).toBe("custom-tint");
  expect(solidGlass.liquidEdgeShadow(false)).toBe("0 0 0 0.5px rgba(0,0,0,0.16), 0 6px 20px rgba(0,0,0,0.10)");
  expect(solidGlass.liquidEdgeShadow(true)).toContain("inset 0 0 0 0.5px rgba(255,255,255,0.14)");
  const liquidEnabled = solidGlass.liquidButtonControl({ tier: "interactive", dark: true });
  expect(liquidEnabled.glassEffect).toBe("regular interactive");
  expect(liquidEnabled.backgroundColor).toBe("transparent");
  expect(liquidEnabled.borderWidth).toBe(0);
  expect(liquidEnabled.glassTintColor).toBe("rgba(255, 255, 255, 0.08)");
  expect(solidGlass.liquidButtonControl({ tier: "interactive", disabled: true, dark: true }).glassEffect).toBe("regular");
  expect(solidGlass.liquidButtonControl({ tier: "fallback" }).backgroundColor).toBe(token("glass-control"));
});

test("TUI: sg-v2.13.1 NavPage back contract — default pop, guard, unguard", async () => {
  // PR #195 `refactor-navpage-back` (issue #194): the kit `NavPage` passes
  // `popOnBack` / `onBackPress` / `onDismiss` straight through to `nsh/base`.
  // Consumed through Keel's barrel: a guarded page (`popOnBack={false}`) keeps
  // its route and reports the blocked press with no dismiss; once unguarded,
  // back pops the route and fires `onDismiss`. On the previous pin
  // (`sg-v2.12.0`) the doc/props passed through too, but this harness pins the
  // contract at the released tag (the same readouts as upstream
  // `src/sg/kit/navpage-back.test.tsx`).
  const app = await open("./solid-glass.navpage-back.harness.tsx", { platform: "macos", reducedMotion: true });
  const routes = () => app.texts("id:navpage-routes").join("");
  const presses = () => Number(app.texts("id:navpage-presses").join(""));
  const blocked = () => Number(app.texts("id:navpage-blocked").join(""));
  const dismisses = () => Number(app.texts("id:navpage-dismisses").join(""));

  expect(routes()).toBe("home,detail");
  expect(presses()).toBe(0);
  expect(blocked()).toBe(0);
  expect(dismisses()).toBe(0);

  // Guarded: popOnBack={false} keeps the route on back, reports the press as
  // blocked and fires no dismiss.
  await app.press("id:navpage-guard");
  await app.back();
  await app.wait(120);
  expect(routes()).toBe("home,detail");
  expect(presses()).toBe(1);
  expect(blocked()).toBe(1);
  expect(dismisses()).toBe(0);

  // Unguarded: popOnBack turns true, the next back pops the route and fires
  // onDismiss; the top page's onBackPress reports the pop too.
  await app.press("id:navpage-guard");
  await app.back();
  await app.waitUntil(() => routes() === "home");
  expect(presses()).toBe(2);
  expect(blocked()).toBe(1);
  expect(dismisses()).toBe(1);
  expect(app.shows("text:Page home")).toBe(true);
  expect(app.shows("text:Page detail")).toBe(false);
});
