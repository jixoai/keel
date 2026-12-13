# Proposal

## Why

Phase 1 established Quiet Workshop and the shared workspace shell, but the working conversation still needs a deliberate reading and action hierarchy for dense, active sessions. This slice makes message history, tool work, human decisions, model choice and session facts feel like one calm, trustworthy product across web and TUI without changing who owns conversation truth.

## What Changes

- Give user turns, assistant answers, reasoning, tool work, approvals and lifecycle summaries a legible, consistent hierarchy; keep raw detail available on demand rather than making it the default reading surface.
- Refine approval and question cards so the requested decision, available choices, recommendation, timeout and terminal outcome remain clear and actionable, including read-only embeds.
- Refine the per-session model picker and status pane around the actual next-run selection and server-reported activity; never write tenant defaults or infer Agent state in the renderer.
- Improve keyboard discovery and long-history orientation while preserving per-session scroll intent, text selection, single-writer scroll behavior and the existing SSE-driven transcript.
- Bring TUI transcript hierarchy, controls and keyboard guidance into parity with the same NSH components and authoritative data.
- Add focused behavior, geometry and accessibility checks plus reproducible before/after and interaction evidence for the affected conversation surfaces.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `client-shell`: Define the working-conversation presentation and navigation contract across workspace, embedded use and TUI, including truthful activity/decision states, usable long-history navigation, model/status facts and responsive interaction targets.

## Impact

- Primary surfaces: `web/src/screens/conversation.tsx`, `messages.tsx`, `composer.tsx`, `model-picker.tsx`, `session-status-pane.tsx`, and the conversation harnesses/tests.
- Shared system: existing `web/src/ui/kit` components and `web/theme.json` tokens only; no parallel component library, hand-built shadcn substitutes, OpenDesign assets or non-semantic colors.
- Data and runtime: existing `data/store`, session projections, SSE/replay, model selection, decisions, queue/guide, stop and embedded `KeelHarnessChatView` contract remain authoritative and unchanged unless a proven contract gap requires a separately specified and tested API change. No backend or database change is planned.
- Delivery: this is a local-only Phase 2 change for issue #228. It stays open and unarchived; no push, PR or deployment is part of this task.
