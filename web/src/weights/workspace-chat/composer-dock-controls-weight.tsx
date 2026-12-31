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
import { effect, Text, View } from "nsh";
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

const touch = () => isMobile();

/** The context readout's own width: the scope-label column role (150 px)
 * holds `1.6k / 128k` beside the percentage and the meter beside `剩余` without
 * wrapping, and still fits the 390 composer beside the model and access
 * controls (44 + 8 + 150 + 8 + 64 = 274 <= 308). A narrow composer (768's
 * 289 px column, whose controls row is 263 px: 44 + 8 + 132 + 8 + 64 = 256)
 * steps down to the account-scope role so the three controls never overflow
 * the shell. */
const CONTEXT_READOUT_WIDTH_PX = column.scopeWide;
const CONTEXT_READOUT_NARROW_PX = column.scope;
const NARROW_COMPOSER_MAX_WIDTH_PX = 320;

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
 * and remaining; an honest `—` when a fact is unknown. Two compact lines so it
 * sits inside the composer's own header row. */
export function ComposerContextReadout() {
  const facts = (): ComposerContextFacts => composerContextFactsOf();
  const controller = createDerivedController(contextMachine, () => composerContextStateOf(facts()));
  const state = (): ComposerContextState => controller.state();
  const meter = () => composerContextMeter(facts());
  const reason = () => contextExplain(facts());
  const aria = () => contextAria(facts());
  return (
    <Tooltip content={aria()}>
      <View
        testID="composer-context"
        accessibilityLabel={aria()}
        accessibilityDescription={state() === "unknown" ? reason() : undefined}
        style={{
          width: composerWidth() > 0 && composerWidth() < NARROW_COMPOSER_MAX_WIDTH_PX ? CONTEXT_READOUT_NARROW_PX : CONTEXT_READOUT_WIDTH_PX,
          flexShrink: 0,
          gap: space.xs,
          justifyContent: "center",
        }}
      >
        <If when={state() === "loading"}>
          <Text
            testID="composer-context-loading"
            style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1 }}
          >
            {t("composer.context.loading")}
          </Text>
        </If>
        <If when={state() === "known"}>
          <View style={{ flexDirection: "row", alignItems: "baseline", justifyContent: "space-between", gap: space.xs }}>
            <Text
              testID="composer-context-value"
              style={{ fontSize: typeScale.sm, color: color.foreground, fontVariant: ["tabular-nums"], numberOfLines: 1 }}
            >
              {`${formatTokens(meter()!.used)} / ${formatTokens(meter()!.window)}`}
            </Text>
            <Text
              testID="composer-context-percent"
              style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: ["tabular-nums"], numberOfLines: 1 }}
            >
              {`${meter()!.percent}%`}
            </Text>
          </View>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
            <View style={{ flex: 1, minWidth: 0, justifyContent: "center" }}>
              <Progress testID="composer-context-meter" value={meter()!.ratio} label={aria()} />
            </View>
            <Text
              testID="composer-context-remaining"
              style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: ["tabular-nums"], numberOfLines: 1 }}
            >
              {t("composer.context.remaining", { tokens: formatTokens(meter()!.remaining) })}
            </Text>
          </View>
        </If>
        <If when={state() === "unknown"}>
          <Text
            testID="composer-context-value"
            style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1 }}
          >
            —
          </Text>
          <Text
            testID="composer-context-unknown"
            style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1 }}
          >
            {reason()}
          </Text>
        </If>
      </View>
    </Tooltip>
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
          label={state() === "saving" ? currentLabel() : t("composer.accessMode.loading")}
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
          label={currentLabel()}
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
            label={currentLabel() || t("composer.accessMode.ask")}
            iconTrailing="chevron-down"
            selected={!!mode() && mode() !== "ask"}
            accessibilityLabel={t("composer.accessMode.triggerA11y", {
              mode: currentLabel() || t("composer.accessMode.ask"),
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
          style={{ width: CONTEXT_READOUT_WIDTH_PX, numberOfLines: 3, fontSize: typeScale.xs, color: color.danger }}
        >
          {errorText()}
        </Text>
      </If>
    </View>
  );
}

/** The dock controls row: model, context capacity and access mode, placed
 * inside the composer dock above the input shell (the single-row narrow
 * `ComposerFooter` geometry stays untouched). */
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
  const wide = () => composerWidth() > 0 && composerWidth() >= column.scope * 3;
  return (
    <View
      testID="composer-dock-controls"
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        flexWrap: "nowrap",
        minHeight: rowHeight.compact,
      }}
    >
      <ComposerModelControl iconOnly={!wide()} />
      <View style={{ flex: 1, minWidth: 0 }} />
      <ComposerContextReadout />
      <View style={{ flexShrink: 0, alignItems: "flex-end" }}>
        <ComposerAccessModeControl />
      </View>
    </View>
  );
}
