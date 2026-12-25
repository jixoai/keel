# Design: keel-ui-icons

## 1. Placement is the rule

An icon is a symbol in an icon role; prose is a symbol inside words. The rule
is positional, not an alphabet:

- a child whose whole content is one symbol (`×`, `▶`, `✕`) — icon;
- a `label`/`text`/`title`/`children` value whose first or last non-space
  character is a symbol (`获取密钥 ↗`, `打开 / ↗`) — icon slot;
- a symbol with non-space characters on both sides (`引擎 → 挂载`, `2 × 4`,
  `j / ↓ 下一行`) — prose.

## 2. Every form the source can write

The scanner understands quoted strings, template literals (static runs around
`${…}`), JSX text children across lines, expression children (`{'×'}`), and
HTML entities (`&#x2715;`, `&times;`). A symbol is decoded before judging, so
an entity and its glyph are the same offender. A dynamic expression sibling
(`{change().from} → {change().to}`) is prose context: the lint cannot judge a
value it does not see.

## 3. The icon Canvas is decorative

`Icon` renders a `Canvas` beside its words; the press target (`IconButton
label`) or the text carries the accessible name. The Canvas therefore sets
`accessibilityElementsHidden`, and `canvas-without-a11y` fails the module if
that is removed. This is the a11y half of #143, decided in one place instead of
per call site.
