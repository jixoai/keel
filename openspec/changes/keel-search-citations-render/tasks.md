# Tasks: keel-search-citations-render

> Issue `jixoai/keel#777` 第 3 点（前端 `webSearch` 块与 citations 渲染）。
> Base: `origin/main` @ `eabaec896`.

## 1. OpenSpec

- [ ] 1.1 Create `openspec/changes/keel-search-citations-render/` (proposal,
      tasks, spec delta).
- [ ] 1.2 `pnpm exec openspec validate keel-search-citations-render --strict`
      passes.

## 2. Core projection

- [ ] 2.1 `packages/chat-surface/src/types.ts`: additive optional
      `WorkSegment.webSearches?` / citations view shape (no existing field
      semantics changed).
- [ ] 2.2 `packages/chat-surface/src/events.ts`: parse `webSearch` blocks and
      text-block `citations` tolerantly (malformed/missing fields never throw).
- [ ] 2.3 `packages/chat-surface/src/projection.ts`: attach searches/citations
      to the segment, merge repeated searches, de-dupe replay by event identity.
- [ ] 2.4 `web/src/data/wire.ts` / `contract.ts`: expose the additive fields
      and document the block shape.

## 3. Renderer

- [ ] 3.1 `web/src/weights/workspace-chat/messages-weight.tsx`: render a search
      sources block (queries, results with clickable links + title/pageAge,
      error row) and citations, using kit components; links call `openUrl` and
      report a failure via `store.flash`; `replay` never rendered.
- [ ] 3.2 TUI idiom renders a plain-text search/source summary (no pixel-only
      assumptions).
- [ ] 3.3 Locales: add new `conversation.webSearch.*` (or equivalent) keys in
      both `zh-CN.json` and `en.json`; no new hardcoded zh/en.

## 4. Tests and evidence

- [ ] 4.1 `packages/chat-surface/test/`: parser + projection tests (parse,
      malformed tolerance, replay idempotence, no-search unchanged).
- [ ] 4.2 Web/TUI tests: rendered source titles/links/query/error appear; no
      search block renders unchanged; negative control (drop results → fails).
- [ ] 4.3 Gates: `cd packages/chat-surface && bun test`; `cd web && nsh check`;
      targeted `nsh test`; `node scripts/i18n-lint.mjs --web web` fresh 0;
      `node scripts/web-tests-shards.mjs --check` (if new test files);
      `check-test-practice`; `openspec validate --strict`; `git diff --check`;
      screenshots/evidence under `openspec/changes/keel-search-citations-render/evidence/`
      bound to the code head.
