// Contract matrix (#717): every new page/composite wrapper mounts its REAL
// production screen over the fixture store, and every declared state renders a
// face distinct from the default — asserted through state-specific copy and
// testIDs, not merely "host mounted and not unsupported". A wrapper that
// ignores props.state and paints a look-alike default fails here.
import { expect, open, test } from "nsh/test";

const HOST = "../../preview-app.tsx";
const page = (previewEntry: string, previewState = "default", previewVariant?: string) =>
  open(HOST, {
    width: 1280,
    height: 1000,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { previewEntry, previewState, ...(previewVariant ? { previewVariant } : {}) } },
  });

type Marker = { readonly id?: string; readonly text?: string; readonly absentId?: string };
type StateCase = { readonly entry: string; readonly state: string; readonly variant?: string; readonly markers: readonly Marker[] };

const CASES: readonly StateCase[] = [
  // SettingsScreen: fixture store signals + scripted routes
  { entry: "SettingsScreen", state: "default", variant: "models", markers: [{ id: "provider-card-s2api" }, { text: "DeepSeek V4.1 Flash" }] },
  { entry: "SettingsScreen", state: "loading", variant: "models", markers: [{ id: "providers-loading" }, { absentId: "provider-card-s2api" }] },
  { entry: "SettingsScreen", state: "empty", variant: "models", markers: [{ text: "还没有默认模型" }, { text: "还没有 Provider" }, { absentId: "provider-card-s2api" }] },
  { entry: "SettingsScreen", state: "error", variant: "models", markers: [{ text: "模型配置不可用（示例错误）：无法连接服务。" }] },
  { entry: "SettingsScreen", state: "permission-denied", variant: "models", markers: [{ id: "settings-section-permission" }, { text: "需要 model.read 权限" }] },
  // BoardPage: queue/task/sync/automation + scripted BoardApi failure faces
  { entry: "BoardPage", state: "default", variant: "queue", markers: [{ text: "上线新的渠道对账任务" }, { text: "#798" }] },
  { entry: "BoardPage", state: "loading", variant: "queue", markers: [{ id: "board-queue-skeleton" }] },
  { entry: "BoardPage", state: "empty", variant: "queue", markers: [{ id: "board-queue-empty" }] },
  { entry: "BoardPage", state: "error", variant: "queue", markers: [{ id: "board-queue-error" }] },
  { entry: "BoardPage", state: "permission-denied", variant: "queue", markers: [{ id: "board-permission" }] },
  { entry: "BoardPage", state: "disabled", variant: "queue", markers: [{ id: "board-disabled" }] },
  // PluginsScreen
  { entry: "PluginsScreen", state: "default", variant: "aggregate", markers: [{ id: "plugin-demo.plugin" }, { text: "1 个插件 · 0 个工具" }, { absentId: "plugins-empty" }] },
  { entry: "PluginsScreen", state: "loading", variant: "aggregate", markers: [{ absentId: "plugin-demo.plugin" }, { absentId: "plugins-empty" }] },
  { entry: "PluginsScreen", state: "empty", variant: "aggregate", markers: [{ id: "plugins-empty" }, { text: "没有已装配的插件" }] },
  { entry: "PluginsScreen", state: "error", variant: "aggregate", markers: [{ id: "plugins-error" }, { text: "插件清单读取失败（示例错误）" }] },
  { entry: "PluginsScreen", state: "permission-denied", variant: "aggregate", markers: [{ id: "plugins-no-permission" }, { text: "plugin.read" }] },
  // IdentityChapter
  { entry: "IdentityChapter", state: "default", variant: "accounts", markers: [{ text: "共 11 个账号" }, { text: "李娜" }] },
  { entry: "IdentityChapter", state: "loading", variant: "accounts", markers: [{ id: "accounts-loading" }, { absentId: "accounts-error" }] },
  { entry: "IdentityChapter", state: "empty", variant: "accounts", markers: [{ text: "还没有人加入这台部署" }, { absentId: "identity-paper-loading" }] },
  { entry: "IdentityChapter", state: "error", variant: "accounts", markers: [{ id: "accounts-error" }, { text: "账号读取失败（示例错误）" }] },
  { entry: "IdentityChapter", state: "permission-denied", variant: "accounts", markers: [{ text: "查看账号" }, { text: "account.read" }] },
  // RecordsChapter
  { entry: "RecordsChapter", state: "default", variant: "ledger", markers: [{ text: "当前 12 条事件" }] },
  { entry: "RecordsChapter", state: "loading", variant: "ledger", markers: [{ id: "records-loading" }] },
  { entry: "RecordsChapter", state: "empty", variant: "ledger", markers: [{ id: "records-empty" }, { text: "当前 0 条事件" }] },
  { entry: "RecordsChapter", state: "error", variant: "ledger", markers: [{ id: "records-error" }, { text: "审计台账读取失败（示例错误）" }] },
  { entry: "RecordsChapter", state: "permission-denied", variant: "ledger", markers: [{ text: "audit.read" }] },
  { entry: "RecordsChapter", state: "disabled", variant: "ledger", markers: [{ id: "records-unavailable" }] },
  // TeamsChapter
  { entry: "TeamsChapter", state: "default", variant: "index", markers: [{ text: "客服一队" }, { text: "3 个团队" }] },
  { entry: "TeamsChapter", state: "loading", variant: "index", markers: [{ id: "teams-index-loading" }] },
  { entry: "TeamsChapter", state: "empty", variant: "index", markers: [{ id: "teams-index-empty" }, { text: "还没有团队" }] },
  { entry: "TeamsChapter", state: "error", variant: "index", markers: [{ id: "teams-index-error" }, { text: "没能读到团队列表" }] },
  { entry: "TeamsChapter", state: "permission-denied", variant: "index", markers: [{ id: "page-permission" }, { text: "team_bot.read" }] },
  // EmployeeDetailPanel
  { entry: "EmployeeDetailPanel", state: "default", variant: "identity", markers: [{ id: "bot-identity" }, { text: "归属者" }, { absentId: "bot-permission" }] },
  { entry: "EmployeeDetailPanel", state: "loading", variant: "identity", markers: [{ id: "bot-loading" }] },
  { entry: "EmployeeDetailPanel", state: "error", variant: "identity", markers: [{ id: "bot-error" }, { text: "没能读到这个 Bot" }] },
  { entry: "EmployeeDetailPanel", state: "permission-denied", variant: "identity", markers: [{ id: "bot-permission" }, { text: "bot.read" }] },
  { entry: "EmployeeDetailPanel", state: "default", variant: "capabilities", markers: [{ id: "bot-detail-tabs" }, { text: "能力" }, { absentId: "bot-loading" }] },
  // TeamRunPage
  { entry: "TeamRunPage", state: "default", variant: "run", markers: [{ id: "run-lanes" }, { text: "6 个节点 · 1 个失败" }] },
  { entry: "TeamRunPage", state: "loading", variant: "run", markers: [{ id: "run-loading" }] },
  { entry: "TeamRunPage", state: "empty", variant: "run", markers: [{ id: "run-empty" }, { text: "这次运行还没有可读的事件" }, { absentId: "run-loading" }, { absentId: "run-error" }] },
  { entry: "TeamRunPage", state: "error", variant: "run", markers: [{ id: "run-error" }, { text: "没能读到这次运行" }] },
  // CommandPalette
  { entry: "CommandPalette", state: "default", variant: "default", markers: [{ id: "command-palette" }, { text: "/compact" }] },
  { entry: "CommandPalette", state: "loading", variant: "default", markers: [{ id: "command-palette" }, { text: "命令：正在读取…" }] },
  { entry: "CommandPalette", state: "empty", variant: "default", markers: [{ text: "命令：当前会话没有可用命令" }] },
  { entry: "CommandPalette", state: "error", variant: "default", markers: [{ text: "命令：目录读取失败" }] },
  { entry: "CommandPalette", state: "disabled", variant: "default", markers: [{ absentId: "command-palette" }] },
  // SessionModelPicker
  { entry: "SessionModelPicker", state: "default", variant: "open", markers: [{ id: "session-model-picker" }] },
  { entry: "SessionModelPicker", state: "loading", variant: "open", markers: [{ id: "session-model-picker" }, { text: "DeepSeek V4.1 Flash" }] },
  { entry: "SessionModelPicker", state: "empty", variant: "open", markers: [{ id: "model-picker-empty" }, { text: "没有可执行的 Provider" }] },
  { entry: "SessionModelPicker", state: "error", variant: "open", markers: [{ id: "session-model-picker" }, { text: "真实模型暂不可用" }] },
  { entry: "SessionModelPicker", state: "disabled", variant: "open", markers: [{ absentId: "session-model-picker" }] },
  // ShareDialog
  { entry: "ShareDialog", state: "default", variant: "session", markers: [{ id: "share-dialog" }, { text: "已共享给" }] },
  { entry: "ShareDialog", state: "loading", variant: "session", markers: [{ text: "正在读取共享…" }] },
  { entry: "ShareDialog", state: "empty", variant: "session", markers: [{ id: "share-empty" }] },
  { entry: "ShareDialog", state: "error", variant: "session", markers: [{ id: "share-error" }, { text: "共享列表读取失败（示例错误）" }] },
  { entry: "ShareDialog", state: "permission-denied", variant: "session", markers: [{ id: "share-error" }, { text: "没有读取共享的权限" }] },
  // SandboxesSection
  { entry: "SandboxesSection", state: "default", variant: "tree", markers: [{ id: "settings-sandboxes-tree" }, { text: "设备 local" }] },
  { entry: "SandboxesSection", state: "loading", variant: "tree", markers: [{ id: "settings-sandboxes-loading" }] },
  { entry: "SandboxesSection", state: "empty", variant: "tree", markers: [{ id: "settings-sandboxes-empty" }] },
  { entry: "SandboxesSection", state: "error", variant: "tree", markers: [{ id: "settings-sandboxes-error" }] },
  { entry: "SandboxesSection", state: "permission-denied", variant: "tree", markers: [{ id: "settings-sandboxes-permission" }] },
  // ChatViewEmbed
  { entry: "ChatViewEmbed", state: "default", variant: "default", markers: [{ id: "conversation-list" }, { text: "把本周发布检查清单整理一下" }] },
  { entry: "ChatViewEmbed", state: "loading", variant: "default", markers: [{ id: "conversation-loading" }, { absentId: "conversation-list" }] },
  { entry: "ChatViewEmbed", state: "empty", variant: "default", markers: [{ id: "conversation-welcome" }] },
  { entry: "ChatViewEmbed", state: "error", variant: "default", markers: [{ id: "turn-error-banner" }, { text: "无法连接 Keel 服务（示例错误）" }] },
  { entry: "ChatViewEmbed", state: "disabled", variant: "default", markers: [{ id: "conversation-readonly" }, { absentId: "composer-dock" }] },
  // WorkspacePage
  { entry: "WorkspacePage", state: "default", variant: "workspace", markers: [{ id: "workspace-content" }, { id: "work-navigation-scroll" }, { id: "session-status-pane" }] },
  { entry: "WorkspacePage", state: "loading", variant: "workspace", markers: [{ id: "conversation-loading" }, { absentId: "conversation-list" }, { absentId: "work-load-error" }] },
  { entry: "WorkspacePage", state: "empty", variant: "workspace", markers: [{ text: "还没有会话" }, { absentId: "work-navigation-loading" }] },
  { entry: "WorkspacePage", state: "error", variant: "workspace", markers: [{ id: "work-load-error" }] },
  { entry: "WorkspacePage", state: "permission-denied", variant: "workspace", markers: [{ text: "暂无访问权限" }, { id: "work-permission" }] },
  // AuthGate
  { entry: "AuthGate", state: "default", variant: "login", markers: [{ id: "auth-notice" }, { text: "已退出登录（示例提示）" }, { id: "login-submit" }] },
  { entry: "AuthGate", state: "loading", variant: "login", markers: [{ id: "auth-loading" }, { text: "正在连接 Keel 服务…" }] },
  { entry: "AuthGate", state: "empty", variant: "login", markers: [{ id: "bootstrap-token" }, { text: "初始化部署" }] },
  { entry: "AuthGate", state: "disabled", variant: "login", markers: [{ id: "change-new" }, { text: "新密码" }] },
  { entry: "AuthGate", state: "error", variant: "login", markers: [{ id: "auth-offline" }, { text: "无法连接 Keel 服务（示例错误）" }] },
  { entry: "AuthGate", state: "permission-denied", variant: "login", markers: [{ id: "auth-denied" }, { text: "权限不足：这个账号不能使用网页登录" }] },
  // Default-variant surface for the route-only entries
  { entry: "SettingsFrame", state: "default", variant: "home", markers: [{ id: "settings-home" }] },
  { entry: "GonePage", state: "default", variant: "superagent", markers: [{ id: "board-gone" }] },
  { entry: "BooksChapterRoute", state: "default", variant: "identity", markers: [{ id: "identity-chapter" }] },
  { entry: "SessionStatusPane", state: "default", variant: "ready", markers: [{ id: "session-status-pane" }, { id: "session-status-state" }] },
  { entry: "SessionStatusPane", state: "loading", variant: "ready", markers: [{ id: "session-status-plugins-loading" }] },
  { entry: "SessionStatusPane", state: "empty", variant: "ready", markers: [{ id: "session-status-pane" }, { text: "还没有打开会话" }, { absentId: "session-status-state" }] },
  { entry: "SessionStatusPane", state: "error", variant: "ready", markers: [{ id: "session-status-plugins-error" }, { text: "插件信息暂不可用" }] },
  { entry: "AttachmentRow", state: "default", variant: "image", markers: [{ id: "preview-page-attachment" }, { id: "attachment-11111111-1111-4111-8111-111111111111" }] },
  { entry: "AttachmentRow", state: "loading", variant: "image", markers: [{ id: "attachment-state-loading" }] },
  { entry: "AttachmentRow", state: "empty", variant: "file", markers: [{ id: "attachment-11111111-1111-4111-8111-111111111111" }, { absentId: "attachment-state-loading" }] },
  { entry: "AttachmentRow", state: "error", variant: "image", markers: [{ id: "attachment-state-error" }, { text: "投影读取失败（示例错误）" }] },
  { entry: "AttachmentRow", state: "permission-denied", variant: "image", markers: [{ id: "attachment-state-forbidden" }] },
  { entry: "AttachmentRow", state: "disabled", variant: "image", markers: [{ id: "attachment-state-file-forbidden" }] },
];

test("page matrix: every declared state renders its own real face (copy/testIDs, no look-alike default)", async () => {
  const failures: string[] = [];
  for (const item of CASES) {
    const app = await page(item.entry, item.state, item.variant);
    await app.waitFor("id:preview-page-host", { timeout: 20_000 }).catch(() => {});
    const texts = app.texts().join("\n");
    if (!app.shows("id:preview-page-host")) { failures.push(`${item.entry}.${item.state}: preview host did not mount`); continue; }
    if (app.shows("id:preview-page-unsupported") || app.shows("id:preview-page-missing")) { failures.push(`${item.entry}.${item.state}: rendered UNSUPPORTED/missing instead of the declared face`); continue; }
    for (const marker of item.markers) {
      if (marker.id && !app.shows(`id:${marker.id}`)) failures.push(`${item.entry}.${item.state}: missing id:${marker.id}`);
      if (marker.absentId && app.shows(`id:${marker.absentId}`)) failures.push(`${item.entry}.${item.state}: id:${marker.absentId} should not render`);
      if (marker.text && !texts.includes(marker.text)) failures.push(`${item.entry}.${item.state}: missing text ${JSON.stringify(marker.text)} (saw ${texts.slice(0, 140).replace(/\n/g, "|")})`);
    }
  }
  expect(failures.join("\n")).toBe("");
}, 480_000);
