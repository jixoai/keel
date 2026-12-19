// The session's model picker: a chip in the conversation header showing the
// session's own selection (distinct from the tenant default) and the kit's
// Dialog that picks it from /v1/models. The choice is an input fact — it rides
// every subsequent input and never writes the tenant document: the settings
// page stays the document's only writer, and the tenant default is shown here
// read-only.
//
// One press on the chip opens the Dialog itself — there is no popover layer in
// between. Every piece is a kit component (Button / Dialog / Badge / RadioGroup
// / ScrollArea / Separator) and every size a token: no hand-drawn pill, no
// scrim, no z-index and no breakpoint in this file.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { isMobile } from "./books/common";
import type { ModelSelection, ModelView } from "../data/contract";
import { isFree, outputPriceSummary, priceSummary } from "../data/model-catalog";
import { store } from "../data/store";
import {
  checkSurfaceSwitch,
  resolveSelectionSurface,
  resolveSurface,
  surfaceFact,
} from "../surfaces/registry";
import {
  displayNameOf,
  modelFacts,
  providerDisplayName,
  reasoningLabel,
  selectionDisplay,
  selectionLabel,
} from "../data/wire";
import { Icon } from "../ui/icons";
import { ProviderLogo } from "../ui/provider-logo";
import {
  Badge,
  Button,
  Card,
  CardContent,
  Dialog,
  IconButton,
  RadioGroup,
  ScrollArea,
  Separator,
  Spinner,
  alpha,
  color,
  font,
  iconSize,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
  corners,
  overlay,
  touchTargetStyle,
} from "../ui/kit";

export const pickerOpen = signal(false);

/** The registry note's raw-detail disclosure: closed by default, and closed
 * again on every open, so the next picker always starts quiet. */
const errorDetailOpen = signal(false);

export const openModelPicker = () => {
  // Every open starts from the quiet state: the registry note's technical
  // detail is a disclosure, never the default face of the dialog.
  errorDetailOpen.set(false);
  pickerOpen.set(true);
  // The options come from the resolved registry; load it if this is the first
  // look (the settings page shares the same load).
  void store.loadRegistry();
  if (!store.settings()) void store.loadModelsSettings();
};

/** The level a model is picked with: the choice already naming this model,
 * else the tenant default's, else 高, else the most capable declared value. */
export function defaultReasoningFor(model: ModelView, current: ModelSelection | null): string | undefined {
  const levels = model.options?.reasoningLevel?.values ?? [];
  if (!levels.length) return undefined;
  const matches = (selection: ModelSelection | null) =>
    !!selection &&
    selection.modelId === model.modelId &&
    (!selection.providerId || selection.providerId === model.providerId) &&
    !!selection.reasoningLevel &&
    levels.includes(selection.reasoningLevel);
  if (matches(current)) return current?.reasoningLevel;
  const tenant = store.tenantSelection();
  if (matches(tenant)) return tenant?.reasoningLevel;
  if (levels.includes("high")) return "high";
  return levels[levels.length - 1];
}

/** A model whose surface differs from the open session's: applying it starts a
 * new session, it never replaces the open one's history. */
const pendingSwitch = signal<{ model: ModelView; level?: string; reason: string } | null>(null);

const providerOf = (model: ModelView) =>
  store.providers().find((provider) => provider.providerId === model.providerId) ?? null;

const selectModel = (model: ModelView, reasoningLevel?: string) => {
  const current = store.sessionSelection() ?? store.tenantSelection();
  const currentKind = resolveSelectionSurface(current, store.models(), store.providers()).kind;
  const nextKind = resolveSurface(model, providerOf(model)).kind;
  const level = reasoningLevel ?? defaultReasoningFor(model, current);
  if (current && currentKind !== nextKind) {
    pendingSwitch.set({
      model,
      ...(level ? { level } : {}),
      reason: checkSurfaceSwitch(currentKind, nextKind).reason ?? t("modelPicker.switchConfirm.requiresNew"),
    });
    return;
  }
  pendingSwitch.set(null);
  const next: ModelSelection = { providerId: model.providerId, modelId: model.modelId };
  if (level) next.reasoningLevel = level;
  store.setSessionSelection(next);
};

const confirmSurfaceSwitch = async () => {
  const pending = pendingSwitch();
  if (!pending) return;
  pendingSwitch.set(null);
  // A surface switch starts a new Session under the same Bot as the open one:
  // the Session is bot-owned, and the roster is the place that chooses a Bot.
  // (There is no header "新建" any more; this is the one non-roster create.)
  const current = store.sessions().find((row) => row.sessionId === store.activeId());
  const id = await store.createSession(current?.bot?.id);
  if (!id) return;
  const next: ModelSelection = { providerId: pending.model.providerId, modelId: pending.model.modelId };
  if (pending.level) next.reasoningLevel = pending.level;
  store.setSessionSelection(next);
  pickerOpen.set(false);
};

/** One model's declared levels as radio options (低 / 高 …). */
const levelOptions = (levels: string[]) => levels.map((level) => ({ value: level, label: reasoningLabel(level) }));

/** The header chip: the model this session's next input runs on — the
 * session's own choice, else the tenant default. The visible label is the
 * model's readable name (`selectionDisplay`); the wire identity
 * (`selectionLabel`) lives in the tooltip. A kit Button — one press opens the
 * picker Dialog directly; `iconOnly` is the narrow column's form (the header
 * pays title room with it, and the accessibility label carries the name). */
export function SessionModelChip(props: { iconOnly?: boolean } = {}) {
  const session = () => store.sessionSelection();
  const tenant = () => store.tenantSelection();
  const effective = () => session() ?? tenant();
  const label = () => selectionDisplay(effective()) || t("modelPicker.chip.empty");
  const detail = () => selectionLabel(effective());
  return (
    <If
      when={!props.iconOnly}
      else={
        <IconButton
          testID="session-model-chip"
          variant="outline"
          icon="brain"
          label={t("modelPicker.chip.a11y", { name: label() })}
          style={touchTargetStyle(true)}
          onPress={() => openModelPicker()}
        />
      }
    >
      <Button
        testID="session-model-chip"
        variant="outline"
        size="sm"
        icon="brain"
        iconTrailing="chevron-down"
        label={label()}
        selected={!!session()}
        accessibilityLabel={t("modelPicker.chip.a11y", { name: label() })}
        tooltip={detail() || undefined}
        onPress={() => openModelPicker()}
      />
    </If>
  );
}

/** The running model as a quiet header line at the single column, where the
 * chip is icon-only: the model name must not depend on a tooltip. At the wide
 * column the chip's text carries the same fact, so this renders nothing. */
export function SessionModelFacts(props: { compact?: boolean }) {
  const visible = () => props.compact === true && !!store.activeId();
  const line = () => selectionDisplay(store.sessionSelection() ?? store.tenantSelection()) || t("modelPicker.notSet");
  // The text is the entry, not a caption: on a phone the chip beside it is an
  // icon with no word, so the model's own name carries the affordance (a
  // chevron and a clear tap target) instead of leaving a brain glyph to guess.
  return (
    <If when={visible()}>
      <Button
        testID="workspace-header-model-facts"
        variant="ghost"
        size="sm"
        iconTrailing="chevron-down"
        accessibilityLabel={t("modelPicker.entryA11y", { name: line() })}
        style={{ alignSelf: "flex-start", maxWidth: "100%", paddingHorizontal: space.xs }}
        onPress={() => openModelPicker()}
      >
        <Text
          style={{
            flexShrink: 1,
            minWidth: 0,
            numberOfLines: 1,
            textOverflow: "ellipsis",
            fontSize: typeScale.xs,
            lineHeight: Math.round(typeScale.xs * lineHeight.normal),
            color: color.mutedForeground,
          }}
        >
          {line()}
        </Text>
      </Button>
    </If>
  );
}

function PickerModelRow(props: { model: () => ModelView }) {
  /** The model the open session actually runs on: the session's own choice,
   * else the tenant default. The row must highlight what is in force, not only
   * an explicit session choice, or the first screen shows no selected row. */
  const effective = () => store.sessionSelection() ?? store.tenantSelection();
  const isCurrent = () => {
    const current = effective();
    return !!current && current.modelId === props.model().modelId && current.providerId === props.model().providerId;
  };
  /** The same model, but as the session's explicit pick (the reset returns it
   * to the tenant default). */
  const isSessionChoice = () => {
    const current = store.sessionSelection();
    return !!current && current.modelId === props.model().modelId && current.providerId === props.model().providerId;
  };
  const levels = () => props.model().options?.reasoningLevel?.values ?? [];
  const level = () => (isCurrent() ? store.sessionSelection()?.reasoningLevel : undefined);
  return (
    <View
      testID={`picker-model-row-${props.model().providerId}-${props.model().modelId}`}
      style={{
        gap: space.xs,
        padding: space.sm,
        borderRadius: radius.lg, ...corners(),
        borderWidth: 1,
        // The current row reads at a glance: a full-strength accent edge over a
        // tinted face, plus the state badge below (brand is the theme's accent,
        // so this stays one visual language in both appearances).
        borderColor: isCurrent() ? alpha(color.brand, 0.7) : color.border,
        backgroundColor: isCurrent() ? color.brandTint : undefined,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <ProviderLogo
          providerId={props.model().providerId}
          size="sm"
          testID={`picker-model-logo-${props.model().providerId}-${props.model().modelId}`}
        />
          <Button
            variant="ghost"
            size="sm"
            label={displayNameOf(props.model().modelId)}
            accessibilityLabel={t("modelPicker.row.a11y", { name: displayNameOf(props.model().modelId) })}
            tooltip={`${props.model().providerId}/${props.model().modelId}`}
            selected={isCurrent()}
            style={touchTargetStyle(isMobile())}
            onPress={() => selectModel(props.model())}
          />
        <If when={isCurrent()}>
          <Badge
            testID="picker-current-badge"
            variant={isSessionChoice() ? "default" : "secondary"}
            label={isSessionChoice() ? t("modelPicker.row.current") : t("modelPicker.row.tenantDefault")}
          />
        </If>
      </View>
      <Text style={{ fontSize: typeScale.xs, lineHeight: Math.round(typeScale.xs * lineHeight.normal), color: color.mutedForeground }}>
        {`${modelFacts(props.model())} · ${surfaceFact(props.model(), providerOf(props.model()))}`}
      </Text>
      {/* The comparables: context / max output and the price summary, with
          the free marker as a badge (the fact a cheaper row is free, not
          merely zero). */}
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text
          testID={`picker-model-facts-${props.model().providerId}-${props.model().modelId}`}
          style={{
            flexShrink: 1,
            minWidth: 0,
            fontSize: typeScale.xs,
            lineHeight: Math.round(typeScale.xs * lineHeight.normal),
            color: color.mutedForeground,
          }}
        >
          {outputPriceSummary(props.model())}
        </Text>
        <If when={isFree(props.model().pricing)}>
          <Badge variant="success" label={t("modelPicker.row.free")} />
        </If>
      </View>
      <If when={levels().length > 0}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <Text style={{ fontSize: typeScale.xs, fontWeight: weight.medium, color: color.mutedForeground }}>
            {t("modelPicker.row.reasoning")}
          </Text>
          <RadioGroup
            orientation="horizontal"
            options={levelOptions(levels())}
            value={level()}
            onChange={(value) => selectModel(props.model(), value)}
            accessibilityLabel={t("modelPicker.row.reasoningA11y", { name: displayNameOf(props.model().modelId) })}
            optionStyle={touchTargetStyle(isMobile())}
          />
        </View>
      </If>
    </View>
  );
}

/** The transport's reason, made fit to show: a loopback host:port is an
 * implementation detail of the server, never a fact the reader needs (and a
 * private address is not something this surface may print). */
function redactEndpoint(reason: string): string {
  return reason
    .replace(/\b(?:localhost|127(?:\.\d{1,3}){3}|0\.0\.0\.0|\[::1\])(?::\d+)?\b/gi, t("modelPicker.endpoint.local"))
    .replace(/\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b/g, t("modelPicker.endpoint.address"))
    .replace(/\bdial tcp\b/gi, t("modelPicker.endpoint.dial"))
    .replace(/connect:\s*connection refused/gi, t("modelPicker.endpoint.refused"));
}

function PickerGroups() {
  const registryError = () => store.modelsError() ?? store.providersError() ?? "";
  const notWired = () => registryError().includes("not wired");
  const selectableCount = () => store.models().filter((model) => model.selectable !== false).length;
  /** One state wins: when usable rows are listed, the note is gone — a banner
   * saying "not connected" over selectable models would contradict the screen.
   * The note only explains an empty list. */
  const registryNote = () => !!registryError() && selectableCount() === 0;
  const groups = () => {
    const map = new Map<string, ModelView[]>();
    for (const model of store.models()) {
      if (model.selectable === false) continue;
      const list = map.get(model.providerId) ?? [];
      list.push(model);
      map.set(model.providerId, list);
    }
    return [...map.entries()].map(([providerId, models]) => {
      const provider = store.providers().find((row) => row.providerId === providerId) ?? { providerId };
      const name = providerDisplayName(provider);
      return {
        providerId,
        name,
        models,
        // "S2API s2api" says the same thing twice: the wire id is a detail
        // line, shown only when the readable name actually differs from it.
        showId: name.replace(/\s+/g, "").toLowerCase() !== providerId.replace(/[-_]/g, "").toLowerCase(),
      };
    });
  };
  return (
    <View style={{ gap: space.md }}>
      {/* A registry note is a block, not a stray line: its own face, an icon,
          and a body that wraps inside the width it is given — the same shape
          the conversation's offline banner uses. The transport's own words sit
          behind the disclosure, with private endpoints redacted. */}
      <If when={registryNote()}>
        <Card
          testID="model-registry-note"
          accessibilityLabel={
            notWired() ? t("modelPicker.registry.notWiredTitle") : t("modelPicker.registry.unavailableTitle")
          }
          size="sm"
          style={{
            flexDirection: "row",
            alignItems: "flex-start",
            gap: space.md,
            backgroundColor: color.warningTint,
            borderColor: alpha(color.warning, 0.32),
          }}
        >
          <Icon name="alert" size={iconSize.sm} tint={color.warning} />
          <View style={{ flex: 1, gap: space.xxs }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.warning }}>
              {notWired() ? t("modelPicker.registry.notWiredTitle") : t("modelPicker.registry.unavailableTitle")}
            </Text>
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.foreground,
                userSelect: "text",
              }}
            >
              {notWired()
                ? t("modelPicker.registry.notWiredBody")
                : t("modelPicker.registry.unavailableBody")}
            </Text>
            <Button
              variant="ghost"
              size="sm"
              label={errorDetailOpen() ? t("modelPicker.registry.detailsClose") : t("modelPicker.registry.details")}
              accessibilityLabel={
                errorDetailOpen() ? t("modelPicker.registry.detailsClose") : t("modelPicker.registry.detailsA11y")
              }
              style={{ alignSelf: "flex-start" }}
              onPress={() => errorDetailOpen.set(!errorDetailOpen())}
            />
            <If when={errorDetailOpen()}>
              <Text
                style={{
                  fontFamily: font.mono,
                  fontSize: typeScale.xs,
                  lineHeight: Math.round(typeScale.xs * lineHeight.normal),
                  color: color.mutedForeground,
                  userSelect: "text",
                }}
              >
                {redactEndpoint(registryError())}
              </Text>
            </If>
          </View>
        </Card>
      </If>
      <If when={!store.registryLoaded() && !registryError()}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.sm }}>
          <Spinner size={iconSize.sm} tint={color.brand} />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("modelPicker.loading")}</Text>
        </View>
      </If>
      {/* The note above already says why the list is empty; a second paragraph
          would only repeat it. */}
      <If when={!registryError() && store.registryLoaded() && selectableCount() === 0}>
        <View testID="model-picker-empty" style={{ gap: space.sm, paddingVertical: space.sm }}>
          <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
            {t("modelPicker.empty.title")}
          </Text>
          <Text
            style={{
              fontSize: typeScale.sm,
              lineHeight: Math.round(typeScale.sm * lineHeight.normal),
              color: color.mutedForeground,
            }}
          >
            {t("modelPicker.empty.body")}
          </Text>
          <Button
            testID="model-picker-empty-action"
            variant="outline"
            size="sm"
            icon="settings"
            label={t("modelPicker.empty.action")}
            accessibilityLabel={t("modelPicker.empty.action")}
            style={{ alignSelf: "flex-start" }}
            onPress={() => {
              pickerOpen.set(false);
              store.openSettings();
            }}
          />
        </View>
      </If>
      <Each of={groups()} key={(group) => group.providerId}>
        {(group) => (
          <View style={{ gap: space.sm }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
              <ProviderLogo
                providerId={group().providerId}
                size="sm"
                testID={`picker-provider-logo-${group().providerId}`}
              />
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.mutedForeground }}>
                {group().name}
              </Text>
              {/* The wire identity is a detail line: shown only when the
                  readable name differs from it. */}
              <If when={group().showId}>
                <Text style={{ fontSize: typeScale.xs, fontFamily: font.mono, color: color.mutedForeground }}>
                  {group().providerId}
                </Text>
              </If>
            </View>
            <Each of={group().models} key={(model) => `${model.providerId}/${model.modelId}`}>
              {(model) => <PickerModelRow model={model} />}
            </Each>
          </View>
        )}
      </Each>
    </View>
  );
}

/** The picker dialog: the session's own selection next to the tenant default
 * (read-only here — the settings page is the tenant document's only writer),
 * then the selectable models with their reasoning levels. */
export function SessionModelPicker() {
  const session = () => store.sessionSelection();
  const tenant = () => store.tenantSelection();
  return (
    <Dialog
      open={pickerOpen() && store.route() === "workspace" && !!store.activeId()}
      size="default"
      // The popup never grows past its natural height: the model list below
      // carries its own viewport cap and scrolls inside it.
      maxHeight={overlay.picker}
      // Center the card in the runtime's dialog layer: nsh's dialog popup sits
      // where its own style puts it, and `margin: auto` is the documented way
      // to center it there (nsh `elements/dialog.md`, "a card centered over
      // it"; the kit Dialog carries no placement of its own).
      style={{ margin: "auto" }}
      title={t("modelPicker.dialog.title")}
      description={t("modelPicker.dialog.description")}
      accessibilityLabel={t("modelPicker.dialog.a11y")}
      testID="session-model-picker"
      onOpenChange={(event) => {
        if (!event.open) {
          pickerOpen.set(false);
          errorDetailOpen.set(false);
        }
      }}
      onClose={() => {
        pickerOpen.set(false);
        errorDetailOpen.set(false);
      }}
      footer={
        // The footer is its own band, not the tail of the model list: an
        // opaque face and a hairline above it (the list's bottom fade sits on
        // the other side of that line), so a sliced row can never read as part
        // of this row — at 390 the two used to share one band.
        <View
          style={{
            width: "100%",
            flexDirection: "row",
            alignItems: "center",
            justifyContent: "flex-end",
            paddingTop: space.md,
            borderTopWidth: 1,
            borderTopColor: color.border,
            backgroundColor: color.popover,
          }}
        >
          {/* Clearing a selection is a reset, not a deletion: the neutral ghost
              face is the honest treatment (danger is reserved for destructive
              actions). */}
          <Button
            variant="ghost"
            size="sm"
            icon="refresh"
            label={t("modelPicker.reset")}
            accessibilityLabel={t("modelPicker.resetA11y")}
            tooltip={t("modelPicker.resetTooltip")}
            disabled={!session()}
            style={touchTargetStyle(isMobile())}
            onPress={() => store.setSessionSelection(null)}
          />
        </View>
      }
    >
      <View style={{ gap: space.lg }}>
        <View style={{ gap: space.xs }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.mutedForeground }}>
              {t("modelPicker.current")}
            </Text>
            {/* The row names the session's own selection; without one the
                tenant default is what runs. */}
            <If
              when={!!session()}
              else={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("modelPicker.currentEmpty")}</Text>}
            >
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                {selectionDisplay(session())}
              </Text>
            </If>
          </View>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.mutedForeground }}>
              {t("modelPicker.tenantDefault")}
            </Text>
            <If
              when={!!store.settings()}
              else={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("modelPicker.tenantLoading")}</Text>}
            >
              <If
                when={!!store.tenantSelection()}
                else={
                  // The warning state as an outline pill (warning ink, no
                  // fill): distinct from the filled marks, still legible.
                  <Badge
                    variant="outline"
                    accessibilityLabel={t("modelPicker.tenantNotSet")}
                    style={{ borderColor: alpha(color.warning, 0.35), backgroundColor: "transparent" }}
                  >
                    <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.warning }}>
                      {t("modelPicker.tenantNotSet")}
                    </Text>
                  </Badge>
                }
              >
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                  <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
                    {selectionDisplay(store.tenantSelection())}
                  </Text>
                  <Badge variant="outline" label={t("modelPicker.readOnly")} />
                </View>
              </If>
            </If>
          </View>
          <Text style={{ fontSize: typeScale.xs, lineHeight: Math.round(typeScale.xs * lineHeight.normal), color: color.mutedForeground }}>
            {t("modelPicker.tenantNote")}
          </Text>
          {/* The wire identity, as the detail line: the readable name above is
              what the reader picks by, the id is what the server stores. */}
          <If when={!!(session() ?? tenant())}>
            <Text
              style={{
                fontFamily: font.mono,
                fontSize: typeScale["2xs"],
                color: color.mutedForeground,
                userSelect: "text",
              }}
            >
              {selectionLabel(session() ?? tenant())}
            </Text>
          </If>
        </View>
        <If when={!!pendingSwitch()}>
          <Card size="sm" testID="surface-switch-confirm" accessibilityLabel={t("modelPicker.switchConfirm.title")}>
            <CardContent>
              <View style={{ gap: space.sm }}>
                {/* The badge gets its own row: inline with a long wrapping
                    sentence the row's height is computed from one line and the
                    text spills over the next sibling. */}
                <View style={{ flexDirection: "row" }}>
                  <Badge variant="warning" label={t("modelPicker.switchConfirm.requiresNew")} />
                </View>
                <Text
                  style={{
                    fontSize: typeScale.sm,
                    lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                    color: color.foreground,
                  }}
                >
                  {pendingSwitch()?.reason ?? ""}
                </Text>
                <Text
                  style={{
                    fontSize: typeScale.xs,
                    lineHeight: Math.round(typeScale.xs * lineHeight.normal),
                    color: color.mutedForeground,
                  }}
                >
                  {t("modelPicker.switchConfirm.target", {
                    surface: pendingSwitch() ? surfaceFact(pendingSwitch()!.model) : "",
                  })}
                </Text>
                <View
                  style={{
                    flexDirection: "row",
                    alignItems: "center",
                    gap: space.sm,
                    justifyContent: "flex-end",
                    flexWrap: "wrap",
                  }}
                >
                  <Button variant="ghost" size="sm" label={t("modelPicker.cancel")} onPress={() => pendingSwitch.set(null)} />
                  <Button
                    variant="default"
                    size="sm"
                    label={t("modelPicker.applyNew")}
                    onPress={() => void confirmSurfaceSwitch()}
                  />
                </View>
              </View>
            </CardContent>
          </Card>
        </If>
        <Separator />
        {/* The list's own viewport, with the scroll cue the sliced row needs:
            the content keeps a bottom inset so the last row can clear the
            gradient, and the gradient (transparent → the popover's own face)
            fades whatever is below the fold instead of cutting it. The strip
            is invisible when nothing scrolls under it, so a short list shows
            no false "more below" hint. */}
        <View style={{ position: "relative" }}>
          <ScrollArea
            maxHeight={overlay.compact}
            fade
            accessibilityLabel={t("modelPicker.availableA11y")}
            contentStyle={{ paddingBottom: space["3xl"] }}
          >
            <PickerGroups />
          </ScrollArea>
          <View
            style={{
              position: "absolute",
              left: 0,
              right: 0,
              bottom: 0,
              height: space["3xl"],
              pointerEvents: "none",
              backgroundImage: `linear-gradient(to top, ${alpha(color.popover, 1)}, ${alpha(color.popover, 0)})`,
            }}
          />
        </View>
      </View>
    </Dialog>
  );
}
