// Preview-local top-layer tracking (#738 P2-1): canvas camera shortcuts must
// not fire while a modal, sheet or popup layer is open over the canvas.
//
// Native dialogs live in nsh's own window layer, outside what the JS tree can
// observe, so two sources feed this module:
//   1. explicit holds — preview-owned layers (the canvas overlay control, a
//      card's contained Dialog/AlertDialog/Sheet/popup previews, the page
//      wrappers' canvas-modal gates) report their open state reactively;
//   2. a web-host DOM fallback — any live `[role=dialog]` / `[role=alertdialog]`
//      / `.nsh-modal` / `dialog[open]`, or a popup listbox/menu rendered
//      outside `canvas-root` (nsh's overlay stack), counts as a layer. A card's
//      own always-mounted `role=listbox` specimen sits inside `canvas-root` and
//      is not a layer. TUI/headless targets have no DOM; they rely on (1).
//
// The held count is a plain counter; the reactive `layerOpen` signal is only
// written when the derived boolean actually flips, and the comparison reads it
// through `untracked` so an effect that holds a layer never subscribes to the
// signal it updates (no self-triggering effect loop).
import { cleanup, effect, signal, untracked } from "nsh";

let heldCount = 0;
let domOpen = false;
const layerOpen = signal(false);

const publish = () => {
  const next = heldCount > 0 || domOpen;
  if (untracked(() => layerOpen()) !== next) layerOpen.set(next);
};

/** Register one open preview layer; call the returned disposer when it closes
 * (or when the owning effect unmounts). */
export function holdPreviewLayer(): () => void {
  heldCount += 1;
  publish();
  let released = false;
  return () => {
    if (released) return;
    released = true;
    heldCount = Math.max(0, heldCount - 1);
    publish();
  };
}

/** Hold a preview layer for as long as `open()` is true inside the current
 * component (an effect): re-arms when the layer opens, releases when it closes
 * or the component leaves. */
export function holdPreviewLayerWhile(open: () => boolean): void {
  effect(() => {
    if (!open()) return;
    return holdPreviewLayer();
  });
}

/** Whether a preview-owned layer or a web-host top layer is open. Reactive:
 * reads the derived signal so an effect (e.g. the canvas keymap binding)
 * re-runs when a layer opens or closes. */
export function previewLayerOpen(): boolean {
  return layerOpen();
}

type MinimalElement = {
  closest?: (selector: string) => unknown;
};
type MinimalDocument = {
  querySelector?: (selector: string) => MinimalElement | null;
  querySelectorAll?: (selector: string) => ArrayLike<MinimalElement>;
  addEventListener?: (type: string, listener: () => void, capture?: boolean) => void;
  removeEventListener?: (type: string, listener: () => void, capture?: boolean) => void;
  documentElement?: unknown;
  body?: unknown;
};
type ObserverCtor = new (callback: () => void) => {
  observe: (target: unknown, options: Record<string, unknown>) => void;
  disconnect: () => void;
};

const webDocument = (): MinimalDocument | undefined => {
  try {
    return (globalThis as { document?: MinimalDocument }).document;
  } catch {
    return undefined;
  }
};

/** Web-host DOM check: is a live top layer present? Closed native dialogs are
 * not in the page, so any role dialog/alertdialog/.nsh-modal is a live layer;
 * a popup listbox/menu counts unless it is a specimen inside `canvas-root`. */
export function domLayerOpen(): boolean {
  try {
    const doc = webDocument();
    if (!doc?.querySelector || !doc.querySelectorAll) return false;
    if (doc.querySelector('[role="dialog"], [role="alertdialog"], dialog[open], .nsh-modal')) return true;
    const popups = doc.querySelectorAll('[role="listbox"], [role="menu"]');
    for (let index = 0; index < popups.length; index += 1) {
      if (!popups[index]?.closest?.('[data-testid="canvas-root"]')) return true;
    }
    return false;
  } catch {
    return false;
  }
}

const refresh = () => {
  const next = domLayerOpen();
  if (domOpen !== next) {
    domOpen = next;
    publish();
  }
};

let watchers = 0;
let stopDomWatch: (() => void) | null = null;
let scheduled: number | undefined;

/** Coalesce DOM mutation bursts into one check on the next task. */
const scheduleRefresh = () => {
  if (scheduled !== undefined) return;
  try {
    scheduled = setTimeout(() => {
      scheduled = undefined;
      refresh();
    }, 0);
  } catch {
    refresh();
  }
};

/** Watch the web host's DOM for top-layer changes (dialogs, popups, menus);
 * returns a disposer. A no-op on targets without a DOM (TUI/headless). */
export function watchPreviewLayers(): () => void {
  watchers += 1;
  if (!stopDomWatch) {
    try {
      const doc = webDocument();
      const Observer = (globalThis as { MutationObserver?: ObserverCtor }).MutationObserver;
      const observer = doc && Observer ? new Observer(scheduleRefresh) : null;
      const target = doc?.documentElement ?? doc?.body ?? null;
      if (observer && target) {
        observer.observe(target, { childList: true, subtree: true, attributes: true, attributeFilter: ["role", "class", "open"] });
      }
      doc?.addEventListener?.("focusin", scheduleRefresh, true);
      doc?.addEventListener?.("focusout", scheduleRefresh, true);
      stopDomWatch = () => {
        observer?.disconnect();
        doc?.removeEventListener?.("focusin", scheduleRefresh, true);
        doc?.removeEventListener?.("focusout", scheduleRefresh, true);
      };
    } catch {
      stopDomWatch = () => {};
    }
    refresh();
  }
  let stopped = false;
  return () => {
    if (stopped) return;
    stopped = true;
    watchers -= 1;
    if (watchers === 0 && stopDomWatch) {
      stopDomWatch();
      stopDomWatch = null;
      if (scheduled !== undefined) {
        clearTimeout(scheduled);
        scheduled = undefined;
      }
      if (domOpen) {
        domOpen = false;
        publish();
      }
    }
  };
}

/** Mount the web-layer watcher for the lifetime of the current component. */
export function watchPreviewLayersEffect(): void {
  effect(() => {
    const stop = watchPreviewLayers();
    cleanup(stop);
  });
}
