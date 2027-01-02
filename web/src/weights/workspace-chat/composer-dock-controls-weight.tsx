// The composer dock's three conversation controls (change
// keel-composer-model-context-access, #745): the session model entry (moved
// out of the top header), the session's context-capacity readout, and the
// per-session access mode (完全访问 / 自动 / 询问).
//
// Each control consumes its pure Weight machine through the domain runtime
// controller; every fact is a real server/store read and a missing fact shows
// an honest face (— / loading / unsupported / readonly), never a made-up
// number. Geometry: one row inside the composer dock (above the input shell,
// never inside the single-row `ComposerFooter`), widths from named column
// tokens, every press target uses the touch floor through `touchTargetStyle`.
import { effect, Text, View, type TextStyle } from "nsh";
import { t } from "nsh/i18n";
import { isMobile } from "./responsive";
import { store } from "../../data/store";
import { can, permissionHint, permissionsLoaded } from "../../data/permissions";
import { errorMessageOf } from "../../data/http";
import { formatTokens } from "../../data/wire";
import {
  Button,
  DropdownMenu,
  MenuItem,
  Progress,
  Tooltip,
  color,
  column,
  corners,
  radius,
  rowHeight,
  space,
  touchTargetStyle,
  typeScale,
  weight,
} from "../../ui/kit";
import {
  machine as contextMachine,
  composerContextMeter,
  composerContextStateOf,
  composerContextUsedTokens,
  type ComposerContextFacts,
  type ComposerContextState,
} from "./composer-context.machine";
import {
  ACCESS_MODE_OPTIONS,
  machine as accessModeMachine,
  composerAccessModeStateOf,
  type ComposerAccessModeFacts,
  type ComposerAccessModeState,
  type SessionAccessMode,
} from "./composer-access-mode.machine";
import {
  composerAccessModeError,
  composerWidth,
  createDerivedController,
} from "./runtime";
import { ComposerModelControl } from "./model-picker-weight";
import { composerDockAccessCompact, composerDockLayout } from "./composer-dock-layout";

const touch = () => isMobile();

/** The context readout's error line width: the scope-label column role holds
 * the access-mode server message without touching the row edge. */
const CONTEXT_ERROR_WIDTH_PX = column.scopeWide;

/** The effective model of the open session: the session's own selection else
 * the tenant default, resolved against the registry views. */
const effectiveModel = () => {
  const selection = store.sessionSelection() ?? store.tenantSelection();
  if (!selection) return undefined;
  return store.models().find(
    (model) =>
      model.modelId === selection.modelId &&
      (!selection.providerId || model.providerId === selection.providerId),
  );
};

const contextWindowOf = (): number | undefined => {
  const window = effectiveModel()?.properties?.contextWindow;
  return typeof window === "number" && Number.isFinite(window) && window > 0 ? window : undefined;
};

/** The context readout's honest facts: real usage (the run summary's
 * context.tokens, else a completed answer's usage tokens) joined to the
 * effective model's declared contextWindow. Loading while the registry or the
 * session snapshot has not answered. */
export function composerContextFactsOf(): ComposerContextFacts {
  // No registry read will ever land when the account lacks model.read or no
  // transport is installed (a projections-only harness): showing "loading"
  // forever is a lie; the honest face is the unknown window.
  const registryPending =
    !store.registryLoaded() &&
    !store.modelsError() &&
    !(permissionsLoaded() && !can("model.read")) &&
    store.hasLiveTransport();
  const loading =
    registryPending ||
    (!store.conversation() && store.connection().status === "connecting");
  return {
    usedTokens: composerContextUsedTokens(store.conversation()),
    contextWindow: contextWindowOf(),
    loading,
  };
}

const contextExplain = (facts: ComposerContextFacts): string => {
  const hasUsed = typeof facts.usedTokens === "number" && facts.usedTokens > 0;
  const hasWindow = typeof facts.contextWindow === "number" && facts.contextWindow > 0;
  if (!hasUsed && !hasWindow) return t("composer.context.unknownBoth");
  if (!hasUsed) return t("composer.context.unknownUsed");
  return t("composer.context.unknownWindow");
};

const contextAria = (facts: ComposerContextFacts): string => {
  const meter = composerContextMeter(facts);
  if (!meter) return `${t("composer.context.label")}：${contextExplain(facts)}`;
  return t("composer.context.a11y", {
    used: formatTokens(meter.used),
    window: formatTokens(meter.window),
    remaining: formatTokens(meter.remaining),
    percent: String(meter.percent),
  });
};

/** The context-capacity readout: used / window, percent, a kit Progress meter
 * and remaining; an honest `—` when a fact is unknown. `layout="stacked"` is
 * the narrow dock band (two compact lines, value + percent on the first and
 * meter + remaining on the second); `layout="inline"` is one usage line —
 * value, a flexible meter, percent and remaining adjacent — so the dock row
 * never splits its facts across unrelated lines (issue #775). Sized by the
 * dock tier: the free band between the model control and the access mode. */
export function ComposerContextReadout(props: { layout?: "stacked" | "inline"; width?: "fill" | number } = {}) {
  const facts = (): ComposerContextFacts => composerContextFactsOf();
  const controller = createDerivedController(contextMachine, () => composerContextStateOf(facts()));
  const state = (): ComposerContextState => controller.state();
  const meter = () => composerContextMeter(facts());
  const reason = () => contextExplain(facts());
  const aria = () => contextAria(facts());
  const stacked = () => (props.layout ?? composerDockLayout(composerWidth()).contextLayout) === "stacked";
  const width = () => props.width ?? composerDockLayout(composerWidth()).contextWidth;
  // The dock row always gives the block the free band between the model
  // control and the access mode (`fill`); a caller may still pin a fixed
  // width for a harness. The inline line's meter is `flex:1` inside this box.
  const blockStyle = () =>
    width() === "fill"
      ? { flex: 1, minWidth: 0 }
      : { width: width() as number, flexShrink: 0 };
  const valueText = () => `${formatTokens(meter()!.used)} / ${formatTokens(meter()!.window)}`;
  const percentText = () => `${meter()!.percent}%`;
  const remainingText = () => t("composer.context.remaining", { tokens: formatTokens(meter()!.remaining) });
  const valueStyle = (): TextStyle => ({ fontSize: typeScale.sm, color: color.foreground, fontVariant: ["tabular-nums"], numberOfLines: 1 });
  const mutedStyle = (): TextStyle => ({ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: ["tabular-nums"], numberOfLines: 1 });
  return (
    // The layout box is the outer View, not the Tooltip wrapper: a row's flex
    // child is its direct child, and Tooltip renders its own wrapper Views, so
    // a `flex:1` on the inner View would never grow (issue #775 geometry).
    <View
      testID="composer-context"
      accessibilityLabel={aria()}
      accessibilityDescription={state() === "unknown" ? reason() : undefined}
      style={{ ...blockStyle(), justifyContent: "center" }}
    >
      <Tooltip content={aria()}>
        <View style={{ gap: space.xs, justifyContent: "center" }}>
          <If when={state() === "loading"}>
            <Text
              testID="composer-context-loading"
              style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1 }}
            >
              {t("composer.context.loading")}
            </Text>
          </If>
          <If when={state() === "known"}>
            <If when={stacked()}>
              <View style={{ flexDirection: "row", alignItems: "baseline", justifyContent: "space-between", gap: space.xs }}>
                <Text testID="composer-context-value" style={valueStyle()}>{valueText()}</Text>
                <Text testID="composer-context-percent" style={mutedStyle()}>{percentText()}</Text>
              </View>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
                <View style={{ flex: 1, minWidth: 0, justifyContent: "center" }}>
                  <Progress testID="composer-context-meter" value={meter()!.ratio} label={aria()} />
                </View>
                <Text testID="composer-context-remaining" style={mutedStyle()}>{remainingText()}</Text>
              </View>
            </If>
            <If when={!stacked()}>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                <Text testID="composer-context-value" style={valueStyle()}>{valueText()}</Text>
                <View style={{ flex: 1, minWidth: 0, justifyContent: "center" }}>
                  <Progress testID="composer-context-meter" value={meter()!.ratio} label={aria()} />
                </View>
                <Text testID="composer-context-percent" style={mutedStyle()}>{percentText()}</Text>
                <Text testID="composer-context-remaining" style={mutedStyle()}>{remainingText()}</Text>
              </View>
            </If>
          </If>
          <If when={state() === "unknown"}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
              <Text
                testID="composer-context-value"
                style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1 }}
              >
                —
              </Text>
              <Text
                testID="composer-context-unknown"
                style={{ flexShrink: 1, minWidth: 0, fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1 }}
              >
                {reason()}
              </Text>
            </View>
          </If>
        </View>
      </Tooltip>
    </View>
  );
}

const accessModeLabelOf = (mode: SessionAccessMode): string => {
  switch (mode) {
    case "full":
      return t("composer.accessMode.full");
    case "auto":
      return t("composer.accessMode.auto");
    default:
      return t("composer.accessMode.ask");
  }
};

const accessModeHintOf = (mode: SessionAccessMode): string => {
  switch (mode) {
    case "full":
      return t("composer.accessMode.fullHint");
    case "auto":
      return t("composer.accessMode.autoHint");
    default:
      return t("composer.accessMode.askHint");
  }
};

/** The trigger's VISIBLE label: the full words on every tier except a narrow
 * composer under the compact threshold, where "Full access" would squeeze the
 * context readout out of the row (issue #781). zh-CN's short form is
 * byte-identical to its full form (完全访问), so only the dense en label
 * visibly shortens ("Full"). The accessible name (`accessModeLabelOf`) and the
 * menu rows always carry the full words, so the short face never loses
 * meaning. */
const accessModeVisibleLabelOf = (mode: SessionAccessMode, compact: boolean): string => {
  switch (mode) {
    case "full":
      return compact ? t("composer.accessMode.fullShort") : t("composer.accessMode.full");
    case "auto":
      return t("composer.accessMode.auto");
    default:
      return t("composer.accessMode.ask");
  }
};

/** The access-mode control's honest facts (change #745): the server-persisted
 * mode read with the open session, the write in flight, the last refusal. */
export function composerAccessModeFactsOf(): ComposerAccessModeFacts {
  const loaded = store.sessionAccessModeLoaded();
  const mode = store.sessionAccessMode();
  const loadError = store.sessionAccessModeLoadError();
  return {
    mode,
    loading: !loaded,
    // Only a read that answered WITHOUT the field is unsupported; a failed read
    // is an honest error with retry, never "this deployment does not support".
    unsupported: loaded && !mode && !loadError,
    readOnly: permissionsLoaded() && !can("session.write"),
    saving: store.sessionAccessModeSaving(),
    error: composerAccessModeError(),
    loadError,
  };
}

/** The per-session access mode control: 完全访问 / 自动 / 询问. Reads the
 * server's persisted mode and writes `PATCH /v1/sessions/{id}/access-mode`;
 * a failed write keeps the previous value and shows the server's message. */
export function ComposerAccessModeControl() {
  const facts = (): ComposerAccessModeFacts => composerAccessModeFactsOf();
  const save = (mode: SessionAccessMode) => {
    composerAccessModeError.set(undefined);
    void store.setSessionAccessMode(mode).then(
      () => {
        composerAccessModeError.set(undefined);
      },
      (error) => {
        composerAccessModeError.set(errorMessageOf(error));
      },
    );
  };
  const retryLoad = () => {
    composerAccessModeError.set(undefined);
    void store.refreshPendingInputs();
  };
  const controller = createDerivedController<ComposerAccessModeState, Parameters<typeof accessModeMachine.transition>[1]>(
    accessModeMachine,
    () => composerAccessModeStateOf(facts()),
    {
      "save-access-mode": (effect) => save(effect.detail as SessionAccessMode),
      "retry-load": () => retryLoad(),
    },
  );
  const state = (): ComposerAccessModeState => controller.state();
  const mode = () => store.sessionAccessMode();
  const currentLabel = () => (mode() ? accessModeLabelOf(mode()!) : "");
  // The composer's measured width decides the compact visible label, the same
  // pure threshold the dock tier reads (composer-dock-layout.ts).
  const compact = () => composerDockAccessCompact(composerWidth());
  const visibleLabel = (): string => (mode() ? accessModeVisibleLabelOf(mode()!, compact()) : "");
  const shownLabel = (): string => visibleLabel() || accessModeVisibleLabelOf("ask", compact());
  const choose = (next: SessionAccessMode) => {
    if (state() !== "editable" && state() !== "error") return;
    controller.dispatch({ type: "select", mode: next });
  };
  const errorText = () => composerAccessModeError() ?? store.sessionAccessModeLoadError() ?? undefined;
  const isLoadError = () => !composerAccessModeError() && !!store.sessionAccessModeLoadError();
  // A refusal belongs to the session it happened on: opening or closing a
  // session clears the stale error (change keel-composer-model-context-access,
  // #745 P3).
  let lastAccessErrorSession: string | null = store.activeId();
  effect(() => {
    const active = store.activeId();
    if (active === lastAccessErrorSession) return;
    lastAccessErrorSession = active;
    composerAccessModeError.set(undefined);
  });
  const faces = () => {
    if (state() === "loading" || state() === "saving") {
      return (
        <Button
          testID="composer-access-mode"
          variant="ghost"
          size="sm"
          label={state() === "saving" ? shownLabel() : t("composer.accessMode.loading")}
          loading={state() === "saving"}
          disabled
          accessibilityLabel={t("composer.accessMode.loading")}
          style={touchTargetStyle(touch())}
        />
      );
    }
    if (state() === "readonly") {
      return (
        <Button
          testID="composer-access-mode"
          variant="ghost"
          size="sm"
          label={shownLabel()}
          disabled
          accessibilityLabel={t("composer.accessMode.readOnlyA11y", { mode: currentLabel() })}
          tooltip={permissionHint("session.write")}
          style={touchTargetStyle(touch())}
        />
      );
    }
    if (state() === "unsupported") {
      return (
        <Button
          testID="composer-access-mode"
          variant="ghost"
          size="sm"
          label={t("composer.accessMode.unsupportedShort")}
          disabled
          accessibilityLabel={t("composer.accessMode.unsupported")}
          tooltip={t("composer.accessMode.unsupported")}
          style={touchTargetStyle(touch())}
        />
      );
    }
    if (state() === "error" && isLoadError()) {
      return (
        <Button
          testID="composer-access-mode"
          variant="ghost"
          size="sm"
          icon="refresh"
          label={t("composer.accessMode.retry")}
          accessibilityLabel={t("composer.accessMode.loadFailed")}
          tooltip={errorText() || t("composer.accessMode.loadFailed")}
          onPress={() => controller.dispatch({ type: "retry" })}
          style={touchTargetStyle(touch())}
        />
      );
    }
    return (
      <DropdownMenu
        testID="composer-access-mode-menu"
        accessibilityLabel={t("composer.accessMode.label")}
        placement="top"
        align="end"
        trigger={
          <Button
            testID="composer-access-mode"
            variant="ghost"
            size="sm"
            label={shownLabel()}
            iconTrailing="chevron-down"
            selected={!!mode() && mode() !== "ask"}
            accessibilityLabel={t("composer.accessMode.triggerA11y", {
              mode: currentLabel() || accessModeLabelOf("ask"),
            })}
            tooltip={mode() ? accessModeHintOf(mode()!) : undefined}
            style={touchTargetStyle(touch())}
          />
        }
      >
        <>
          {ACCESS_MODE_OPTIONS.map((option) => (
            <MenuItem
              testID={`composer-access-mode-${option}`}
              role="menuitemradio"
              accessibilityLabel={accessModeLabelOf(option)}
              accessibilityDescription={accessModeHintOf(option)}
              checked={mode() === option}
              onSelect={() => choose(option)}
              style={{
                flexDirection: "column",
                alignItems: "stretch",
                gap: space.xxs,
                paddingVertical: space.xs,
                paddingHorizontal: space.md,
                borderRadius: radius.sm,
                ...corners(),
              }}
            >
              <>
                <Text
                  style={{
                    fontSize: typeScale.caption,
                    color: color.popoverForeground,
                    fontWeight: mode() === option ? weight.semibold : weight.medium,
                  }}
                >
                  {accessModeLabelOf(option)}
                </Text>
                <Text
                  style={{
                    fontSize: typeScale.xs,
                    color: color.mutedForeground,
                    numberOfLines: 2,
                  }}
                >
                  {accessModeHintOf(option)}
                </Text>
              </>
            </MenuItem>
          ))}
        </>
      </DropdownMenu>
    );
  };
  return (
    <View testID="composer-access-mode-control" style={{ alignItems: "flex-start", flexShrink: 0 }}>
      {faces()}
      <If when={!!errorText()}>
        <Text
          testID="composer-access-mode-error"
          style={{ width: CONTEXT_ERROR_WIDTH_PX, numberOfLines: 3, fontSize: typeScale.xs, color: color.danger }}
        >
          {errorText()}
        </Text>
      </If>
    </View>
  );
}

/** The dock controls row: model, context capacity and access mode, placed
 * inside the composer dock above the input shell (the single-row narrow
 * `ComposerFooter` geometry stays untouched). The row adapts to the composer's
 * measured width in three tiers (composer-dock-layout.ts, issue #775):
 *
 *   · narrow: one compact row, icon-only model, the context block filling the
 *     middle as a stacked two-line readout, access mode at the end; under a
 *     300 px composer the access control shows its compact visible label
 *     (`composer.accessMode.fullShort`: en "Full", zh-CN "完全访问"), keeping
 *     the readout clear of the button;
 *   · mid: two rows — model + access mode on the first (space-between; the
 *     model yields width first), the inline usage line filling the second;
 *   · wide: one balanced row — model at the start, the inline usage line
 *     filling the middle (its meter absorbs the free width), access mode at
 *     the end.
 *
 * No tier keeps the old `flex:1` spacer between the model and the context
 * block: that spacer was what opened the huge empty gap at mid widths and
 * pushed the three controls into unrelated corners. */
export function ComposerDockControls() {
  // The registry answers the effective model's declared contextWindow; load it
  // on the first open session (the picker shares the same read). The load is
  // shared through store.loadRegistry()'s in-flight dedupe and skipped when it
  // cannot land: no live transport (a projections-only harness such as the
  // preview canvas) or the account holds no model.read (the route would 403).
  effect(() => {
    if (!store.activeId()) return;
    if (store.registryLoaded() || store.modelsError()) return;
    if (permissionsLoaded() && !can("model.read")) return;
    if (!store.hasLiveTransport()) return;
    void store.loadRegistry();
  });
  const layout = () => composerDockLayout(composerWidth());
  const narrow = () => layout().tier === "narrow";
  const mid = () => layout().tier === "mid";
  return (
    <View
      testID="composer-dock-controls"
      style={{
        flexDirection: "column",
        alignItems: "stretch",
        gap: narrow() ? 0 : space.sm,
        minHeight: rowHeight.compact,
      }}
    >
      <If when={narrow()}>
        <View
          testID="composer-dock-row"
          style={{ alignSelf: "stretch", flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: rowHeight.compact }}
        >
          <View style={{ flexShrink: 0 }}>
            <ComposerModelControl iconOnly={true} />
          </View>
          <ComposerContextReadout layout="stacked" width="fill" />
          <View style={{ flexShrink: 0, alignItems: "flex-end" }}>
            <ComposerAccessModeControl />
          </View>
        </View>
      </If>
      <If when={mid()}>
        <View
          testID="composer-dock-row"
          style={{ flexDirection: "column", gap: space.sm }}
        >
          <View
            testID="composer-dock-row-top"
            style={{ alignSelf: "stretch", flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: space.md, minHeight: rowHeight.compact }}
          >
            {/* The access control keeps its room (`flexShrink: 0`); the model
                entry yields first on a tight mid row instead of pushing the
                access button past the dock edge (issue #781). */}
            <View style={{ flexShrink: 1, minWidth: 0 }}>
              <ComposerModelControl iconOnly={false} />
            </View>
            <View style={{ flexShrink: 0, alignItems: "flex-end" }}>
              <ComposerAccessModeControl />
            </View>
          </View>
          <ComposerContextReadout layout="inline" width="fill" />
        </View>
      </If>
      <If when={!narrow() && !mid()}>
        <View
          testID="composer-dock-row"
          style={{ alignSelf: "stretch", flexDirection: "row", alignItems: "center", gap: space.md, minHeight: rowHeight.compact }}
        >
          <View style={{ flexShrink: 1, minWidth: 0 }}>
            <ComposerModelControl iconOnly={false} />
          </View>
          <ComposerContextReadout layout="inline" width="fill" />
          <View style={{ flexShrink: 0, alignItems: "flex-end" }}>
            <ComposerAccessModeControl />
          </View>
        </View>
      </If>
    </View>
  );
}
