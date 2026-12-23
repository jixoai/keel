// The public contract of the embeddable board view — change
// keel-embeddable-board-view, slice B0.
//
// `KeelHarnessBoardView` renders the app's existing task queue and task thread
// for a host that compiles Keel source. This module is the contract only: types
// with no runtime body, so a downstream app can import them for its own
// props/state without pulling the screen graph in.
//
// Rules the types encode (design §2):
//   · navigation is an event, never a route read/write (the host may ignore it);
//   · `readOnly` defaults to true — the first slice is a read-only canvas;
//   · `channel` pins the queue filter; `initialQuery` applies once, and its
//     `project` is ignored;
//   · management faces (new task, channel admin, sync, automation) are off and
//     never render in the embed runtime.
import type { FetchLike } from "../data/http";
import type { BoardQuery } from "../data/board";
import type { JSX } from "nsh";

/** The embed's two faces. `task` is the queue route with a taskId open. */
export type BoardViewFace = "queue" | "task";

/** How the view picks its compact layout. `auto` measures the view itself (an
 * embedded pane is often narrower than the window); `wide`/`compact` force it. */
export type BoardViewLayout = "auto" | "wide" | "compact";

export type BoardViewTheme = "light" | "dark" | "system";

export type BoardViewDensity = "comfortable" | "compact";

/** A host-owned Keel Harness API origin and fetch. The fetch can add
 * credentials (cookies, bearer headers) and lets a native host use its own
 * session. Every `/v1/board/*` read, write and SSE stream plus the bootstrap
 * `/v1/auth/whoami` go through this transport only. */
export interface BoardViewTransport {
  baseUrl?: string;
  fetch?: FetchLike;
}

export interface BoardViewDataOptions {
  transport?: BoardViewTransport;
}

/** Which surfaces the view draws. `header` and `filters` default on; `newTask`,
 * `channelAdmin`, `sync` and `automation` default off and never render in the
 * embed runtime regardless of the value. */
export interface BoardViewVisibility {
  /** The header band and its tabs; default true. */
  header?: boolean;
  /** The state tabs and filter entry; default true. */
  filters?: boolean;
  /** Default false; the embed never renders it. */
  newTask?: boolean;
  /** Default false; the embed never renders it. */
  channelAdmin?: boolean;
  /** Default false; the embed never renders it. */
  sync?: boolean;
  /** Default false; the embed never renders it. */
  automation?: boolean;
}

/** One navigation intent. The view emits these; it never opens a Keel route
 * itself. A host without the named Keel view simply omits `onNavigate`. */
export type BoardViewNavigationIntent =
  | { kind: "task"; taskId: string }
  | { kind: "back" }
  | { kind: "queue" }
  | { kind: "workspace" }
  | { kind: "view"; view: "queue" | "sync" | "automation" };

/** Host-owned content. Every slot is optional; the built-in faces are used
 * when a slot is absent. */
export interface BoardViewSlots {
  /** A band inside the view, above the board header. */
  header?: JSX.Element;
  /** A band below the queue/task content. */
  footer?: JSX.Element;
  /** Replaces only the default zero-row queue empty face (`board-queue-empty`),
   * not the filtered/archived/no-channel/project branches or loading/error/
   * permission faces. The task-missing face (`view="task"` without `taskId`)
   * is reserved for a later slice per design §13 (B3 decides whether it also
   * consumes this slot); B0 wires no render for either. */
  empty?: JSX.Element;
}

export interface KeelHarnessBoardViewProps {
  /** `queue` or `task`. Default: `task` when `taskId` is set, else `queue`.
   * `view="task"` without `taskId` renders the designed task-missing face and
   * issues no thread read; `view="queue"` ignores a `taskId` prop. */
  view?: BoardViewFace;
  /** The task thread to open when the face is `task`. */
  taskId?: string;
  /** Pinned queue channel filter (a dedicated board is one channel). The
   * channel switcher is hidden, clear-all/reset keep the pin, and it wins over
   * `initialQuery.channel`. */
  channel?: string;
  /** Applied once after the board opens; `channel` wins and `project` is
   * ignored (forced `""`). */
  initialQuery?: Partial<BoardQuery>;
  /** The Keel transport this view reads/writes. Absent: the no-transport face,
   * no fetch and no host-origin fallback. */
  data?: BoardViewDataOptions;
  /** Default `auto` (measured view width). */
  layout?: BoardViewLayout;
  /** Default: no scheme change (the host's theme stands). */
  theme?: BoardViewTheme;
  /** Default `comfortable`. */
  density?: BoardViewDensity;
  /** Default `true` (read-only canvas). `false` restores task action writes
   * through the injected transport; management faces stay out of the embed. */
  readOnly?: boolean;
  visibility?: BoardViewVisibility;
  slots?: BoardViewSlots;

  /** Alias of `onNavigate({ kind: "task", taskId })`. Both run when both are
   * supplied; a missing handler is a no-op and a throwing one is swallowed. */
  onOpenTask?: (taskId: string) => void;
  /** Alias of `onNavigate({ kind: "back" })`; same alias rules. */
  onBack?: () => void;
  /** A navigation intent. **The view never navigates by itself.** */
  onNavigate?: (intent: BoardViewNavigationIntent) => void;
  /** The queue query changed (a notification; the embed writes no URL). */
  onQueryChange?: (query: BoardQuery) => void;
}
