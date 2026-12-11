# Tasks: keel-ui-sizing

- [x] 1.1 Extend `web/src/ui/kit/tokens.ts` with the named roles the sweep
      needs; keep one source (tokens file) for every value.
- [x] 1.2 Rebuild `scripts/kit-size-lint.mjs` around the rule, not the debt:
      no value allowlist; the whole file is scanned with comments/strings
      blanked and offsets preserved, so a multiline size expression is one
      value; every numeric literal in it (decimal, exponent, hex, unary sign,
      product) fails unless 0/1; `Skeleton`'s exception is its own tag's
      attribute range; per-style-object corner rule that ignores `//` comments
      and accepts a sibling `corners()` in a style array.
- [x] 1.3 Sweep every violation (488 on `origin/main`) to a named read; verify
      each replacement resolves to the original pixel value (six 36→38 drifts
      were caught and corrected to `box.row`).
- [x] 1.4 Restore the two unintended geometry changes the first pass made:
      task-panel event seq `44` (now `column.seq`), shell active bar radius `1`
      (now `radius.hairline`); `touchStyle`/`touchTargetStyle` are `minHeight`/
      `minWidth` floors, not `height`/`width` caps.
- [x] 1.5 Kit and screens: every non-pill `borderRadius` has `borderCurve` in
      the same style object (86 screen surfaces swept).
- [x] 1.6 Fix the `kit-imports` baseline (2→0) and make it a caller; the
      raw-colour rule ignores comments (issue refs like `#146`), and harness
      files are fixtures, not product surfaces. No waivers.
- [x] 1.7 Evidence: `scripts/ui-hygiene-evidence.mjs` measures Switch/Radio
      rows and compares x/y and missing boxes over the union of viewports and
      surfaces; both reports must have passed and carry viewports with
      measurements (an empty/vacuous report fails), and `--self-test` proves
      it; captures 设置·通用, 设置·外观, Provider 列表, 对话, 侧栏, 任务看板 at
      1280×900 and 390×844.
- [x] 1.8 Split `kit-imports`/`kit-gate` wiring with the sizing gate; icon gate
      lives in `keel-ui-icons`.
- [x] 1.9 Property-name spellings: identifiers are unescaped first
      (`\uXXXX` / `\u{…}`), then computed/quoted/bare names fold to `name:`;
      an escaped name in key position fails `escaped-name`. Key position is
      judged on the raw-offset mask (comments/string contents blanked, offsets
      unchanged), so a brace or comma inside prose cannot make a word look like
      a key; prose controls cover comment, string, JSX text, attribute and
      template forms. The adversarial matrix is 31 rows (every rule × multiline,
      encoded, separator, computed (quoted and bare bracket), quoted, escaped,
      logical).
