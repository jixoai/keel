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
  {
    id: "books.sheet",
    domain: "books",
    title: "BooksSheet",
    states: { closed: "disabled", open: "default" },
    machine: "./sheet.machine",
  },
  {
    id: "books.toggle",
    domain: "books",
    title: "BooksToggle",
    states: { off: "disabled", on: "default" },
    machine: "./toggle.machine",
  },
  {
    id: "books.action",
    domain: "books",
    title: "BooksAction",
    states: { idle: "default", busy: "loading", error: "error" },
    machine: "./action.machine",
  },
  {
    id: "books.notice",
    domain: "books",
    title: "BooksNotice",
    states: { hidden: "disabled", success: "default", danger: "error" },
    machine: "./notice.machine",
  },
  {
    id: "books.accounts-section",
    domain: "books",
    title: "AccountsSection",
    states: { overview: "default", capabilities: "default", groups: "default", bots: "default", security: "default" },
    machine: "./accounts-section.machine",
  },
  {
    id: "books.bots-section",
    domain: "books",
    title: "BotsSection",
    states: { identity: "default", work: "default", capabilities: "default", keys: "default", sessions: "default" },
    machine: "./bots-section.machine",
  },
  {
    id: "books.teams-section",
    domain: "books",
    title: "TeamsSection",
    states: { mission: "default", roster: "default", runs: "default", records: "default" },
    machine: "./teams-section.machine",
  },
  {
    id: "books.inspector-tab",
    domain: "books",
    title: "RunInspectorTab",
    states: { summary: "default", tools: "default", permissions: "default" },
    machine: "./inspector-tab.machine",
  },
  {
    id: "books.records-filter",
    domain: "books",
    title: "RecordsFilterSheet",
    states: { closed: "disabled", kind: "default", result: "default" },
    machine: "./records-filter.machine",
  },
  {
    id: "books.nav-pref",
    domain: "books",
    title: "PrimaryNavPref",
    states: {
      "pending-expanded": "loading",
      "pending-collapsed": "loading",
      "restored-expanded": "default",
      "restored-collapsed": "default",
    },
    machine: "./nav-pref.machine",
  },
  {
    id: "books.live-badge",
    domain: "books",
    title: "LiveBadge",
    states: { live: "default", degraded: "loading", offline: "error" },
    machine: "./live-badge.machine",
  },
  {
    id: "books.plugin-top-band",
    domain: "books",
    title: "PluginTopBand",
    states: { empty: "disabled", panels: "default", slot: "default" },
    machine: "./plugin-top-band.machine",
  },
  {
    id: "books.form-dialog",
    domain: "books",
    title: "FormDialog",
    states: { closed: "disabled", open: "default", busy: "loading", error: "error", done: "default" },
    machine: "./form-dialog.machine",
  },
  {
    id: "books.checks",
    domain: "books",
    title: "RiskChecks",
    states: { empty: "disabled", none: "default", partial: "focus", all: "default" },
    machine: "./checks.machine",
  },
  {
    id: "books.fold",
    domain: "books",
    title: "BooksFold",
    states: { collapsed: "default", expanded: "focus" },
    machine: "./fold.machine",
  },
];

/** Default export for consumers that read `{ domain, weights }`; the registry
 * generator and composition lint read `domainWeights`. */
const BOOKS_MANIFEST = { domain: "books" as const, weights: domainWeights };
export default BOOKS_MANIFEST;
