// The example domain manifest: the shape every `web/src/weights/<domain>/manifest.ts`
// must export. `domainWeights` is read by `scripts/gen-weight-registry.mjs`
// and validated by `scripts/ui-composition-lint.mjs` (states non-empty, every
// value a PreviewStateId, machine module exists and exports `machine`).
import type { WeightMeta } from "../types";

export const domainWeights: WeightMeta[] = [
  {
    id: "example.status-card",
    domain: "example",
    title: "StatusCard",
    states: {
      ready: "default",
      disabled: "disabled",
      submitting: "loading",
      confirmed: "default",
      failed: "error",
    },
    machine: "./status-card.machine",
  },
];
