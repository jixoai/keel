# Tasks

- [ ] Trace and preserve decision kind, options, allowFreeText, deadline, answer text through Go → HTTP → store → chat contract.
- [ ] Add fixture coverage for confirm, choice, free-text prompt, and prompt with `allowFreeText=false`. Sensitive masking is deferred until the server contract exposes an explicit sensitivity marker.
- [ ] Add failing tests for prompt answer, submission states, deadline display, timeout and answered states.
- [ ] Implement prompt input and answer payloads without regressing option keyboard behavior.
- [ ] Defer automatic sensitive masking to server sensitivity contract #307; defer deadline pause/stop controls to server API change #300.
- [ ] Run focused web/Go tests and capture 1280/390 dark/light evidence and HTML report.

## Review gates

- [ ] A security: no client-side sensitivity guessing; automatic masking awaits the server marker in #307.
- [ ] B function/link: click/input → durable decision answer → projection; timeout and stop are truthful.
- [ ] C visual/device: 1280/390 dark/light screenshots cover all three decision kinds and input states.
- [ ] P0/P1 clear; uncovered items listed in PR.
