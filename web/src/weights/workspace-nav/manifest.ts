// Workspace-navigation domain Weight registry (issue #717, Keel-Weight).
//
// Every Weight in this domain: its pure `./<name>.machine.ts` (exporting
// `machine`; `import type` only), the enumerable machine states, and the
// explicit mapping of every state onto one of solid-glass PreviewPanel's
// seven fixed tabs (default / hover / focus / disabled / loading / empty /
// error). Titles stay ASCII (preview hosts localize); the components that
// consume these machines live in the domain's Page-Content screens
// (`screens/work-navigation.tsx`, `work-draft-panel.tsx`, `session-list.tsx`,
// `session-status-pane.tsx`, `workspace-columns.tsx`) and the kit-atom Weights
// in this directory.
import type { WeightMeta } from "../types";

export const domainWeights: WeightMeta[] = [
  {
    id: "workspace-nav.work-navigation",
    domain: "workspace-nav",
    title: "WorkNavigation",
    states: {
      denied: "error",
      loading: "loading",
      unavailable: "disabled",
      error: "error",
      empty: "empty",
      ready: "default",
    },
    machine: "./work-navigation.machine",
  },
  {
    id: "workspace-nav.work-mode",
    domain: "workspace-nav",
    title: "WorkModeTabs",
    states: {
      bots: "default",
      projects: "default",
      sessions: "default",
    },
    machine: "./work-mode.machine",
  },
  {
    id: "workspace-nav.roster",
    domain: "workspace-nav",
    title: "RosterList",
    states: {
      denied: "error",
      error: "error",
      loading: "loading",
      "teams-unreadable": "disabled",
      "teams-failed": "error",
      "teams-slow": "loading",
      empty: "empty",
      ready: "default",
    },
    machine: "./roster.machine",
  },
  {
    id: "workspace-nav.roster-entry",
    domain: "workspace-nav",
    title: "RosterEntry",
    states: {
      collapsed: "default",
      permission: "disabled",
      loading: "loading",
      error: "error",
      empty: "empty",
      ready: "default",
    },
    machine: "./roster-entry.machine",
  },
  {
    id: "workspace-nav.project-create",
    domain: "workspace-nav",
    title: "ProjectCreateSheet",
    states: {
      closed: "default",
      open: "default",
      submitting: "loading",
      error: "error",
      "icon-unavailable": "disabled",
    },
    machine: "./project-create.machine",
  },
  {
    id: "workspace-nav.work-draft-panel",
    domain: "workspace-nav",
    title: "WorkDraftPanel",
    states: {
      closed: "default",
      open: "default",
      submitting: "loading",
      error: "error",
      "created-retry": "error",
      denied: "disabled",
      "abandon-confirm": "focus",
    },
    machine: "./work-draft-panel.machine",
  },
  {
    id: "workspace-nav.session-list",
    domain: "workspace-nav",
    title: "SessionList",
    states: {
      loading: "loading",
      ready: "default",
      empty: "empty",
      "search-empty": "empty",
      error: "error",
      denied: "error",
      refreshing: "loading",
    },
    machine: "./session-list.machine",
  },
  {
    id: "workspace-nav.session-source",
    domain: "workspace-nav",
    title: "SessionSourceFilter",
    states: {
      all: "default",
      mine: "focus",
      shared: "hover",
    },
    machine: "./session-source.machine",
  },
  {
    id: "workspace-nav.session-status-pane",
    domain: "workspace-nav",
    title: "SessionStatusPane",
    states: {
      empty: "empty",
      ready: "default",
      "plugins-loading": "loading",
      "plugins-denied": "disabled",
      "plugins-error": "error",
      "deliverables-loading": "loading",
      "deliverables-denied": "disabled",
      "deliverables-error": "error",
      "deliverables-empty": "empty",
      "preview-open": "focus",
    },
    machine: "./session-status-pane.machine",
  },
  {
    id: "workspace-nav.workspace-columns",
    domain: "workspace-nav",
    title: "WorkspaceColumns",
    states: {
      "single-column": "default",
      split: "default",
      "split-with-side-pane": "default",
    },
    machine: "./workspace-columns.machine",
  },
  {
    id: "workspace-nav.row-interaction",
    domain: "workspace-nav",
    title: "RowInteraction",
    states: {
      rest: "default",
      hover: "hover",
      focus: "focus",
      "menu-open": "focus",
    },
    machine: "./row-interaction.machine",
  },
  {
    id: "workspace-nav.project-bot-group",
    domain: "workspace-nav",
    title: "ProjectBotGroup",
    states: {
      collapsed: "default",
      expanded: "default",
      "auto-expanded": "focus",
    },
    machine: "./project-bot-group.machine",
  },
  {
    id: "workspace-nav.app-shell",
    domain: "workspace-nav",
    title: "AppShell",
    states: {
      wide: "default",
      "single-list": "default",
      "single-chat": "focus",
      "wide-side-pane": "focus",
    },
    machine: "./app-shell.machine",
  },
  {
    id: "workspace-nav.single-screen",
    domain: "workspace-nav",
    title: "SingleScreen",
    states: { list: "default", chat: "focus" },
    machine: "./single-screen.machine",
  },
  {
    id: "workspace-nav.side-pane",
    domain: "workspace-nav",
    title: "SidePane",
    states: { closed: "disabled", open: "default" },
    machine: "./side-pane.machine",
  },
  {
    id: "workspace-nav.toasts",
    domain: "workspace-nav",
    title: "ToastStack",
    states: { empty: "empty", items: "default" },
    machine: "./toasts.machine",
  },
  {
    id: "workspace-nav.workspace-widths",
    domain: "workspace-nav",
    title: "WorkspaceWidths",
    states: { unmeasured: "disabled", measuring: "loading", restored: "default" },
    machine: "./workspace-widths.machine",
  },
];
