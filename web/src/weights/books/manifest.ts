// Books / chrome domain Weight registry (issue #717, change keel-ui-composition).
//
// Every Books-domain page state machine is a pure `./<name>.machine.ts`
// (type-only imports; `machine` export). The meta maps each machine state onto
// one of solid-glass PreviewPanel's seven fixed tabs (default / hover / focus /
// disabled / loading / empty / error) so ComponentsPreview can render every
// declared state with real fixtures.
import type { WeightMeta } from "../types";

export const domainWeights: WeightMeta[] = [
  {
    id: "books.chrome",
    domain: "books",
    title: "BooksChrome",
    states: {
      identity: "default",
      records: "default",
      teams: "default",
      "team-run": "loading",
      "teams-denied": "error",
      board: "default",
      gone: "empty",
      fallback: "error",
    },
    machine: "./chrome.machine",
  },
  {
    id: "books.identity",
    domain: "books",
    title: "IdentityPage",
    states: {
      permission: "error",
      loading: "loading",
      error: "error",
      empty: "empty",
      ready: "default",
    },
    machine: "./identity.machine",
  },
  {
    id: "books.bots",
    domain: "books",
    title: "BotsPage",
    states: {
      permission: "error",
      loading: "loading",
      error: "error",
      empty: "empty",
      notfound: "empty",
      success: "default",
    },
    machine: "./bots.machine",
  },
  {
    id: "books.teams",
    domain: "books",
    title: "TeamsPage",
    states: {
      permission: "error",
      loading: "loading",
      error: "error",
      empty: "empty",
      nomatch: "empty",
      success: "default",
    },
    machine: "./teams.machine",
  },
  {
    id: "books.records",
    domain: "books",
    title: "RecordsPage",
    states: {
      permission: "error",
      loading: "loading",
      unavailable: "empty",
      error: "error",
      empty: "empty",
      success: "default",
    },
    machine: "./records.machine",
  },
  {
    id: "books.run",
    domain: "books",
    title: "RunPage",
    states: {
      loading: "loading",
      permission: "error",
      error: "error",
      empty: "empty",
      partial: "empty",
      success: "default",
    },
    machine: "./run.machine",
  },
  {
    id: "books.plugins",
    domain: "books",
    title: "PluginsPage",
    states: {
      permission: "error",
      forbidden: "error",
      loading: "loading",
      error: "error",
      empty: "empty",
      success: "default",
    },
    machine: "./plugins.machine",
  },
  {
    id: "books.command-palette",
    domain: "books",
    title: "CommandPalette",
    states: {
      closed: "disabled",
      "open-results": "default",
      "open-loading": "loading",
      "open-empty": "empty",
      "open-error": "error",
    },
    machine: "./command-palette.machine",
  },
  {
    id: "books.system-bar",
    domain: "books",
    title: "SystemBar",
    states: {
      hidden: "disabled",
      connecting: "loading",
      reconnecting: "loading",
      closed: "error",
    },
    machine: "./system-bar.machine",
  },
  {
    id: "books.dialog",
    domain: "books",
    title: "ConfirmDialog",
    states: {
      closed: "disabled",
      open: "default",
      busy: "loading",
      failed: "error",
    },
    machine: "./dialog.machine",
  },
  {
    id: "books.auth-gate",
    domain: "books",
    title: "AuthGate",
    states: {
      "web-login": "default",
      "native-checking": "loading",
      "native-offline": "error",
      "native-unavailable": "error",
    },
    machine: "./auth-gate.machine",
  },
];

/** Default export for consumers that read `{ domain, weights }`; the registry
 * generator and composition lint read `domainWeights`. */
const BOOKS_MANIFEST = { domain: "books" as const, weights: domainWeights };
export default BOOKS_MANIFEST;
