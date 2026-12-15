// Sandbox grant panels: project settings › Sandbox, Bot 授权面板, Session Bash
// Sandbox (change keel-work-ia C.4).
//
// Three surfaces, three independent association tables, one vocabulary:
//
//   ProjectSandboxesSection  project_sandboxes — an authorization GROUP for the
//                            project's member Bots. Read with project.read,
//                            add/remove with project.manage (the merged matrix
//                            keeps the project keys: granting never manages the
//                            Sandbox itself).
//   BotSandboxPanel          the Bot's EFFECTIVE set (project groups ∪ its own
//                            extra grant ∪ owner-Bot capability). Only a row
//                            whose source is `bot` is editable here; a project
//                            row is removed at the project and an owner row is
//                            the owner's capability. sandbox.read / sandbox.manage.
//   SessionSandboxPanel      the Session's explicit Bash set, a subset of the
//                            Bot's effective authorization. sandbox.read to
//                            list; add/remove with sandbox.manage (the merged
//                            route keys; a selection is configuration, never
//                            content).
//
// Every panel draws the five states (loading / empty / error / permission /
// success). A write re-reads its list from the server; the panel never edits a
// local copy into a state the server has not confirmed. An access change is a
// re-grant with the new access (the server upserts the row), so there is no
// second update route to drift from.
//
// The panels never render a path or a secret: the wire carries addresses,
// access tokens and Bot/Project/Session ids only.
import type { JSX } from "nsh";
import { cleanup, effect, signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { KeelApiError } from "../data/http";
import { can, permissionHint, permissionsLoaded } from "../data/permissions";
import {
  SANDBOX_ACCESS_OPTIONS,
  SANDBOX_SOURCE_BOT,
  SANDBOX_SOURCE_OWNER_BOT,
  SANDBOX_SOURCE_PROJECT,
  addBotSandbox,
  addProjectSandbox,
  addSessionSandbox,
  loadBotSandboxes,
  loadDeviceSandboxes,
  loadProjectSandboxes,
  loadSessionSandboxes,
  normalizeSandboxAccess,
  removeBotSandbox,
  removeProjectSandbox,
  removeSessionSandbox,
  sandboxAccessTokens,
  sandboxTransport,
  type BotSandboxView,
  type ProjectSandboxGrantView,
  type SandboxView,
  type SessionSandboxView,
} from "../data/sandboxes";
import {
  Badge,
  Button,
  Card,
  Empty,
  EmptyDescription,
  EmptyMedia,
  EmptyTitle,
  Field,
  Select,
  Sheet,
  Spinner,
  alpha,
  color,
  column,
  font,
  iconSize,
  lineHeight,
  space,
  typeScale,
} from "../ui/kit";

type PanelNotice = "permission" | "error" | null;

const compact = (): boolean => windowSize().width < 640;

const accessText = (access: string): string => {
  const tokens = sandboxAccessTokens(access);
  if (tokens.length === 0) return t("sandbox.access.none");
  return tokens
    .map((token) =>
      token === "read"
        ? t("sandbox.token.read")
        : token === "write"
          ? t("sandbox.token.write")
          : token === "delete"
            ? t("sandbox.token.delete")
            : token,
    )
    .join(" · ");
};

/** The candidate list a picker offers: every visible sandbox the panel does
 * not already hold. The list is the server's; an empty one disables Add and
 * says why. */
const candidatesOf = (all: SandboxView[], held: string[]): SandboxView[] =>
  all.filter((sandbox) => !held.includes(sandbox.sandboxId));

const accessItems = () =>
  SANDBOX_ACCESS_OPTIONS.map((option) => ({
    value: option.value,
    title:
      option.value === "read"
        ? t("sandbox.access.read")
        : option.value === "read,write"
          ? t("sandbox.access.write")
          : t("sandbox.access.delete"),
  }));

function PanelLoading(props: { testID: string; text: string }) {
  return (
    <View testID={props.testID} style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.md }}>
      <Spinner size={iconSize.sm} tint={color.brand} />
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.text}</Text>
    </View>
  );
}

function PanelNoticeCard(props: { tone: "danger" | "warning"; text: string; testID: string; children?: JSX.Element }) {
  return (
    <Card
      testID={props.testID}
      style={{
        gap: space.sm,
        padding: space.md,
        backgroundColor: props.tone === "danger" ? color.dangerTint : color.warningTint,
        borderColor: alpha(props.tone === "danger" ? color.danger : color.warning, 0.3),
      }}
    >
      <Text
        style={{
          flex: 1,
          fontSize: typeScale.sm,
          lineHeight: Math.round(typeScale.sm * lineHeight.normal),
          color: color.foreground,
        }}
      >
        {props.text}
      </Text>
      {props.children}
    </Card>
  );
}

function GrantRow(props: {
  testID: string;
  address: string;
  access: string;
  meta: string;
  editable: boolean;
  onRemove?: () => void;
  onAccess?: (access: string) => void;
  busy?: boolean;
  removeLabel: string;
}) {
  return (
    <View
      testID={props.testID}
      style={{ flexDirection: "column", gap: space.xxs, paddingVertical: space.sm }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text
          style={{
            flex: 1,
            minWidth: column.labelNarrow,
            fontSize: typeScale.sm,
            fontFamily: font.mono,
            color: color.foreground,
            userSelect: "text",
          }}
        >
          {props.address}
        </Text>
        <Badge variant="secondary" label={accessText(props.access)} />
        <If when={props.editable && props.onAccess !== undefined}>
          <View style={{ width: column.grant }}>
            <Select
              size="sm"
              value={normalizeSandboxAccess(props.access)}
              items={accessItems()}
              onChange={(value) => {
                if (value) props.onAccess?.(value);
              }}
              disabled={props.busy}
              accessibilityLabel={t("sandbox.access.change", { address: props.address })}
              testID={`${props.testID}-access`}
            />
          </View>
        </If>
        <If when={props.editable}>
          <Button
            variant="outline"
            size="sm"
            label={props.removeLabel}
            disabled={props.busy}
            onPress={props.onRemove}
            testID={`${props.testID}-remove`}
          />
        </If>
      </View>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{props.meta}</Text>
    </View>
  );
}

function AddRow(props: {
  testID: string;
  candidates: SandboxView[];
  value: string;
  access?: string;
  onValue: (value: string) => void;
  onAccess?: (access: string) => void;
  onAdd: () => void;
  busy: boolean;
  withAccess: boolean;
  label: string;
}) {
  return (
    <View
      testID={props.testID}
      style={{ flexDirection: compact() ? "column" : "row", alignItems: compact() ? "stretch" : "flex-end", gap: space.sm }}
    >
      <Field label={t("sandbox.add.label")} style={{ flex: 1 }}>
        <Select
          searchable
          size="field"
          value={props.value || null}
          items={props.candidates.map((sandbox) => ({ value: sandbox.sandboxId, title: sandbox.sandboxId }))}
          onChange={(value) => props.onValue(value ?? "")}
          placeholder={props.candidates.length === 0 ? t("sandbox.add.none") : t("sandbox.add.placeholder")}
          disabled={props.busy || props.candidates.length === 0}
          accessibilityLabel={t("sandbox.add.label")}
          testID={`${props.testID}-value`}
        />
      </Field>
      <If when={props.withAccess && props.onAccess !== undefined}>
        <Field label={t("sandbox.access.label")} style={{ width: compact() ? undefined : column.field }}>
          <Select
            size="field"
            value={normalizeSandboxAccess(props.access ?? "")}
            items={accessItems()}
            onChange={(value) => {
              if (value && props.onAccess) props.onAccess(value);
            }}
            disabled={props.busy}
            accessibilityLabel={t("sandbox.access.label")}
            testID={`${props.testID}-access`}
          />
        </Field>
      </If>
      <Button
        icon="plus"
        size="field"
        label={props.label}
        loading={props.busy}
        disabled={props.busy || props.value === ""}
        onPress={props.onAdd}
        testID={`${props.testID}-submit`}
      />
    </View>
  );
}

// ---- project sandboxes -----------------------------------------------------

interface ProjectGrantState {
  projectId: string;
  loading: boolean;
  rows: ProjectSandboxGrantView[];
  candidates: SandboxView[];
  notice: PanelNotice;
  /** Whether the account may read the sandbox tree. The candidate list IS that
   * tree, so without `sandbox.read` the Add row must say so: an empty picker
   * would claim "no sandboxes exist" instead of "this key is missing". */
  candidatesReadable: boolean;
  pick: string;
  access: string;
  busy: boolean;
  actionError: string | null;
}

const projectGrantState = signal<ProjectGrantState | null>(null);

const loadProjectGrants = async (projectId: string): Promise<void> => {
  const current = projectGrantState();
  // An unread whoami answer is not a denial: the candidate list may still be
  // readable, so only a KNOWN effective set turns missing `sandbox.read` into a
  // stated permission face.
  const canReadSandboxes = !permissionsLoaded() || can("sandbox.read");
  projectGrantState.set({
    projectId,
    loading: true,
    rows: current?.projectId === projectId ? current.rows : [],
    candidates: current?.projectId === projectId ? current.candidates : [],
    notice: null,
    candidatesReadable: canReadSandboxes,
    pick: current?.projectId === projectId ? current.pick : "",
    access: current?.projectId === projectId ? current.access : "read",
    busy: false,
    actionError: null,
  });
  if (permissionsLoaded() && !can("project.read")) {
    projectGrantState.set({ ...projectGrantState()!, loading: false, notice: "permission" });
    return;
  }
  try {
    const [rows, all] = await Promise.all([
      loadProjectSandboxes(sandboxTransport(), projectId),
      canReadSandboxes ? loadDeviceSandboxes(sandboxTransport()) : Promise.resolve<SandboxView[]>([]),
    ]);
    if (projectGrantState()?.projectId !== projectId) return;
    projectGrantState.set({
      ...projectGrantState()!,
      loading: false,
      rows,
      candidates: candidatesOf(all, rows.map((row) => row.sandboxId)),
      candidatesReadable: canReadSandboxes,
      notice: null,
    });
  } catch (error) {
    if (projectGrantState()?.projectId !== projectId) return;
    const notice: PanelNotice =
      error instanceof KeelApiError && (error.status === 401 || error.status === 403) ? "permission" : "error";
    projectGrantState.set({ ...projectGrantState()!, loading: false, notice });
  }
};

const patchProjectGrants = (patch: Partial<ProjectGrantState>): void => {
  const current = projectGrantState();
  if (!current) return;
  projectGrantState.set({ ...current, ...patch });
};

const addProjectGrant = async (): Promise<void> => {
  const state = projectGrantState();
  if (!state || state.busy || state.pick === "") return;
  patchProjectGrants({ busy: true, actionError: null });
  try {
    await addProjectSandbox(sandboxTransport(), state.projectId, state.pick, state.access);
    await loadProjectGrants(state.projectId);
    patchProjectGrants({ pick: "" });
  } catch (error) {
    patchProjectGrants({
      busy: false,
      actionError:
        error instanceof KeelApiError && (error.status === 401 || error.status === 403)
          ? permissionHint("project.manage")
          : error instanceof Error
            ? t("sandbox.action.failed", { message: error.message })
            : t("sandbox.action.failed", { message: "" }),
    });
  }
};

const removeProjectGrant = async (sandboxId: string): Promise<void> => {
  const state = projectGrantState();
  if (!state || state.busy) return;
  patchProjectGrants({ busy: true, actionError: null });
  try {
    await removeProjectSandbox(sandboxTransport(), state.projectId, sandboxId);
    await loadProjectGrants(state.projectId);
  } catch (error) {
    patchProjectGrants({
      busy: false,
      actionError:
        error instanceof KeelApiError && (error.status === 401 || error.status === 403)
          ? permissionHint("project.manage")
          : error instanceof Error
            ? t("sandbox.action.failed", { message: error.message })
            : t("sandbox.action.failed", { message: "" }),
    });
  }
};

/** The project settings › Sandbox tab. It is an authorization group: add and
 * remove touch `project_sandboxes` only, never the Sandbox, a Bot grant or a
 * Session selection. */
export function ProjectSandboxesSection(props: { projectId: string }) {
  effect(() => {
    const timer = setTimeout(() => void loadProjectGrants(props.projectId), 0);
    cleanup(() => clearTimeout(timer));
  });
  const state = () => (projectGrantState()?.projectId === props.projectId ? projectGrantState() : null);
  const manageable = () => can("project.manage");
  return (
    <View testID={`project-sandboxes-${props.projectId}`} style={{ flexDirection: "column", gap: space.md }}>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, lineHeight: Math.round(typeScale.xs * lineHeight.normal) }}>
        {t("sandbox.project.note")}
      </Text>
      <If when={state()?.loading === true}>
        <PanelLoading testID="project-sandboxes-loading" text={t("sandbox.loading")} />
      </If>
      <If when={state()?.loading === false && state()?.notice === "permission"}>
        <PanelNoticeCard tone="warning" testID="project-sandboxes-permission" text={permissionHint("project.read")} />
      </If>
      <If when={state()?.loading === false && state()?.notice === "error"}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <PanelNoticeCard tone="danger" testID="project-sandboxes-error" text={t("sandbox.error")} />
          <Button
            variant="outline"
            size="sm"
            label={t("sandbox.retry")}
            onPress={() => void loadProjectGrants(props.projectId)}
            testID="project-sandboxes-retry"
          />
        </View>
      </If>
      <If when={state()?.loading === false && state()?.notice === null && state()?.rows.length === 0}>
        <Empty accessibilityLabel={t("sandbox.project.empty.title")} testID="project-sandboxes-empty">
          <EmptyMedia icon="layers" tone="brand" />
          <EmptyTitle label={t("sandbox.project.empty.title")} />
          <EmptyDescription label={t("sandbox.project.empty.description")} />
        </Empty>
      </If>
      <If when={state()?.loading === false && state()?.notice === null && (state()?.rows.length ?? 0) > 0}>
        <View testID="project-sandboxes-list" style={{ flexDirection: "column" }}>
          {(state()?.rows ?? []).map((row) => (
            <GrantRow
              testID={`project-sandbox-${row.sandboxId}`}
              address={row.sandboxId}
              access={row.access}
              meta={t("sandbox.meta", { device: row.deviceId || "—", owner: row.ownerBotId || "—" })}
              editable={manageable()}
              busy={state()?.busy === true}
              removeLabel={t("sandbox.remove")}
              onRemove={() => void removeProjectGrant(row.sandboxId)}
            />
          ))}
        </View>
      </If>
      <If when={manageable() && state()?.loading === false && state()?.notice === null && state()?.candidatesReadable === false}>
        <PanelNoticeCard
          tone="warning"
          testID="project-sandboxes-add-permission"
          text={permissionHint("sandbox.read")}
        />
      </If>
      <If when={manageable() && state()?.loading === false && state()?.notice === null && state()?.candidatesReadable === true}>
        <AddRow
          testID="project-sandboxes-add"
          candidates={state()?.candidates ?? []}
          value={state()?.pick ?? ""}
          access={state()?.access ?? "read"}
          onValue={(value) => patchProjectGrants({ pick: value })}
          onAccess={(access) => patchProjectGrants({ access })}
          onAdd={() => void addProjectGrant()}
          busy={state()?.busy === true}
          withAccess
          label={t("sandbox.add.action")}
        />
      </If>
      <If when={!manageable() && state()?.loading === false && state()?.notice === null}>
        <Text testID="project-sandboxes-readonly" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("sandbox.readonly", { key: "project.manage" })}
        </Text>
      </If>
      <If when={state()?.actionError !== null}>
        <Text testID="project-sandboxes-action-error" style={{ fontSize: typeScale.xs, color: color.danger }}>
          {state()?.actionError ?? ""}
        </Text>
      </If>
    </View>
  );
}

// ---- Bot sandboxes ---------------------------------------------------------

interface BotGrantState {
  botId: string;
  loading: boolean;
  rows: BotSandboxView[];
  candidates: SandboxView[];
  notice: PanelNotice;
  pick: string;
  access: string;
  busy: boolean;
  actionError: string | null;
}

const botGrantState = signal<BotGrantState | null>(null);

const loadBotGrants = async (botId: string): Promise<void> => {
  const current = botGrantState();
  botGrantState.set({
    botId,
    loading: true,
    rows: current?.botId === botId ? current.rows : [],
    candidates: current?.botId === botId ? current.candidates : [],
    notice: null,
    pick: current?.botId === botId ? current.pick : "",
    access: current?.botId === botId ? current.access : "read",
    busy: false,
    actionError: null,
  });
  if (permissionsLoaded() && !can("sandbox.read")) {
    botGrantState.set({ ...botGrantState()!, loading: false, notice: "permission" });
    return;
  }
  try {
    const [rows, all] = await Promise.all([
      loadBotSandboxes(sandboxTransport(), botId),
      loadDeviceSandboxes(sandboxTransport()),
    ]);
    if (botGrantState()?.botId !== botId) return;
    botGrantState.set({
      ...botGrantState()!,
      loading: false,
      rows,
      // A Sandbox already in the effective set is not an add candidate; a
      // project-sourced row can still receive a Bot extra grant, but the panel
      // keeps it simple: the effective row is already there.
      candidates: candidatesOf(all, rows.map((row) => row.sandboxId)),
      notice: null,
    });
  } catch (error) {
    if (botGrantState()?.botId !== botId) return;
    const notice: PanelNotice =
      error instanceof KeelApiError && (error.status === 401 || error.status === 403) ? "permission" : "error";
    botGrantState.set({ ...botGrantState()!, loading: false, notice });
  }
};

const patchBotGrants = (patch: Partial<BotGrantState>): void => {
  const current = botGrantState();
  if (!current) return;
  botGrantState.set({ ...current, ...patch });
};

const grantBot = async (sandboxId: string, access: string): Promise<void> => {
  const state = botGrantState();
  if (!state || state.busy) return;
  patchBotGrants({ busy: true, actionError: null });
  try {
    await addBotSandbox(sandboxTransport(), state.botId, sandboxId, access);
    await loadBotGrants(state.botId);
    patchBotGrants({ pick: "" });
  } catch (error) {
    patchBotGrants({
      busy: false,
      actionError:
        error instanceof KeelApiError && (error.status === 401 || error.status === 403)
          ? permissionHint("sandbox.manage")
          : error instanceof Error
            ? t("sandbox.action.failed", { message: error.message })
            : t("sandbox.action.failed", { message: "" }),
    });
  }
};

const revokeBot = async (sandboxId: string): Promise<void> => {
  const state = botGrantState();
  if (!state || state.busy) return;
  patchBotGrants({ busy: true, actionError: null });
  try {
    await removeBotSandbox(sandboxTransport(), state.botId, sandboxId);
    await loadBotGrants(state.botId);
  } catch (error) {
    patchBotGrants({
      busy: false,
      actionError:
        error instanceof KeelApiError && (error.status === 401 || error.status === 403)
          ? permissionHint("sandbox.manage")
          : error instanceof Error
            ? t("sandbox.action.failed", { message: error.message })
            : t("sandbox.action.failed", { message: "" }),
    });
  }
};

const sourceText = (sources: string[]): string =>
  sources
    .map((source) =>
      source === SANDBOX_SOURCE_PROJECT
        ? t("sandbox.source.project")
        : source === SANDBOX_SOURCE_BOT
          ? t("sandbox.source.bot")
          : source === SANDBOX_SOURCE_OWNER_BOT
            ? t("sandbox.source.owner")
            : source,
    )
    .join(" · ");

/** The Bot 授权面板: the effective set, with the source that contributes each
 * row. Only a `bot` row is editable; a project row is removed at the project
 * and an owner row is the device owner's capability. */
export function BotSandboxesPanel(props: { botId: string; botName: string }) {
  effect(() => {
    const timer = setTimeout(() => void loadBotGrants(props.botId), 0);
    cleanup(() => clearTimeout(timer));
  });
  const state = () => (botGrantState()?.botId === props.botId ? botGrantState() : null);
  const manageable = () => can("sandbox.manage");
  return (
    <View testID={`bot-sandboxes-${props.botId}`} style={{ flexDirection: "column", gap: space.md }}>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, lineHeight: Math.round(typeScale.xs * lineHeight.normal) }}>
        {t("sandbox.bot.note", { bot: props.botName })}
      </Text>
      <If when={state()?.loading === true}>
        <PanelLoading testID="bot-sandboxes-loading" text={t("sandbox.loading")} />
      </If>
      <If when={state()?.loading === false && state()?.notice === "permission"}>
        <PanelNoticeCard tone="warning" testID="bot-sandboxes-permission" text={permissionHint("sandbox.read")} />
      </If>
      <If when={state()?.loading === false && state()?.notice === "error"}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <PanelNoticeCard tone="danger" testID="bot-sandboxes-error" text={t("sandbox.error")} />
          <Button
            variant="outline"
            size="sm"
            label={t("sandbox.retry")}
            onPress={() => void loadBotGrants(props.botId)}
            testID="bot-sandboxes-retry"
          />
        </View>
      </If>
      <If when={state()?.loading === false && state()?.notice === null && state()?.rows.length === 0}>
        <Empty accessibilityLabel={t("sandbox.bot.empty.title")} testID="bot-sandboxes-empty">
          <EmptyMedia icon="shield" tone="brand" />
          <EmptyTitle label={t("sandbox.bot.empty.title")} />
          <EmptyDescription label={t("sandbox.bot.empty.description")} />
        </Empty>
      </If>
      <If when={state()?.loading === false && state()?.notice === null && (state()?.rows.length ?? 0) > 0}>
        <View testID="bot-sandboxes-list" style={{ flexDirection: "column" }}>
          {(state()?.rows ?? []).map((row) => {
            const own = row.sources.includes(SANDBOX_SOURCE_BOT);
            return (
              <GrantRow
                testID={`bot-sandbox-${row.sandboxId}`}
                address={row.sandboxId}
                access={row.access}
                meta={t("sandbox.bot.source", {
                  sources: sourceText(row.sources),
                  device: row.deviceId || "—",
                  owner: row.ownerBotId || "—",
                })}
                editable={own && manageable()}
                busy={state()?.busy === true}
                removeLabel={t("sandbox.remove")}
                onRemove={() => void revokeBot(row.sandboxId)}
                onAccess={(access) => void grantBot(row.sandboxId, access)}
              />
            );
          })}
        </View>
      </If>
      <If when={manageable() && state()?.loading === false && state()?.notice === null}>
        <AddRow
          testID="bot-sandboxes-add"
          candidates={state()?.candidates ?? []}
          value={state()?.pick ?? ""}
          access={state()?.access ?? "read"}
          onValue={(value) => patchBotGrants({ pick: value })}
          onAccess={(access) => patchBotGrants({ access })}
          onAdd={() => {
            const pick = state()?.pick ?? "";
            if (pick) void grantBot(pick, state()?.access ?? "read");
          }}
          busy={state()?.busy === true}
          withAccess
          label={t("sandbox.add.action")}
        />
      </If>
      <If when={!manageable() && state()?.loading === false && state()?.notice === null}>
        <Text testID="bot-sandboxes-readonly" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("sandbox.readonly", { key: "sandbox.manage" })}
        </Text>
      </If>
      <If when={state()?.actionError !== null}>
        <Text testID="bot-sandboxes-action-error" style={{ fontSize: typeScale.xs, color: color.danger }}>
          {state()?.actionError ?? ""}
        </Text>
      </If>
    </View>
  );
}

// ---- session Bash sandboxes ------------------------------------------------

interface SessionGrantState {
  sessionId: string;
  botId: string;
  loading: boolean;
  rows: SessionSandboxView[];
  candidates: SandboxView[];
  notice: PanelNotice;
  pick: string;
  busy: boolean;
  actionError: string | null;
}

const sessionGrantState = signal<SessionGrantState | null>(null);

const loadSessionGrants = async (sessionId: string, botId: string): Promise<void> => {
  const current = sessionGrantState();
  sessionGrantState.set({
    sessionId,
    botId,
    loading: true,
    rows: current?.sessionId === sessionId ? current.rows : [],
    candidates: current?.sessionId === sessionId ? current.candidates : [],
    notice: null,
    pick: current?.sessionId === sessionId ? current.pick : "",
    busy: false,
    actionError: null,
  });
  if (permissionsLoaded() && !can("sandbox.read")) {
    sessionGrantState.set({ ...sessionGrantState()!, loading: false, notice: "permission" });
    return;
  }
  try {
    // The candidates are the Bot's effective authorization, not the tenant's
    // whole tree: a Session can only select what its Bot already holds.
    const [rows, effective] = await Promise.all([
      loadSessionSandboxes(sandboxTransport(), sessionId),
      botId ? loadBotSandboxes(sandboxTransport(), botId) : Promise.resolve<BotSandboxView[]>([]),
    ]);
    if (sessionGrantState()?.sessionId !== sessionId) return;
    const held = rows.map((row) => row.sandboxId);
    const candidates = effective
      .filter((row) => !held.includes(row.sandboxId))
      .map(
        (row): SandboxView => ({
          sandboxId: row.sandboxId,
          deviceId: row.deviceId,
          parentAddress: row.parentAddress,
          ownerBotId: row.ownerBotId,
          access: row.access,
          allowPaths: [],
          denyPaths: [],
          allowCommands: [],
          denyCommands: [],
          createdAt: "",
          updatedAt: "",
        }),
      );
    sessionGrantState.set({ ...sessionGrantState()!, loading: false, rows, candidates, notice: null });
  } catch (error) {
    if (sessionGrantState()?.sessionId !== sessionId) return;
    const notice: PanelNotice =
      error instanceof KeelApiError && (error.status === 401 || error.status === 403) ? "permission" : "error";
    sessionGrantState.set({ ...sessionGrantState()!, loading: false, notice });
  }
};

const patchSessionGrants = (patch: Partial<SessionGrantState>): void => {
  const current = sessionGrantState();
  if (!current) return;
  sessionGrantState.set({ ...current, ...patch });
};

const addSessionGrant = async (): Promise<void> => {
  const state = sessionGrantState();
  if (!state || state.busy || state.pick === "") return;
  patchSessionGrants({ busy: true, actionError: null });
  try {
    await addSessionSandbox(sandboxTransport(), state.sessionId, state.pick);
    await loadSessionGrants(state.sessionId, state.botId);
    patchSessionGrants({ pick: "" });
  } catch (error) {
    patchSessionGrants({
      busy: false,
      actionError:
        error instanceof KeelApiError && error.code === "sandbox_not_authorized"
          ? t("sandbox.session.notAuthorized")
          : error instanceof KeelApiError && (error.status === 401 || error.status === 403)
            ? permissionHint("sandbox.manage")
            : error instanceof Error
              ? t("sandbox.action.failed", { message: error.message })
              : t("sandbox.action.failed", { message: "" }),
    });
  }
};

const removeSessionGrant = async (sandboxId: string): Promise<void> => {
  const state = sessionGrantState();
  if (!state || state.busy) return;
  patchSessionGrants({ busy: true, actionError: null });
  try {
    await removeSessionSandbox(sandboxTransport(), state.sessionId, sandboxId);
    await loadSessionGrants(state.sessionId, state.botId);
  } catch (error) {
    patchSessionGrants({
      busy: false,
      actionError:
        error instanceof KeelApiError && (error.status === 401 || error.status === 403)
          ? permissionHint("sandbox.manage")
          : error instanceof Error
            ? t("sandbox.action.failed", { message: error.message })
            : t("sandbox.action.failed", { message: "" }),
    });
  }
};

/** The Session Bash Sandbox panel: the explicit selection list. A Session
 * selection is a configuration row (no access of its own), and the candidates
 * are exactly the Bot's effective set. */
export function SessionSandboxesPanel(props: { sessionId: string; botId: string; sessionTitle: string }) {
  effect(() => {
    const timer = setTimeout(() => void loadSessionGrants(props.sessionId, props.botId), 0);
    cleanup(() => clearTimeout(timer));
  });
  const state = () => (sessionGrantState()?.sessionId === props.sessionId ? sessionGrantState() : null);
  const manageable = () => can("sandbox.manage");
  return (
    <View testID={`session-sandboxes-${props.sessionId}`} style={{ flexDirection: "column", gap: space.md }}>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, lineHeight: Math.round(typeScale.xs * lineHeight.normal) }}>
        {t("sandbox.session.note", { session: props.sessionTitle })}
      </Text>
      <If when={state()?.loading === true}>
        <PanelLoading testID="session-sandboxes-loading" text={t("sandbox.loading")} />
      </If>
      <If when={state()?.loading === false && state()?.notice === "permission"}>
        <PanelNoticeCard tone="warning" testID="session-sandboxes-permission" text={permissionHint("sandbox.read")} />
      </If>
      <If when={state()?.loading === false && state()?.notice === "error"}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <PanelNoticeCard tone="danger" testID="session-sandboxes-error" text={t("sandbox.error")} />
          <Button
            variant="outline"
            size="sm"
            label={t("sandbox.retry")}
            onPress={() => void loadSessionGrants(props.sessionId, props.botId)}
            testID="session-sandboxes-retry"
          />
        </View>
      </If>
      <If when={state()?.loading === false && state()?.notice === null && state()?.rows.length === 0}>
        <Empty accessibilityLabel={t("sandbox.session.empty.title")} testID="session-sandboxes-empty">
          <EmptyMedia icon="terminal" tone="brand" />
          <EmptyTitle label={t("sandbox.session.empty.title")} />
          <EmptyDescription label={t("sandbox.session.empty.description")} />
        </Empty>
      </If>
      <If when={state()?.loading === false && state()?.notice === null && (state()?.rows.length ?? 0) > 0}>
        <View testID="session-sandboxes-list" style={{ flexDirection: "column" }}>
          {(state()?.rows ?? []).map((row) => (
            <GrantRow
              testID={`session-sandbox-${row.sandboxId}`}
              address={row.sandboxId}
              access={row.access}
              meta={t("sandbox.session.source", {
                sources: sourceText(row.sources),
                device: row.deviceId || "—",
              })}
              editable={manageable()}
              busy={state()?.busy === true}
              removeLabel={t("sandbox.remove")}
              onRemove={() => void removeSessionGrant(row.sandboxId)}
            />
          ))}
        </View>
      </If>
      <If when={manageable() && state()?.loading === false && state()?.notice === null}>
        <AddRow
          testID="session-sandboxes-add"
          candidates={state()?.candidates ?? []}
          value={state()?.pick ?? ""}
          onValue={(value) => patchSessionGrants({ pick: value })}
          onAdd={() => void addSessionGrant()}
          busy={state()?.busy === true}
          withAccess={false}
          label={t("sandbox.add.action")}
        />
      </If>
      <If when={!manageable() && state()?.loading === false && state()?.notice === null}>
        <Text testID="session-sandboxes-readonly" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("sandbox.readonly", { key: "sandbox.manage" })}
        </Text>
      </If>
      <If when={state()?.actionError !== null}>
        <Text testID="session-sandboxes-action-error" style={{ fontSize: typeScale.xs, color: color.danger }}>
          {state()?.actionError ?? ""}
        </Text>
      </If>
    </View>
  );
}

/** Test seam: forget all three panels between harness scenarios. */
export const resetSandboxPanelsForTest = (): void => {
  projectGrantState.set(null);
  botGrantState.set(null);
  sessionGrantState.set(null);
  botTarget.set(null);
  sessionTarget.set(null);
};

// ---- overlay host ----------------------------------------------------------

/** The Bot panel's open target (null = closed). */
const botTarget = signal<{ botId: string; botName: string } | null>(null);
/** The Session panel's open target (null = closed). */
const sessionTarget = signal<{ sessionId: string; botId: string; sessionTitle: string } | null>(null);

/** Open the Bot 授权面板 from the Bot menu. */
export const openBotSandboxes = (botId: string, botName: string): void => {
  botTarget.set({ botId, botName });
};

export const closeBotSandboxes = (): void => {
  botTarget.set(null);
};

/** Open the Session Bash Sandbox panel from the session menu. */
export const openSessionSandboxes = (sessionId: string, botId: string, sessionTitle: string): void => {
  sessionTarget.set({ sessionId, botId, sessionTitle });
};

export const closeSessionSandboxes = (): void => {
  sessionTarget.set(null);
};

/** Both grant sheets, mounted once by the Work screen so any row menu can open
 * one. The panel content is the same component the tests mount directly. */
export function SandboxGrantSheets() {
  return (
    <View>
      <Sheet
        open={botTarget() !== null}
        side={compact() ? "bottom" : "right"}
        fullscreen={compact()}
        title={botTarget()?.botName ?? t("sandbox.bot.title")}
        description={t("sandbox.bot.sheetDescription")}
        onOpenChange={(event) => {
          if (!event.open) closeBotSandboxes();
        }}
        testID="bot-sandboxes-sheet"
      >
        <If when={botTarget() !== null}>
          <BotSandboxesPanel
            botId={botTarget()?.botId ?? ""}
            botName={botTarget()?.botName ?? ""}
          />
        </If>
      </Sheet>
      <Sheet
        open={sessionTarget() !== null}
        side={compact() ? "bottom" : "right"}
        fullscreen={compact()}
        title={t("sandbox.session.title")}
        description={sessionTarget()?.sessionTitle ?? undefined}
        onOpenChange={(event) => {
          if (!event.open) closeSessionSandboxes();
        }}
        testID="session-sandboxes-sheet"
      >
        <If when={sessionTarget() !== null}>
          <SessionSandboxesPanel
            sessionId={sessionTarget()?.sessionId ?? ""}
            botId={sessionTarget()?.botId ?? ""}
            sessionTitle={sessionTarget()?.sessionTitle ?? ""}
          />
        </If>
      </Sheet>
    </View>
  );
}
