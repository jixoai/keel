# Tasks: keel-search-panel

- [x] 1.1 Reproduce #178 item 3 on `origin/main` (562bb869): identify the
      surface as the global command palette; capture the 60-rune title
      overlap at 1440/1024/768/390 and the 28px rows / 30px search field.
- [x] 1.2 Add the evidence-only `?fixture=1&longTitles=1` launch knob (four
      sessions at the server's 60-rune derived-title limit); default fixture
      unchanged.
- [x] 2.1 Kit `Command`: one-line rows (`numberOfLines: 1`,
      `textOverflow: "ellipsis"`), named row heights (32 pointer / 44 at
      ≤767), matching native item height, one-surface search bar (borderless
      transparent input, one bottom rule), token group spacing, stable
      `command-row-<id>` test ids, and a pass-through `searchSuffix`.
- [x] 2.2 Palette: clear the Dialog's header/body gap so the bar meets the
      card's top edge; compact kit `Empty` with its search disc; pass the
      catalog's `loading` and show its spinner in the search suffix.
- [x] 2.3 Preserve semantics: the native label/keyword filter, autoFocus,
      Up/Down + Return, and Escape's clear-then-close are unchanged; the
      session list's local filter and 250ms bounded message search are not
      touched.
- [x] 3.1 TUI tests: one-line row geometry at 1440 and 390 (32/44, not
      clipped), empty state with the kit vocabulary, two-stage Escape.
- [x] 3.2 Browser evidence script: before/after at 1440/1024/768/390; gates
      for panel bounds, document overflow, row height/overlap, one-line text,
      field focus, arrow-key highlight, empty state and Escape; HTML report
      with a coverage matrix and UNCOVERED=0.
- [x] 4.1 `nsh check`, targeted TUI tests, `kit-size-lint`, `kit-icon-lint`,
      `kit-imports`, `ui-alignment`, `openspec validate --strict`; record the
      head SHA in the evidence report.
- [x] 4.2 Commit and push `task/keel-search-panel`; open the PR referencing
      #186 with file:line and commands. No merge (independent review).
