# Tasks: keel-ui-icons

- [x] 1.1 Replace the five text-symbol stand-ins: `获取密钥 ↗` / `host ↗` →
  `iconTrailing="external"` + words; run graph `← parent` → `上级 parent`.
- [x] 1.2 Rebuild `scripts/kit-icon-lint.mjs` on a JSX/string scanner covering
  same-line and multiline children, expression children, HTML entities,
  `children=` props, template-literal label slots and pressable `<Text>`;
  prose passes only when the symbol sits between non-space characters.
- [x] 1.3 The exemption is looked up around the offending offset (a top-of-file
  waiver does not waive a distant line), with a self-test.
- [x] 1.4 Prove the exact review plant: `label={`${endpointHost()} ↗`}` fails
  `symbol-icon-slot`; `打开 / ↗` fails; `引擎 → 挂载` passes. Self-test covers
  every form, plus the Canvas a11y rule.
- [x] 1.5 `Icon`'s Canvas sets `accessibilityElementsHidden`; the decision is
  recorded in `docs/UI-ALIGNMENT.md` §9 and enforced by the gate.
- [x] 1.6 CI `kit hygiene lint` runs the icon self-test + scan; `kit-gate.sh`
  runs the same steps.
- [x] 1.7 Evidence: four surfaces (设置/侧栏/任务看板/Provider 列表) at 1280
  and 390, plus the five hunks and the gate proof.
