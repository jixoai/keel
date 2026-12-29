# Keel · Quiet Workshop

Design direction for issue #228 · 2026-12-12 · Phase 1

## Product promise

**A composed place to think, delegate and finish work.** Keel should feel capable before it feels technical. The reader always understands where they are, what is happening, and the next useful action. High-end means restraint, legibility and continuity—not oversized decoration.

Owner's creative brief is authoritative: independent design, no OpenDesign, no obligation to reproduce the previous DESIGN.md. This direction respects the existing shadcn-derived NSH kit and realtime engine rather than inventing a second product underneath them.

## 1. Visual language

### Palette: graphite, paper, jade

- **Graphite** is slightly warm, not absolute black. Navigation is the quietest/darkest plane; the conversation is a clear, open working surface. Cards rise through a small luminance step, not black drop shadows.
- **Paper** is a soft off-white, with pale mineral navigation and true dark ink. Light mode is a deliberately composed palette, never an inverted screenshot.
- **Jade** is the sole identity accent: a soft, desaturated green in dark mode and a deep botanical green on paper. Use it for the primary action, current navigation and keyboard focus—not every icon or line.
- Status hues remain semantic: amber needs attention, red means a failed/destructive action, green confirms a completed action, blue means information. A status always has words or an icon as well as color.
- All colors live in `web/theme.solid-glass.json`; the typed kit surface is the only consumer API. No inline color literals in screens.

### Typography

- Local system sans: SF/Segoe UI/PingFang; no network font dependency, no synthetic display typeface. Mono only for shortcuts, IDs, timings and technical details.
- 14px working text, 12px supporting metadata, 16px prominent row/toolbar text, 20px section headings, 28–32px welcome headline. The 12px metadata floor is real ink, not decorative microtype.
- Weight does the work: 400 supporting prose, 500 interactive labels, 600 titles. Avoid all-caps CJK and wide letter spacing in everyday navigation.
- Conversation prose stays within a readable measure. Long code and tool output scroll within their surface, never widen the page.

### Rhythm, density and shape

- Keep the existing 4px spacing vocabulary, with 8/12px control rhythm, 16px panel gutters, 24/32px section rhythm and 40px welcome breathing room.
- Use compact persistent chrome and generous content space. Do not confuse premium with empty: session rows remain scannable two-line rows and every content panel earns its width.
- Controls use soft 8px corners; panels 12px; the composer 16px. Pills mean a compact status, never an entire layout.
- Dividers establish information groups. Avoid a rectangle around every item and nested cards inside cards.
- A focus ring is a sharp, visible semantic outline. Hover is a small surface change; selected is distinguishable without hovering.

### Motion

- Daily navigation and keyboard actions are immediate. No entrance choreography when switching sessions.
- Pointer feedback uses the kit's existing subtle press scale and 120–160ms color/opacity transitions.
- Occasional dialogs/toasts use 180–220ms ease-out. No bounce, scrolling marquee or perpetual decorative motion.
- Reduced-motion preferences are inherited from the kit. Streaming text remains data, not an animation effect.

## 2. Brand mark — a structure, not an initial

Keel is the load-bearing spine that lets independent Agent work become one trustworthy deliverable. Three concepts were considered from that product meaning:

| Concept | Geometric construction / metaphor | Why Keel |
| --- | --- | --- |
| **Joined Keel · selected** | Two upright ribs descend into one joined lower hull; a continuous central spine carries the joint (issue #702 redraws it as Vitro Liquid Glass: two curved rib pairs sweep from the lower spine up the sides) | Independent work stays composable, a single durable spine carries the result. Neither a letter K nor a generic sparkle/robot face |
| Dock joint | Two open brackets slide into a central negative-space socket | Expresses plug-in composition and a stable runtime, but reads too much like generic developer tooling at 16px |
| Delivery bed | Three small modules sit on one broad foundation line | Expresses safe delivery and orchestration, but the tiny modules lose identity in a tray and resemble a dashboard chart |

**Selected geometry (issue #702 — Vitro Liquid Glass app icon).** The app icon is now an Icon Composer document rendered by Vitro: `design/app-icon/keel.icon` (source layer SVGs in `design/app-icon/src/`, rebuild with `design/app-icon/build.sh`; see `design/app-icon/README.md`). On a 1024 pt canvas the center spine runs from (512,140) to (512,884) at 104 pt; two mirrored rib pairs (`M512 752 C 352 752 208 636 208 380` and `M512 504 C 404 504 312 410 312 226`, plus their right mirrors) at 96 pt stroke in theme dark-brand `#54d2a4`; background gradient `#1B6A56 → #07241E`; spine fill `system-light` in Default and `#EFFFF8` in Dark. The flat vector marks, tray template, favicon and 16/24/32 mark PNGs are generated from the same geometry by `scripts/keel-brand.mjs`; palette values are read from `web/theme.solid-glass.json` rather than duplicated. The form still has no letterform, star, face or implied “AI magic.”

- **16px**: spine plus two rib pairs stay distinct; no text or fine inset. Tray is a transparent single-ink template (`web/assets/tray-star.svg`). Small-size exports are checked with Vitro's real 16/32 px renders (`design/app-icon-vitro/appearances-16px-1x.png`, `-32px-1x.png`), not downscales.
- **24 / 32px**: same silhouette and open counters, suitable for header and favicon. Header marks use theme-specific monochrome jade/green exports; UI icons remain lucide.
- **512 / 1024px**: Liquid Glass groups (Spine + Ribs, two visible groups ≤ Xcode's four) over the deep-sea field; the system draws the squircle, rim, specular and shadows. No hand-written bevel, gradient on the mark, or black drop shadow.
- **Dark / light / clear / tinted**: all six appearances come from the same two groups; Dark switches the spine to `#EFFFF8` (system-light is translucent over the dark glass) and uses the system dark background.
- **Destinations**: `web/icon.png` is the Vitro Default 1024 render (squircle with transparent corners, 8-bit sRGB RGBA) and the single source NSH reads; `web/assets/brand/` carries header SVGs and Vitro 16/24/32/512/1024 renders plus `keel.icns`; `web/assets/tray-star.svg` is the native tray source (the established release path keeps its filename, not its old shape). `cmd/keel/assets/icon.png` and `icon.icns` are ignored release staging, copied from `web/icon.png` and `web/assets/brand/keel.icns`; they are never force-added. NSH derives the packaged favicon and native ICNS/ICO from the `icon` setting; Windows `keel.exe` embeds `cmd/keel/rsrc_windows_amd64.syso` generated from `web/icon.png` with `go run ./scripts/gen-win-icon` (alpha kept, so Windows shows the macOS-style squircle). Generated sizes and checksums are recorded in `web/assets/brand/manifest.json`; actual native packaging remains a maintainer/device gate.

## 3. Information architecture

```text
System bar     Keel / current place       [command] [notifications] [appearance]
              plugin contributions use real, bounded slots

Desktop        Work rail   Session index                  Working surface
               Workspace   New conversation                Title + model + details
               Board       Search                         
               Bots        All / Mine / Shared              Transcript / welcome
               Teams       Recent sessions                 
               Settings                                  Composer + next action

Phone          System bar
               Session index OR one conversation + Back
               Labelled daily tabs (4) + More → complete list sheet
```

### Navigation decisions

1. Replace numbered chapters with a **labelled working list** (issue #381): icon and text stay together, a small section caption names the list, one selected pill marks the current chapter, and Settings is pinned below it. The list is a stable 208px column (its 168px floor on a 768–1023px desktop), not a resizable content pane; the system bar's toggle hides it entirely (the macOS reference's collapsed state) and restores it. This deliberately supersedes the left-navigation resize clause of `keel-pane-resize`; the session index and extension rail keep their splitters, keyboard steps and persistence.
2. The shell's chrome belongs to the window: the primary list, the session index and the top bar carry the platform's system material (macOS Liquid Glass on 26+, Vibrancy below it; Windows Mica through a transparent window with the system backdrop). The session index is a native `ResizablePanel`, which nsh 0.9.0 draws with its own opaque surface: it carries the material tint but cannot sample the window material, so the primary list and the top bar carry the real material. Web and Linux have no such material and use a two-stop theme gradient instead — bright but not white in light mode, its analogue in dark mode, measured at WCAG AA against the foreground and muted-foreground tokens. The main column keeps the opaque theme background. No surface fakes glass with an opaque colour, and native never declares a `backdropFilter`.
3. A phone's primary navigation is the bottom bar: at most four entries plus 「更多」, whose bottom sheet holds the complete list (the same table as the desktop list, so new entries overflow instead of squeezing the bar).
4. The session index owns creation, search and the existing all/mine/shared views. New conversation is the one clear action. Refresh is recovery, not an everyday task; the normal list is event-driven.
5. The conversation owns its title, model and current state. Details are opt-in. Avoid redundant state pills and truncation battles, especially on 390px.
6. Keep deep links, browser history and capability gates. No dead destinations or role-name checks. Settings/plugins/auth retain their current routing in Phase 1.
7. The phone is a deliberate single-column product. Tabs are labelled, touch targets are ≥44px, and conversation Back preserves the open session. Shared shell actions must not consume the whole header.
8. Existing `keel-work-ia` (Bots/Projects/Sessions, pins and devices) is a separate approved domain change. This slice does not counterfeit those entities. Its structure can fit this visual language later without changing the engine.

## 3. Workspace experience

### First use / empty

The welcome is useful, not a marketing screen. One calm headline and a short explanation lead into 2–3 grounded starting points such as organizing a plan, checking a project or drafting a document. Suggestions **prefill** the composer; they never send on behalf of the reader. A visible composer means the next action is obvious.

### Existing conversation

Give the transcript more space by reducing chrome, not by shrinking type. User input and assistant work have different visual weight. Tools/approvals remain actionable and honest. Connection loss preserves history and draft, says what is retrying, and never claims the work completed.

### Composer

A softly elevated writing surface with a visible boundary, comfortable text inset and one unambiguous send action. Keep attachments available. Queue/guide are advanced delivery choices that matter **during a run**; do not make an idle reader learn the execution protocol to write their first message. Running/stopping/error states remain explicit and preserve current semantics.

### State vocabulary

| State | Reader's question | Treatment / next action |
| --- | --- | --- |
| Loading | Is it responding? | Bounded skeleton in the actual content region; no fake conversation |
| Empty | What can I do here? | Clear title, one explanation, useful safe action; search-empty offers clear search |
| Error | Is my work safe? | Plain-language reason near the failed action, preserve draft/history, retry only where meaningful |
| Permission / read-only | Why can I not act? | Explicit read-only/permission wording; hide unavailable destinations through capabilities; do not invite impossible writes |
| Success | What changed / what next? | Actual persisted/streamed result, current selection, one next useful action; no fake “all systems operational” metrics |

## 4. Component strategy and architecture

- Use `web/src/ui/kit` as the sole screen component import. Its documented shadcn official-source ports, NSH native interaction primitives and monochrome lucide paths remain the component foundation.
- Compose official Button, Input, Tabs, Empty, Skeleton, Badge, DropdownMenu, Dialog, Tooltip and layout blocks. No new hand-drawn button/menu/dialog or custom state engine.
- Theme is shared. Layout role constants live in kit tokens/layout, not screen magic numbers. Screens own content and interaction orchestration; stores own data and truth.
- Preserve the frozen chat-surface contract, the embedding boundary and SSE replay/deduplication. No API/schema migration is needed for Phase 1. Future backend changes are allowed, but must be explicit, minimal and tested.
- NSH components execute once; reactive reads stay inside JSX getters / If. Never capture live route, theme or session state into a body-level constant.
- TUI uses the same TSX. Every icon-only action has readable terminal wording. Do not equate browser emulation or TUI stubs with native-device acceptance.

## 5. Full-client delivery sequence

| Slice | Priority | Scope and design outcome |
| --- | --- | --- |
| 1 · Foundation / this phase | P0 | Dark/light tokens, compact shell/navigation, quieter system bar, session index, welcome and composer, responsive 1280/390, TUI regression |
| 2 · Working conversation | P0 | Message/tool hierarchy, approvals, model picker, status pane, long-history reading, keyboard/reduced motion and TUI transcript |
| 3 · Board | P0 | Queue → task → reply/action → live result, ownership/needs hierarchy, sync/automation, all five states |
| 4 · Setup and trust | P0 | Auth/bootstrap/change-password, providers/secrets/storage/update; no dead-end first run, legible mobile forms |
| 5 · Extensions and people | P1 | Plugins, employees/teams/identity/records; coherent dense tables and real plugin availability, no default raw JSON wall |
| 6 · Cross-host finish | P0 | Native system chrome, physical touch/keyboard verification, full TUI shards, light-mode audit, release-build evidence |

Each slice gets its own acceptance surface and evidence. This document is a direction and roadmap, not a claim that the entire client is redesigned.

## 6. Owner semantics and defect backlog

### #195: future work navigation, not decorative tabs

The approved model is **Work → Bots | Projects | Sessions**, three projections of the same Session set. It replaces the existing all/mine/shared filter when the domain slice ships; shared sessions appear only in Sessions. Phase 1 retains the real existing source views until those contracts exist—no fake Project or Pin endpoint.

- Bots order uses the most recent Owner-authored message received by that Bot; Bot replies cannot jump the index. Projects show the Bot's newest **created** session within that project, not its most recently updated one.
- Project↔Bot is explicit membership, including members without sessions. Project↔Session is many-to-many; Session↔Bot remains one-to-one. The session summary must eventually carry Bot identity and Project chips rather than an N-request UI join.
- Pins are account-scoped, draggable and keyboard-sortable with versioned conflict handling. The Pin region appears in all views; pinning in Sessions moves the entry out of the ordinary list, while Bots/Projects retain their entries. Shared-element motion is a progressive enhancement, not a correctness dependency.
- Project Logo is a reusable composite control (text/emoji, wrapping, font size, background pattern and adjustable gradient colors), not fixed templates. This specific user-authored identity exception is not a license for decorative UI gradients.
- Device is the credential boundary and itself a root Sandbox. A Sandbox belongs to exactly one Device and contains no credentials; parent addresses form an acyclic chain to that root. Project, Bot, Session and Sandbox are orthogonal; their association/grant tables must stay independent. Session selects which authorized Sandboxes Bash can use. Validate this model CLI-first before drawing a management surface.
- Project→Board means channel path/prefix mapping, never `boards.project_id`. Per-Bot/team grants and real SSH/device import remain explicit follow-up work.
- The compact rail and session index are stable slots; the future projection selector replaces the source-filter region without changing the conversation/embedding layout or realtime owner.

### #94 / #178 / #103: acceptance backlog

| Defect / principle | Owning slice and concrete check |
| --- | --- |
| Employee/team header-data column misalignment; permanently empty activity column | 5: common measured table layout; do not render a fabricated activity fact |
| Model settings 390 clipped fact rows; tiny/low-contrast credential labels | 4: wrap facts, ≥12px supporting text, field-specific contrast and 390 screenshot |
| Board sync retry outside 390; nine queue tabs overflowing; channel management missing | 3: bounded adaptive controls, visible channel switch/manage, actions→write→event→UI |
| Transcript paints through header; failure duplicated in bubble/banner; tool JSON wall | 2: opaque header/clip boundary, one readable failure reason, structured tool summary with details disclosure |
| Version/build misinformation and full-width build badge | 4: injected release facts only, bounded badge, explicit unknown |
| Plugin empty placeholders with only permission warnings; multilingual copy | 5: actual capability-aware five states and locale-backed copy |
| 28px composer / Board touch targets | 1 composer, 3 Board: measured ≥44px touch bounds, not icon-size assertions |
| Normal queue refresh controls | 1 removes session refresh from everyday chrome; 3 removes Board refresh in favor of SSE recovery |
| Native logout | 4/6: preserve native local-admin boundary; no web-only logout control in native shell |
| Self-explanation, progressive disclosure, spatial continuity, keyboard-first, optimistic truth, undo, five states, context, intent | All slices: verify a useful next action, retain context/draft, never animate a keyboard user into waiting; destructive behavior stays explicit until an undo contract exists |

## 7. Acceptance and known boundaries

- First capture before, then implement, then inspect after. 1280×900 and 390×844, 2× raster, actual theme switch, fonts settled. Every changed production UI file maps to before/after evidence; five states are driven in the real component tree, not painted into report images.
- Script-generated HTML report + coverage; `nsh check`, relevant TUI files, kit self-tests/web lints and strict OpenSpec validation.
- NSH 0.10.0 ships the 0.9.0 web-test wasm fix; the browser gate (`nsh test --target web src/screens/board/board.web.test.tsx`) runs again, while release previews still use the `nsh package --target web` artifact.
- Local fixture evidence demonstrates interaction/layout, not production backend acceptance. Real service, native hardware, public report hosting, CI shards and deployment remain explicit maintainer handoff needs.
