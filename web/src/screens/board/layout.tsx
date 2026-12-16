import { Button, rowHeight, space, touchTarget } from "../../ui/kit";
import { effect, signal, Storage, View, type ViewRef } from "nsh";
import { t } from "nsh/i18n";
import { isMobile, touchStyle } from "../books/common";

type PanelKey = "context";
const PREFERENCE_KEY = "keel.board.layout.v1";

/** The stored preference, parsed defensively: only a real `context` boolean
 * counts. A malformed, partial or future value falls back to the work-first
 * default instead of entering the UI state. */
export function parseBoardLayoutPreference(raw: string | null): Record<PanelKey, boolean> {
  if (raw === null) return { context: false };
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)) {
      const context = (parsed as { context?: unknown }).context;
      if (typeof context === "boolean") return { context };
    }
  } catch {
    // Malformed JSON is a bad preference, not a crash.
  }
  return { context: false };
}

/** The disclosure's aria-controls mapping: the controlled region is named
 * while expanded and absent while collapsed. `ViewProps.accessibilityControls`
 * is the real ARIA `aria-controls` wiring on the native View; the test API's
 * `AccessibilityNode` does not expose the relation yet, so the mapping is
 * exported and pinned by the board layout test instead. */
export function boardContextControls(expanded: boolean, content: ViewRef | null): ViewRef | null {
  return expanded ? content : null;
}

// The device store (`nsh/storage`; localStorage on the web) is async, so the
// first paint keeps the work-first default and a stored `true` expands the
// panel once the read lands. The write waits for that read, so an initial
// render cannot clobber a stored preference before it is restored.
export function BoardContextDisclosure(props: { children: unknown }) {
  // Per mounted disclosure, not module-level: a new app (or a route that
  // remounts the board header) restores from its own device store and cannot
  // inherit a previous test's or window's in-memory toggle.
  const contextExpanded = signal(false);
  const contentRef = signal<ViewRef | null>(null);
  let preferenceRead = false;
  let preferenceTouched = false;

  const writePanelState = (state: Record<PanelKey, boolean>): void => {
    void Storage.setItem(PREFERENCE_KEY, JSON.stringify(state)).catch(() => {
      // A blocked storage backend must not block board work.
    });
  };

  void Storage.getItem(PREFERENCE_KEY)
    .then((raw) => {
      preferenceRead = true;
      if (!preferenceTouched) {
        const next = parseBoardLayoutPreference(raw).context;
        if (next !== contextExpanded()) contextExpanded.set(next);
      } else {
        writePanelState({ context: contextExpanded() });
      }
    })
    .catch(() => {
      preferenceRead = true;
      if (preferenceTouched) writePanelState({ context: contextExpanded() });
    });

  effect(() => {
    const state = { context: contextExpanded() };
    if (!preferenceRead || !preferenceTouched) return;
    writePanelState(state);
  });

  const expanded = () => contextExpanded();
  const toggle = () => {
    preferenceTouched = true;
    contextExpanded.set(!expanded());
  };
  return (
    <View testID="board-context-panel" style={{ flexDirection: "column", gap: space.xs }}>
      {/* The disclosure's expanded state and its controlled region are exposed
          on the wrapper (shadcn's aria-expanded / aria-controls), while the
          press stays on the native kit button below — the kit's
          CollapsibleTrigger pattern. */}
      <View
        testID="board-context-disclosure"
        accessibilityLabel={t(expanded() ? "board.layout.collapseContext" : "board.layout.expandContext")}
        accessibilityState={{ expanded: expanded() }}
        accessibilityControls={boardContextControls(expanded(), contentRef())}
        style={{ flexDirection: "column" }}
      >
        <Button
          testID="board-context-toggle"
          variant="ghost"
          size="field"
          icon={expanded() ? "chevron-up" : "chevron-down"}
          label={t("board.layout.context")}
          accessibilityLabel={t(expanded() ? "board.layout.collapseContext" : "board.layout.expandContext")}
          onPress={toggle}
          style={[{ justifyContent: "flex-start", height: isMobile() ? touchTarget : rowHeight.line }, touchStyle()]}
        />
      </View>
      <If when={expanded()}>
        <View
          testID="board-context-content"
          ref={(node) => {
            if (contentRef() !== node) contentRef.set(node);
          }}
        >
          {props.children as never}
        </View>
      </If>
    </View>
  );
}
