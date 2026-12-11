// The plugin page (change keel-harness-shell, tasks P1–P3).
//
// P1 · the inventory reads `store.plugins` (`src/data/store.ts:197`), which
// `loadPlugins` fills from `GET /v1/plugins` (`src/data/store.ts:570-582`,
// `src/data/http.ts:362-364`). Every fact on a card is a field of
// `PluginStatusView` (`src/data/contract.ts:245-258`): id, version, state,
// provides, requires, tools, hooks, triggers, effects, diagnostics, startedAt,
// stoppedAt. The backend install surface is implemented (`POST
// /v1/plugins/install`, `internal/harnessapi/plugins.go:56-62`; the client
// cards are still unwired): the contract declares no "installable" and no
// "update" field — the 可装/更新 card remains an Empty awaiting the client
// wiring; no row is invented for it.
//
// P2 · opening. On the web a plugin's UI is its own page at `/plugins/<id>` and
// is carried by the platform's web view element (`<WebView src>`; NSH's web
// platform encodes it as a web view, `nsh-platform-web/src/encode.rs:1303-1315`,
// and the element is listed in `nsh`'s `docs/dev/elements.md:21,25-26`). The
// terminal has no web view: the press calls `openUrl`
// (`nsh/index.d.ts:332-333`) and, when the platform refuses it or no browser
// takes the address, the address stays on screen as a `Button variant="link"`.
// Nothing else changes on that press — the inventory, the open session and the
// route are untouched ("返回后 TUI 状态不变",
// `openspec/changes/keel-harness-shell/specs/app-shell/spec.md:61-69`).
//
// P3 · creation is an entry only: it fills the composer
// (`prefillComposer`, `src/screens/composer.tsx:55-58`) and hands back to the
// workspace. Installing a plugin depends on plugin-core's install API, which
// this contract does not carry — the card says that rather than pretending to
// install.
//
// The page writes no shell numbers of its own: the h-12 header band is
// `WORKSPACE_SHELL_HEADER_HEIGHT_PX`, the content ceiling is
// `SETTINGS_CONTENT_MAX_WIDTH_PX` (the same content column the settings page
// uses), and every size, radius and colour below is a kit token.
//
// NSH components run once: every reactive read sits inside JSX, an `<If>` or a
// function the JSX calls — nothing is copied into a local at the top.
import { cleanup, effect, host, openUrl, platform, signal, Text, View, WebView } from "nsh";
import type { PluginStatusView, TriggerSpecView, TriggerStatusView } from "../data/contract";
import { appendWebTicket } from "../data/attachments";
import { withAuth } from "../data/http";
import { requestCredentials } from "../data/native-origin";
import { can, permissionHint } from "../data/permissions";
import { store } from "../data/store";
import { displayNameOf, formatTime, pluginStateLabel } from "../data/wire";
import { Icon } from "../ui/icons";
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  Collapsible,
  CollapsibleTrigger,
  Empty,
  EmptyDescription,
  EmptyMedia,
  EmptyTitle,
  ScrollArea,
  SETTINGS_CONTENT_MAX_WIDTH_PX,
  Skeleton,
  Table,
  TableBody,
  TableBodyRow,
  TableHeaderRow,
  Td,
  Th,
  WORKSPACE_SHELL_HEADER_HEIGHT_PX,
  alpha,
  color,
  font,
  iconSize,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
  type BadgeVariant,
  column,
  corners,} from "../ui/kit";
import { CliCapabilityRow } from "./cli-capability";
import { prefillComposer } from "./composer";
import { currentPluginTarget } from "../plugins/forms";
import { pluginSlots } from "../plugins";
import {
  OPEN_INTELLIGENT_PLUGIN_ID,
  openIntelligentRegistration,
  registerOpenIntelligentPlugin,
} from "../plugins/open-intelligent";
import { PluginRouteSurface, PluginSurfaceSlot } from "../plugins/slots";
import { routeCanOpenInApp } from "../plugins/routes";
import { UPSTREAM } from "../open-intelligent/catalog/inventory";

// ---- where a plugin's page lives -----------------------------------------

/**
 * The origin the Harness API answers on — and therefore the origin the plugin
 * page is served from. Two sources, each one the platform's own:
 *
 *   · web    `keel.info.origin`, answered by the page host (`web/host.js:69-75`);
 *   · TUI    `KEEL_AGENT_URL`, exported by the launcher (`cmd/keel/tui.go:26,65`,
 *            documented in `cmd/keel/main.go:75`), read defensively because the
 *            app's capabilities may not grant `process.env`.
 *
 * With neither, the relative path is the only honest address this client can
 * name: the web view still resolves it against its page, and `openUrl` refuses
 * it — which the card then reports instead of hiding.
 */
const apiOrigin = signal("");

const originFromEnv = (): string => {
  try {
    const value: string | undefined = process.env.KEEL_AGENT_URL;
    return typeof value === "string" ? value.trim().replace(/\/+$/, "") : "";
  } catch {
    return "";
  }
};

let originAsked = false;

/** Ask the web host once; the terminal answer is the environment above. */
const readOrigin = () => {
  if (originAsked) return;
  originAsked = true;
  void (async () => {
    if (!host.available()) return;
    try {
      const info = await host.call<{ origin?: string }>("keel.info", {}, { timeout: 1200 });
      const origin = typeof info?.origin === "string" ? info.origin.replace(/\/+$/, "") : "";
      if (origin) apiOrigin.set(origin);
    } catch {
      /* a host that does not answer: the relative path stands */
    }
  })();
};

const pageOrigin = (): string => apiOrigin() || originFromEnv();

/** `/plugins/<id>` — the plugin page's path (what the browser would show). */
const pluginPath = (id: string): string => `/plugins/${encodeURIComponent(id)}`;

/** The absolute address when an origin is known, the path otherwise. */
const pluginUrl = (id: string): string => `${pageOrigin()}${pluginPath(id)}`;

/** The display name of a plugin page. Builtin plugins get the name a reader
 * can say; server plugin ids stay raw until their manifest gains a display
 * name. */
const pluginTitle = (id: string): string =>
  id === OPEN_INTELLIGENT_PLUGIN_ID ? "Open Intelligent 组件库" : id;

/** Only a runnable chunk/iframe route is a native in-app route. A `data` route
 * is a navigation payload (not a page), and an unavailable/failed contribution
 * belongs to the host's fallback (browser) or the plugin's own page, never to
 * an in-app surface that cannot draw it. The route host uses the same selector,
 * so the entry decision and the rendered contribution cannot disagree. */
const pluginHasRoute = (pluginId: string): boolean =>
  routeCanOpenInApp(pluginSlots.resolve("keel.ui.route", currentPluginTarget()), pluginId);

type BuiltinRouteState = {
  state: "ready" | "registration-failed" | "route-failed" | "unavailable" | "missing";
  code?: string;
  reason?: string;
};

/** The builtin card must not claim "enabled" when the registry never accepted
 * the route contribution (or the current target cannot run it). A rejected
 * registration and a chunk that failed after a successful declaration are
 * different states and different badges. */
const builtinRouteState = (): BuiltinRouteState => {
  const view = pluginSlots.resolve("keel.ui.route", currentPluginTarget());
  const entries = [...(view?.contributions ?? []), ...(view?.unavailable ?? [])].filter(
    (entry) => entry.declaration.pluginId === OPEN_INTELLIGENT_PLUGIN_ID,
  );
  if (entries.length === 0) {
    const registration = openIntelligentRegistration();
    if (registration && !registration.ok) {
      const issue = registration.issues[0];
      return {
        state: "registration-failed",
        code: issue?.code,
        reason: issue?.message ?? "内置路由注册被拒绝。",
      };
    }
    return { state: "missing", reason: "内置路由贡献未注册。" };
  }
  const failed = entries.find((entry) => entry.status === "failed");
  if (failed) {
    return { state: "route-failed", code: failed.code, reason: failed.reason ?? "内置路由装载失败。" };
  }
  const unavailable = entries.find((entry) => entry.status === "unavailable");
  if (unavailable) {
    return {
      state: "unavailable",
      code: unavailable.code,
      reason: unavailable.reason ?? "内置路由在当前目标不可用。",
    };
  }
  return { state: "ready" };
};

/** Whether this launch serves the plugin's hosted page (`/plugins/<id>`). The
 * route belongs to the web page host; the packaged native app has no page and
 * its fetch refuses relative URLs, so it shows the plugin's own
 * settings/action surface instead of probing a page it cannot load. */
export const pluginPageServedBy = (platformOs: string): boolean => platformOs === "web";

// ---- state the page owns --------------------------------------------------

/** The plugin whose page the web view shows; `null` on the inventory. The
 * terminal never sets it — that press goes to the browser instead. */
const openId = signal<string | null>(null);

/** What the plugin page's address answered before the web view gets it. The
 * route belongs to keel-plugin-core (`proposal.md:35`) and is not served yet,
 * so a missing route is reported here instead of a raw 404 inside the frame. */
type PageProbe =
  | { state: "checking" }
  | { state: "ready" }
  | { state: "missing"; detail: string };

const pageProbe = signal<PageProbe>({ state: "checking" });

/** The web view's load failure, shown in place of the frame. */
const webviewError = signal<string | null>(null);

/** The last browser hand-off, per plugin: what `openUrl` answered. */
const browserOutcome = signal<{ id: string; ok: boolean; text: string } | null>(null);

const messageOf = (error: unknown): string =>
  error instanceof Error ? error.message : typeof error === "string" ? error : "未知错误";

/** Ask the plugin page once, then hand it to the web view. A 2xx means the
 * route exists; any other answer is reported with the server's own status. */
const probePluginPage = async (id: string) => {
  pageProbe.set({ state: "checking" });
  webviewError.set(null);
  try {
    const response = await fetch(pluginPath(id), {
      credentials: requestCredentials(),
      headers: withAuth(undefined),
    });
    if (openId() !== id) return;
    if (response.ok) {
      pageProbe.set({ state: "ready" });
      return;
    }
    pageProbe.set({ state: "missing", detail: `GET ${pluginPath(id)} 返回 HTTP ${response.status}` });
  } catch (error) {
    if (openId() !== id) return;
    pageProbe.set({ state: "missing", detail: `GET ${pluginPath(id)} 失败：${messageOf(error)}` });
  }
};

/** Keep the address bar in step with what the screen shows (`/plugins`,
 * `/plugins/<id>`), through the same host channel the store uses
 * (`src/data/store.ts:373-381`); a host without a URL ignores it. */
const navigate = (path: string) => {
  if (!host.available()) return;
  void (async () => {
    try {
      const current = await host.call<{ path?: string }>("keel.route", {}, { timeout: 1200 });
      if (typeof current?.path === "string" && current.path === path) return;
      await host.call("keel.navigate", { path }, { timeout: 1200 });
    } catch {
      /* terminal, desktop and test hosts keep the route in-app */
    }
  })();
};

/** The states the server's `PluginState` declares
 * (`internal/harnessext/plugin.go:25-28`). A token this build does not know keeps
 * its raw text and the neutral outline — it is never mapped onto a made-up
 * state. */
const pluginStateVariant = (state: string): BadgeVariant => {
  switch (state) {
    case "enabled":
      return "success";
    case "installed":
    case "disabled":
    case "uninstalled":
      return "secondary";
    case "failed":
    case "invalid":
      return "destructive";
    default:
      return "outline";
  }
};

// ---- opening --------------------------------------------------------------

/** The terminal's hand-off to the system browser. The web never calls it: its
 * plugins open inside the app (the page's web view), so no control on the web
 * depends on a capability the page cannot grant. */
const openInBrowser = async (id: string, url: string) => {
  try {
    const result = await openUrl(url);
    browserOutcome.set(
      result.opened
        ? { id, ok: true, text: "已在浏览器中打开" }
        : { id, ok: false, text: "没有应用能打开这个地址" },
    );
  } catch (error) {
    browserOutcome.set({ id, ok: false, text: `无法打开：${messageOf(error)}` });
  }
};

/** Web: check the page's address, then carry it in the web view. Terminal: hand
 * the address to the browser and leave every bit of page state alone. Native:
 * open the plugin's own surface; its page route is not served there, so no
 * probe is sent. */
const openPlugin = (id: string) => {
  browserOutcome.set(null);
  // A plugin that contributes a native host-tree route opens in-app on every
  // target: unloaded chunks are not for the terminal, but a builtin route is
  // exactly the surface the terminal can draw. A plugin without one keeps the
  // terminal's browser hand-off below.
  if (pluginHasRoute(id)) {
    openId.set(id);
    pageProbe.set({ state: "checking" });
    webviewError.set(null);
    return;
  }
  if (platform.idiom === "terminal") {
    void openInBrowser(id, pluginUrl(id));
    return;
  }
  openId.set(id);
  if (pluginPageServedBy(platform.os)) void probePluginPage(id);
};

const closePlugin = () => {
  openId.set(null);
  pageProbe.set({ state: "checking" });
  webviewError.set(null);
  navigate("/plugins");
};

// ---- creation -------------------------------------------------------------

/** The request the creation entry fills into the composer. It asks for the
 * manifest and the install steps; the install itself is plugin-core's. */
const CREATE_PLUGIN_PROMPT =
  "我想创建一个 Keel 插件：先帮我梳理它要提供的能力（工具、hooks、触发器）与依赖，再给出插件清单（plugin.yaml）和安装步骤。";

const startCreation = () => {
  prefillComposer(CREATE_PLUGIN_PROMPT);
  // Back to the workspace: `closeSettings` is the store's "return to the
  // workspace" entry, and it moves the page URL with the route.
  store.closeSettings();
};

// ---- small pieces ---------------------------------------------------------

/** A table's header ink, read per render: the `color` tokens are getters, so a
 * module-level object would freeze the appearance it was imported under.
 * 12px is the UI floor — a column header is read, not decoration. */
const headText = () => ({ fontSize: typeScale.sm, color: color.mutedForeground });

/** One label over one value: the shape every "来源" fact takes. The label is
 * quiet but still read, so it takes the same 12px floor as the table header. */
function Fact(props: { label: string; value: string }) {
  return (
    <View style={{ gap: space.xxs, minWidth: column.metric }}>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.label}</Text>
      <Text
        style={{
          fontSize: typeScale.sm,
          lineHeight: Math.round(typeScale.sm * lineHeight.normal),
          color: color.foreground,
        }}
      >
        {props.value}
      </Text>
    </View>
  );
}

/** The loading shape of the inventory: bars where the cards will be. */
function InventorySkeleton() {
  return (
    <View style={{ gap: space["2xl"] }} accessibilityLabel="正在读取插件清单">
      <View style={{ gap: space.md }}>
        <Skeleton width="42%" height={14} />
        <Skeleton lines={2} height={12} />
      </View>
      <View style={{ gap: space.md }}>
        <Skeleton width="38%" height={14} />
        <Skeleton lines={3} height={12} />
      </View>
    </View>
  );
}

/** The permission face: what is missing, not a blank panel. The server remains
 * the authority (403); this only stops the UI from offering an action that
 * cannot succeed. */
function NoPermission(props: { action: string; key: string }) {
  return (
    <Card
      testID="plugins-no-permission"
      accessibilityLabel={`没有权限${props.action}`}
      style={{
        gap: space.sm,
        padding: space.md,
        backgroundColor: color.warningTint,
        borderColor: alpha(color.warning, 0.3),
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Icon name="lock" size={iconSize.sm} tint={color.warning} />
        <Text
          style={{
            flex: 1,
            fontSize: typeScale.sm,
            lineHeight: Math.round(typeScale.sm * lineHeight.normal),
            color: color.foreground,
          }}
        >
          {`没有权限${props.action}。${permissionHint(props.key)}`}
        </Text>
      </View>
    </Card>
  );
}

/** A load failure: the server's own words, plus the retry. */
function LoadFailure(props: { text: string; onRetry: () => void }) {
  return (
    <Card
      testID="plugins-error"
      accessibilityLabel="插件清单加载失败"
      style={{
        gap: space.sm,
        padding: space.md,
        backgroundColor: color.dangerTint,
        borderColor: alpha(color.danger, 0.3),
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Icon name="alert" size={iconSize.sm} tint={color.danger} />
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
        <Button variant="outline" size="sm" label="重试" accessibilityLabel="重试加载插件清单" onPress={props.onRetry} />
      </View>
    </Card>
  );
}

// ---- a trigger row --------------------------------------------------------

/** The trigger's own record, without the contradiction a bare "未触发" makes
 * when the server counted fires but carries no `lastFireAt`. */
const triggerUsage = (status: TriggerStatusView | undefined): string => {
  if (!status) return "无触发记录";
  const last = formatTime(status.lastFireAt);
  const fires = status.fires;
  if (last) return fires !== undefined ? `上次 ${last} · ${fires} 次` : `上次 ${last}`;
  if (fires !== undefined && fires > 0) return `已触发 ${fires} 次`;
  return "未触发";
};

function TriggerTable(props: { pluginId: string; triggers: TriggerSpecView[] }) {
  const statusOf = (triggerId: string): TriggerStatusView | undefined =>
    store.triggers().find((row) => row.id === triggerId);
  return (
    <View style={{ gap: space.xs }}>
      <If when={!!store.triggersError()}>
        <Text style={{ fontSize: typeScale.xs, color: color.warning }}>
          {`触发器状态不可读：${store.triggersError() ?? ""}`}
        </Text>
      </If>
      <Table bare accessibilityLabel={`${props.pluginId} 的触发器`}>
        <TableHeaderRow>
          <Th>
            <Text style={headText()}>触发器</Text>
          </Th>
          <Th width="26%">
            <Text style={headText()}>计划</Text>
          </Th>
        <Th width="26%">
          <Text style={headText()}>状态</Text>
        </Th>
      </TableHeaderRow>
      <TableBody>
        <Each of={props.triggers} key={(trigger) => trigger.id}>
          {(trigger) => (
            <TableBodyRow>
              <Td>
                <View style={{ gap: space.xxs }}>
                  <Text style={{ fontSize: typeScale.sm, color: color.foreground, numberOfLines: 1 }}>
                    {trigger().id}
                  </Text>
                  <If when={!!trigger().prompt}>
                    <Text
                      style={{
                        fontSize: typeScale["2xs"],
                        lineHeight: Math.round(typeScale["2xs"] * lineHeight.normal),
                        color: color.mutedForeground,
                        numberOfLines: 1,
                      }}
                    >
                      {trigger().prompt ?? ""}
                    </Text>
                  </If>
                </View>
              </Td>
              <Td width="26%">
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {[trigger().kind ?? "", trigger().schedule ?? ""].filter((part) => part.length > 0).join(" · ") ||
                    "—"}
                </Text>
              </Td>
              <Td width="26%">
                <View style={{ gap: space.xxs }}>
                  {/* A row of its own: a Badge in a column would stretch to the
                      cell's width (the pill hugs its label, never the column). */}
                  <View style={{ flexDirection: "row" }}>
                    <Badge
                      variant={trigger().enabled === false ? "secondary" : "success"}
                      label={trigger().enabled === false ? "停用" : "启用"}
                    />
                  </View>
                  <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground, numberOfLines: 1 }}>
                    {triggerUsage(statusOf(trigger().id))}
                  </Text>
                </View>
              </Td>
            </TableBodyRow>
          )}
        </Each>
      </TableBody>
      </Table>
    </View>
  );
}

// ---- one plugin -----------------------------------------------------------

/** The card's detail fold, per plugin: closed until asked for. */
const detailOpen = signal<Record<string, boolean>>({});

const detailShown = (id: string): boolean => detailOpen()[id] ?? false;

const toggleDetail = (id: string) => {
  const next = { ...detailOpen() };
  next[id] = !(next[id] ?? false);
  detailOpen.set(next);
};

/** The plugin under a name a reader can say: the id's dotted/dashed segments
 * read as words. The id itself is a detail. */
const pluginName = (id: string): string => displayNameOf(id.replace(/[._]/g, " ").trim());

/** One id or raw diagnostic line inside the detail fold: mono, selectable,
 * never a headline. */
function DetailText(props: { text: string; tone?: "muted" | "danger" }) {
  return (
    <Text
      style={{
        fontFamily: font.mono,
        fontSize: typeScale.xs,
        lineHeight: Math.round(typeScale.xs * lineHeight.normal),
        color: props.tone === "danger" ? color.danger : color.mutedForeground,
        userSelect: "text",
      }}
    >
      {props.text}
    </Text>
  );
}

// ---- the declared CLI capability tree --------------------------------------

function PluginCard(props: { plugin: () => PluginStatusView }) {
  const state = () => props.plugin().state ?? "unknown";
  const tools = () => props.plugin().tools ?? [];
  const hooks = () => props.plugin().hooks ?? [];
  const diagnostics = () => props.plugin().diagnostics ?? [];
  const triggers = () => props.plugin().triggers ?? [];
  const provides = () => props.plugin().provides;
  const cli = () => provides()?.cli ?? [];
  const detail = () => detailShown(props.plugin().id);

  /** The trigger surface in one phrase: how many, whether they are armed, and
   * when one last fired. */
  const triggerStatus = () => {
    if (triggers().length === 0) return "没有触发器";
    if (store.triggersError()) return "触发器状态不可读（需要 trigger.read）";
    const rows = triggers().map((trigger) => store.triggers().find((row) => row.id === trigger.id));
    const disabled = triggers().filter(
      (trigger, index) => trigger.enabled === false || rows[index]?.enabled === false,
    ).length;
    const lastFired = rows
      .filter((row): row is TriggerStatusView => !!row?.lastFireAt)
      .sort((a, b) => (a.lastFireAt ?? "").localeCompare(b.lastFireAt ?? ""))
      .pop();
    const stateText = disabled > 0 ? `${disabled} 个已停用` : "全部启用";
    const lastText = lastFired ? `上次 ${formatTime(lastFired.lastFireAt)}` : "尚未触发";
    return `触发器 ${triggers().length} 个 · ${stateText} · ${lastText}`;
  };
  const timeline = () => {
    const parts = [
      props.plugin().startedAt ? `启动 ${formatTime(props.plugin().startedAt)}` : "",
      props.plugin().stoppedAt ? `停止 ${formatTime(props.plugin().stoppedAt)}` : "",
    ].filter((part) => part.length > 0);
    return parts.join(" · ");
  };
  const outcome = () => {
    const row = browserOutcome();
    return row && row.id === props.plugin().id ? row : null;
  };
  return (
    <Card
      size="sm"
      testID={`plugin-${props.plugin().id}`}
      accessibilityLabel={`插件 ${pluginName(props.plugin().id)}`}
    >
      <CardHeader
        title={pluginName(props.plugin().id)}
        action={
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
            <Badge variant={pluginStateVariant(state())} label={pluginStateLabel(state())} />
            <Button
              testID={`plugin-open-${props.plugin().id}`}
              variant="outline"
              size="sm"
              icon="external"
              label={
                pluginHasRoute(props.plugin().id)
                  ? "打开"
                  : platform.idiom === "terminal"
                    ? "在浏览器打开"
                    : "打开"
              }
              accessibilityLabel={`打开插件 ${pluginName(props.plugin().id)}`}
              onPress={() => openPlugin(props.plugin().id)}
            />
          </View>
        }
      />
      <CardContent>
        {/* 主卡只说人话：版本、工具数、触发器状态。id、能力令牌与原始诊断在
            「详情」里。 */}
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <If when={!!props.plugin().version}>
            <Badge variant="outline" label={`v${props.plugin().version}`} />
          </If>
          <Badge variant="secondary" label={`${tools().length} 个工具`} />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{triggerStatus()}</Text>
        </View>

        {/* The terminal's browser hand-off: what openUrl answered, and — on a
            refusal — the address itself, clickable to try again. */}
        <If when={!!outcome()}>
          <View style={{ gap: space.xs }}>
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: outcome()?.ok ? color.success : color.danger,
              }}
            >
              {outcome()?.text ?? ""}
            </Text>
            <If when={outcome()?.ok === false}>
              <Button
                variant="link"
                size="sm"
                label={pluginUrl(props.plugin().id)}
                accessibilityLabel={`重新尝试打开 ${pluginUrl(props.plugin().id)}`}
                onPress={() => void openInBrowser(props.plugin().id, pluginUrl(props.plugin().id))}
              />
            </If>
          </View>
        </If>

        <Collapsible
          open={detail()}
          accessibilityLabel={`${pluginName(props.plugin().id)} 详情`}
          content={
            <View style={{ gap: space.md, paddingTop: space.sm }}>
            <View style={{ flexDirection: "row", gap: space["2xl"], flexWrap: "wrap" }}>
              <Fact label="插件 id" value={props.plugin().id} />
              <If when={!!props.plugin().version}>
                <Fact label="版本" value={props.plugin().version ?? ""} />
              </If>
              <If when={!!timeline()}>
                <Fact label="运行" value={timeline()} />
              </If>
            </View>
            <View style={{ flexDirection: "row", gap: space["2xl"], flexWrap: "wrap" }}>
              <Fact label="提供" value={(provides()?.tools ?? []).join(" · ") || "—"} />
              <Fact label="依赖" value={(props.plugin().requires ?? []).join(" · ") || "无"} />
              <Fact label="效果" value={(props.plugin().effects ?? []).join(" · ") || "—"} />
            </View>
            <If when={tools().length > 0}>
              <View style={{ gap: space.xxs }}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>工具</Text>
                <DetailText text={tools().join(" · ")} />
              </View>
            </If>
            <If when={hooks().length > 0}>
              <View style={{ gap: space.xxs }}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>钩子</Text>
                <DetailText text={hooks().join(" · ")} />
              </View>
            </If>
            <If when={triggers().length > 0}>
              <TriggerTable pluginId={props.plugin().id} triggers={triggers()} />
            </If>
            {/* The declared CLI capability tree: every command the plugin
                contributes below `keel`, with the risk attributes the manifest
                declares. This is the "能力树"面 — the same declaration --help
                and the agent tool face render. */}
            <If when={cli().length > 0}>
              <View style={{ gap: space.xxs }}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {`CLI 能力 ${cli().length} 条`}
                </Text>
                <Each of={cli()} key={(capability) => capability.path.join(" ")}>
                  {(capability) => <CliCapabilityRow capability={capability()} />}
                </Each>
              </View>
            </If>
            <If when={diagnostics().length > 0}>
              <View style={{ gap: space.xxs }}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>诊断</Text>
                <Each of={diagnostics()} key="index">
                  {(line) => <DetailText text={line()} tone="danger" />}
                </Each>
              </View>
            </If>
            </View>
          }
        >
          <CollapsibleTrigger
            testID={`plugin-detail-${props.plugin().id}`}
            label="详情"
            icon="file"
            expanded={detail()}
            onPress={() => toggleDetail(props.plugin().id)}
          />
        </Collapsible>
      </CardContent>
    </Card>
  );
}

// ---- the inventory --------------------------------------------------------

function Inventory() {
  const plugins = () => store.plugins()?.plugins ?? [];
  const tools = () => store.plugins()?.tools ?? [];
  // The display half of the server's authority: a missing key means the UI
  // offers no action (the server would answer 403); a 403 from the read itself
  // is the same state, not a generic load error.
  const canRead = () => can("plugin.read");
  const readForbidden = () => store.pluginsErrorStatus() === 403;
  // The builtin's own registry state, not a slogan: a registration or chunk
  // failure shows its code and a retry instead of "default enabled".
  const builtin = signal<BuiltinRouteState>(builtinRouteState());
  const refreshBuiltin = () => builtin.set(builtinRouteState());
  effect(() => {
    refreshBuiltin();
  });
  const builtinLabel = (): string => {
    switch (builtin().state) {
      case "ready":
        return "内置 · 默认启用";
      case "registration-failed":
        return "内置 · 注册失败";
      case "route-failed":
        return "内置 · 路由装载失败";
      case "unavailable":
        return "内置 · 当前目标不可用";
      default:
        return "内置 · 未注册";
    }
  };
  const retryBuiltin = () => {
    if (builtin().state === "route-failed") {
      void pluginSlots.reloadPlugin(OPEN_INTELLIGENT_PLUGIN_ID);
    } else {
      registerOpenIntelligentPlugin(pluginSlots);
    }
    refreshBuiltin();
  };
  return (
    <ScrollArea
      testID="plugins-scroll"
      accessibilityLabel="插件面"
      style={{ flex: 1, minHeight: 0 }}
      contentStyle={{ flexDirection: "column" }}
    >
      <View
        style={{
          width: "100%",
          maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
          alignSelf: "center",
          padding: space.xl,
          gap: space["2xl"],
        }}
      >
        {/* A client builtin, not an inventory row: it ships with this build and
            is enabled before the first render, so it stays visible while the
            server inventory loads, fails or is forbidden. */}
        <Card testID="plugins-open-intelligent">
          <CardHeader
            title="Open Intelligent 组件库"
            description="内置 UI 组件库 · 原生 NSH TSX · 不替换 Keel kit。"
            action={
              <Button
                testID="open-intelligent-open"
                variant="outline"
                size="sm"
                icon="spark"
                label="浏览组件"
                accessibilityLabel="浏览 Open Intelligent 组件库"
                disabled={builtin().state !== "ready"}
                onPress={() => openPlugin(OPEN_INTELLIGENT_PLUGIN_ID)}
              />
            }
          />
          <CardContent>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
              <Badge
                variant={
                  builtin().state === "ready"
                    ? "success"
                    : builtin().state === "registration-failed" || builtin().state === "route-failed"
                      ? "destructive"
                      : "warning"
                }
                icon={builtin().state === "ready" ? "check" : "alert"}
                label={builtinLabel()}
              />
              <Badge variant="secondary" label={`${UPSTREAM.ported} / ${UPSTREAM.addressed} ported`} />
              <Badge variant="warning" icon="alert" label={`${UPSTREAM.blocked} blocked`} />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {`${UPSTREAM.license} · ${UPSTREAM.commit}`}
              </Text>
            </View>
            <If when={builtin().state !== "ready"}>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                <Text style={{ flexShrink: 1, minWidth: 0, fontSize: typeScale.xs, color: color.warning }}>
                  {`${builtin().code ?? ""} ${builtin().reason ?? ""}`.trim()}
                </Text>
                <Button
                  testID="open-intelligent-retry"
                  variant="outline"
                  size="sm"
                  icon="refresh"
                  label={builtin().state === "route-failed" ? "重试装载" : "重试注册"}
                  onPress={retryBuiltin}
                />
              </View>
            </If>
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.mutedForeground,
              }}
            >
              逐组件浏览全部已移植条目、关键组件状态与 blocked 说明；同一份源码读取 Keel 的 solid-glass
              令牌。终端可读完整清单与关键组件示例，完整视觉目录在浏览器中查看。
            </Text>
          </CardContent>
        </Card>

        <Card testID="plugins-inventory">
          <CardHeader
            title="已装插件"
            description="插件在进程启动时装配；状态、能力与触发声明来自服务端清单。"
            action={
              <Button
                variant="ghost"
                size="sm"
                icon="refresh"
                label="刷新"
                accessibilityLabel="刷新插件清单"
                loading={store.pluginsLoading()}
                onPress={() => void store.loadPlugins()}
              />
            }
          />
          <CardContent>
            <If when={!canRead()}>
              <NoPermission action="读取插件" key="plugin.read" />
            </If>
            <If when={canRead() && readForbidden()}>
              <NoPermission action="读取插件" key="plugin.read" />
            </If>
            <If when={canRead() && !readForbidden() && !store.plugins() && !store.pluginsError()}>
              <InventorySkeleton />
            </If>
            <If when={canRead() && !readForbidden() && !!store.pluginsError()}>
              <LoadFailure
                text={store.pluginsError() ?? ""}
                onRetry={() => void store.loadPlugins()}
              />
            </If>
            <If when={canRead() && !readForbidden() && !!store.plugins()}>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {`${plugins().length} 个插件 · ${tools().length} 个工具`}
                </Text>
              </View>
              {/* Terminal degradation is explicit: the terminal renders chunk/data
                  contributions only; a plugin page, iframe or package surface needs
                  the browser. */}
              <If when={platform.idiom === "terminal"}>
                <View
                  testID="plugins-tui-note"
                  accessibilityLabel="终端渲染范围"
                  style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}
                >
                  <Icon name="alert" size={iconSize.sm} tint={color.warning} />
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                    终端只渲染随应用构建的 chunk / data；插件页面、iframe、签名包与运行时未打包的 chunk 需在浏览器中打开。
                  </Text>
                </View>
              </If>
              <If when={plugins().length === 0}>
                <Empty testID="plugins-empty" accessibilityLabel="没有已装配的插件">
                  <EmptyMedia icon="layers" />
                  <EmptyTitle label="没有已装配的插件" />
                  <EmptyDescription label="插件随进程启动装配；装配完成后刷新本页。" />
                </Empty>
              </If>
              <View style={{ gap: space.lg }}>
                <Each of={plugins()} key={(plugin) => plugin.id}>
                  {(plugin) => <PluginCard plugin={plugin} />}
                </Each>
              </View>
            </If>
          </CardContent>
        </Card>

        <Card testID="plugins-available">
          <CardHeader
            title="可装与更新"
            description="这里列出可以安装或更新的插件。"
          />
          <CardContent>
            <If when={!can("plugin.lifecycle.install")}>
              <NoPermission action="安装插件" key="plugin.lifecycle.install" />
            </If>
            <If when={can("plugin.lifecycle.install")}>
              <View style={{ gap: space.sm }}>
                <Text
                  style={{
                    fontSize: typeScale.sm,
                    lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                    color: color.mutedForeground,
                  }}
                >
                  安装/更新走服务端生命周期（durable 审批）；客户端不扫描本机目录。需要新插件时，
                  用创造模式生成并安装。
                </Text>
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                  <Button
                    testID="plugins-available-create"
                    variant="outline"
                    size="sm"
                    icon="spark"
                    label="去创造模式"
                    accessibilityLabel="打开创造模式并预填插件需求"
                    onPress={startCreation}
                  />
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                    已安装插件与更新状态以服务端清单为准。
                  </Text>
                </View>
              </View>
            </If>
          </CardContent>
        </Card>

        <Card testID="plugins-create">
          <CardHeader
            title="创造模式"
            description="用对话描述需要的插件：能力、依赖与触发方式先说清楚，再由对话产出清单与安装步骤。"
          />
          <CardContent>
            <If when={!can("plugin.invoke")}>
              <NoPermission action="创建插件" key="plugin.invoke" />
            </If>
            <If when={can("plugin.invoke")}>
              <Text
                style={{
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  color: color.mutedForeground,
                }}
              >
                生成、校验与安装都在对话里完成：catalog → scaffold → validate → 审批 → install；
                安装与卸载需要 plugin.lifecycle.* 权限。
              </Text>
              <If when={!can("plugin.lifecycle.install")}>
                <NoPermission action="安装生成的插件" key="plugin.lifecycle.install" />
              </If>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                <Button
                  testID="plugins-create-start"
                  icon="spark"
                  label="打开对话并预填"
                  accessibilityLabel="打开对话并预填插件需求"
                  onPress={startCreation}
                />
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                  只预填，不发送。
                </Text>
              </View>
            </If>
          </CardContent>
        </Card>
      </View>
    </ScrollArea>
  );
}

// ---- one plugin's page (web) ----------------------------------------------

/** The plugin's own page, carried by the platform's web view. The terminal
 * never reaches this component (`openPlugin` hands the address to the browser
 * there), so no web view is ever created in a terminal.
 *
 * The page is mounted only after its address answered 2xx: the route belongs to
 * keel-plugin-core and is not served yet, and a raw 404 inside the frame would
 * read as a broken app rather than as a missing dependency. */
function PluginPage(props: { id: string }) {
  // The hosted page's bridge fetches need a credential a WebView cannot
  // attach. Mint the `plugin:<id>` ticket and put it on the page URL; the
  // template's bridge calls carry it as a query parameter.
  const ticket = signal("");
  effect(() => {
    let live = true;
    cleanup(() => {
      live = false;
    });
    void store
      .webTicket(`plugin:${props.id}`)
      .then((value) => {
        if (live) ticket.set(value);
      })
      .catch(() => {
        /* local-only refuses the mint; the anonymous bridge is its policy */
      });
  });
  const url = () => appendWebTicket(pluginUrl(props.id), ticket());
  const state = () => pageProbe().state;
  const detail = () => {
    const probe = pageProbe();
    return probe.state === "missing" ? probe.detail : "";
  };
  return (
    <View style={{ flex: 1, minHeight: 0, padding: space.xl, gap: space.md }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Badge variant="outline" label="插件页面" />
        <Text
          style={{
            fontFamily: font.mono,
            fontSize: typeScale.xs,
            color: color.mutedForeground,
            userSelect: "text",
            numberOfLines: 1,
          }}
        >
          {pluginPath(props.id)}
        </Text>
        <View style={{ flex: 1 }} />
        <Button
          variant="ghost"
          size="sm"
          icon="refresh"
          label="重新检查"
          accessibilityLabel={`重新检查 ${pluginPath(props.id)}`}
          onPress={() => void probePluginPage(props.id)}
        />
      </View>

      {/* The surface slot: a package/iframe page a plugin contributes for its
          own surface. A package is an explicit unsupported face in this slice;
          an iframe is the legacy fallback. Nothing renders when the plugin
          contributes no surface. */}
      <PluginSurfaceSlot pluginId={props.id} />

      <If when={state() === "checking"}>
        <View style={{ gap: space.md }} accessibilityLabel="正在读取插件页面">
          <Skeleton width="46%" height={14} />
          <Skeleton lines={3} height={12} />
        </View>
      </If>

      <If when={state() === "missing"}>
        <Card
          testID="plugin-page-missing"
          accessibilityLabel="插件页面尚未提供"
          style={{
            gap: space.md,
            padding: space.lg,
            backgroundColor: color.warningTint,
            borderColor: alpha(color.warning, 0.3),
          }}
        >
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
            <Icon name="alert" size={iconSize.sm} tint={color.warning} />
            <Text
              style={{
                flex: 1,
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.foreground,
                userSelect: "text",
              }}
            >
              {`插件页面暂时不可用（${detail()}）。页面由插件自身提供，尚未接入。`}
            </Text>
          </View>
          <Text
            style={{
              fontFamily: font.mono,
              fontSize: typeScale.xs,
              color: color.mutedForeground,
              userSelect: "text",
            }}
          >
            {url()}
          </Text>
        </Card>
      </If>

      <If when={state() === "ready"}>
        <If
          when={!!webviewError()}
          else={
            <WebView
              testID={`plugin-webview-${props.id}`}
              src={url()}
              style={{
                flex: 1,
                minHeight: 0,
                borderRadius: radius.lg, ...corners(),
                borderWidth: 1,
                borderColor: color.border,
                backgroundColor: color.card,
              }}
              onError={(error) =>
                webviewError.set(error.code ? `${error.code}：${error.message}` : error.message)
              }
            />
          }
        >
          <Card
            testID="plugin-webview-error"
            accessibilityLabel="插件页面加载失败"
            style={{
              gap: space.md,
              padding: space.lg,
              backgroundColor: color.dangerTint,
              borderColor: alpha(color.danger, 0.3),
            }}
          >
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <Icon name="alert" size={iconSize.sm} tint={color.danger} />
              <Text
                style={{
                  flex: 1,
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  color: color.foreground,
                  userSelect: "text",
                }}
              >
                {webviewError() ?? ""}
              </Text>
            </View>
            <Text
              style={{
                fontFamily: font.mono,
                fontSize: typeScale.xs,
                color: color.mutedForeground,
                userSelect: "text",
              }}
            >
              {url()}
            </Text>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <Button
                variant="outline"
                size="sm"
                icon="refresh"
                label="重新检查"
                accessibilityLabel="重新检查插件页面"
                onPress={() => void probePluginPage(props.id)}
              />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                页面由插件自身提供。
              </Text>
            </View>
          </Card>
        </If>
      </If>
    </View>
  );
}

// ---- the native surface (no page route) -----------------------------------

/** Native shell: the hosted page (`/plugins/<id>`) belongs to the web page
 * host and is not served here. The app shows what the plugin itself
 * contributes as its settings/action surface (`keel.ui.surface`) and offers
 * the page address to the system browser; it never probes or frames a page it
 * cannot load. */
function PluginNativeSurface(props: { id: string }) {
  const plugin = () => store.plugins()?.plugins?.find((row) => row.id === props.id);
  const facts = () => {
    const row = plugin();
    if (!row) return "";
    return [
      row.version ? `v${row.version}` : "",
      `${(row.tools ?? []).length} 个工具`,
      `${(row.triggers ?? []).length} 个触发器`,
    ]
      .filter((part) => part.length > 0)
      .join(" · ");
  };
  return (
    <ScrollArea
      testID="plugin-native-surface"
      accessibilityLabel="插件原生表面"
      style={{ flex: 1, minHeight: 0 }}
      contentStyle={{ flexDirection: "column" }}
    >
      <View
        style={{
          width: "100%",
          maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
          alignSelf: "center",
          padding: space.xl,
          gap: space.lg,
        }}
      >
        <Card>
          <CardHeader
            title={pluginName(props.id)}
            description="原生壳不提供插件网页路由；这里显示插件声明的设置/动作表面。"
            action={
              <Badge
                variant={pluginStateVariant(plugin()?.state ?? "unknown")}
                label={pluginStateLabel(plugin()?.state ?? "unknown")}
              />
            }
          />
          <CardContent>
            <If when={!!facts()}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{facts()}</Text>
            </If>
            <PluginSurfaceSlot pluginId={props.id} />
          </CardContent>
        </Card>

        <Card testID="plugin-native-page-note">
          <CardHeader
            title="插件网页"
            description="插件页面由网页宿主提供；原生壳不加载它，也不探测一个不存在的路由。"
          />
          <CardContent>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
              <Button
                variant="outline"
                size="sm"
                icon="external"
                label="在浏览器打开"
                accessibilityLabel={`在浏览器打开插件 ${pluginName(props.id)} 的页面`}
                onPress={() => void openInBrowser(props.id, pluginUrl(props.id))}
              />
              <Text
                style={{
                  flexShrink: 1,
                  minWidth: 0,
                  fontFamily: font.mono,
                  fontSize: typeScale.xs,
                  color: color.mutedForeground,
                  numberOfLines: 1,
                  userSelect: "text",
                }}
              >
                {pluginUrl(props.id)}
              </Text>
            </View>
            <If when={browserOutcome()?.id === props.id}>
              <Text
                style={{
                  fontSize: typeScale.sm,
                  color: browserOutcome()?.ok ? color.success : color.danger,
                }}
              >
                {browserOutcome()?.text ?? ""}
              </Text>
            </If>
          </CardContent>
        </Card>
      </View>
    </ScrollArea>
  );
}

// ---- the page -------------------------------------------------------------

/** `/plugins` — the plugin face. `PluginsScreen` is the name the app root
 * expects (`web/App.tsx:341-346`). */
export function PluginsScreen() {
  // The inventory loads on entry, out of the effect's own turn (a mount-time
  // load writes its loading signals synchronously — the same rule the settings
  // page follows, `src/screens/settings.tsx:1935-1945`).
  effect(() => {
    if (store.mode() === "checking") return;
    const timer = setTimeout(() => void store.loadPlugins(), 0);
    cleanup(() => clearTimeout(timer));
  });

  effect(() => {
    readOrigin();
  });

  // The address bar says `/plugins` while this page shows (a deep link already
  // matches and the push is skipped). The plugin's own page keeps its address
  // in the web view — `/plugins/<id>` is the plugin server's route, not this
  // client's, so the app's URL never takes it over.
  effect(() => {
    navigate("/plugins");
  });

  return (
    <View
      testID="plugins-page"
      style={{ flex: 1, minWidth: 0, backgroundColor: color.background }}
    >
      <View
        testID="plugins-header"
        style={{
          height: WORKSPACE_SHELL_HEADER_HEIGHT_PX,
          flexShrink: 0,
          flexDirection: "row",
          alignItems: "center",
          gap: space.md,
          paddingHorizontal: space.xl,
          borderBottomWidth: 1,
          borderBottomColor: color.border,
        }}
      >
        <If
          when={!!openId()}
          else={
            <Button
              variant="ghost"
              size="sm"
              icon="chevron-left"
              label="返回工作区"
              accessibilityLabel="返回工作区"
              onPress={() => store.closeSettings()}
            />
          }
        >
          <Button
            variant="ghost"
            size="sm"
            icon="chevron-left"
            label="插件列表"
            accessibilityLabel="返回插件列表"
            testID="plugins-back"
            onPress={closePlugin}
          />
        </If>
        <Text
          style={{
            flexShrink: 1,
            fontSize: typeScale.base,
            fontWeight: weight.semibold,
            color: color.foreground,
            numberOfLines: 1,
          }}
        >
          {openId() ? pluginTitle(openId() ?? "") : "插件"}
        </Text>
        <If
          when={pluginHasRoute(openId() ?? "")}
          else={
            <Text
              style={{
                flex: 1,
                fontFamily: font.mono,
                fontSize: typeScale.xs,
                color: color.mutedForeground,
                numberOfLines: 1,
                userSelect: "text",
              }}
            >
              {pluginPath(openId() ?? "")}
            </Text>
          }
        >
          <Text
            style={{
              flex: 1,
              fontSize: typeScale.xs,
              color: color.mutedForeground,
              numberOfLines: 1,
            }}
          >
            原生路由 · chunk
          </Text>
        </If>
        <If when={!openId()}>
          {/* One generation marker per screen: it lives in the inventory card
              beside the counts it describes, not in the page chrome too. */}
          <View style={{ flex: 1 }} />
        </If>
      </View>
      <If when={openId()} else={<Inventory />}>
        {(id) => (
          <If
            when={pluginHasRoute(id())}
            else={
              <If when={pluginPageServedBy(platform.os)} else={<PluginNativeSurface id={id()} />}>
                <PluginPage id={id()} />
              </If>
            }
          >
            <PluginRouteSurface pluginId={id()} />
          </If>
        )}
      </If>
    </View>
  );
}
