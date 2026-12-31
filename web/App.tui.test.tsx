// TUI verification: the same App.tsx on NSH's terminal host.
//
//   nsh test --target tui
//
// Each test opens the app on an in-memory terminal (the real TUI host, not a
// second UI): it finds views by their accessibility labels/test ids and reads
// the terminal's texts. The flows cover the change's TUI scenario: session
// list → open → type → reply → approve, plus guide/stop and the partial
// switch. The settings page and the session model picker (change
// keel-model-settings) are covered below against the fixture transport.
//
// The fixture is development-only (change keel-harness-shell, task X1): a test
// asks for it the way the TUI host does, in the launch parameters
// (`host.params.fixture === true`). Without them the app is offline, which is
// the product's real face.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { fixtureBotId } from "./src/data/fixture-identity";
import {
  mobileItem,
  moreButton,
  morePanelItem,
  openMoreSheet,
  openPrimaryNav,
  openSettings,
  primaryNavLabel,
  sidebarItem,
} from "./src/screens/shell-test-helpers";
import { openSettingsSection } from "./src/screens/settings-test-helpers";

setLocale("zh-CN");
const TITLE = (name: string) => `label:打开会话 ${name}`;

/** Open the flat Sessions projection so the existing conversation journeys keep
 * exercising the same shared session fixture after the IA change. */
const openApp = async (manualClock = false) => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    ...(manualClock ? { clock: {} } : {}),
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  return app;
};

/** The wide workspace (sidebar + conversation + right pane): the status pane's
 * deliverables/export entry only fits at ≥1024. */
const openWideApp = async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  return app;
};

/** Some approval actions return to the list themselves; only press Back while
 * the conversation is still open. */
const ensureSessionList = async (app: Awaited<ReturnType<typeof open>>) => {
  if (app.shows("id:session-list")) return;
  await app.press("label:返回会话列表");
  await app.waitFor("id:session-list");
};

/** Open Settings through NativeShell: the sidebar row on desktop, or the
 * phone More sheet (three daily tabs + More; Settings is in the sheet). */
const openPhoneSettings = async (app: Awaited<ReturnType<typeof open>>) => {
  await openSettings(app);
};

test("TUI: shared session stays in Sessions; mode bar replaces the source filters", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-bots");
  expect(app.texts()).not.toContain("发布准备周报");
  await app.press("id:work-mode-sessions");
  await app.waitFor("text:发布准备周报");
  expect(app.texts()).toContain("由 陈墨 共享");
  expect(app.shows("id:session-source-filter")).toBe(false);
  await app.waitFor("id:session-row-menu-demo-parked");
  await app.press("id:session-row-menu-demo-parked");
  await app.waitFor("text:置顶");
});

test("TUI: Project chip locates its older session and one press collapses the group", async () => {
  const app = await openApp();
  await app.waitFor("id:session-row-demo-parked");
  await app.press("id:session-row-demo-parked >> label:打开项目 发布准备");
  const project = "685a2d53-1111-4111-8111-685a2d53685a";
  await app.waitFor(`id:work-project-expanded-${project}`);
  await app.waitFor("id:session-row-located-demo-parked");
  expect(app.shows("id:session-row-demo-parked")).toBe(true);
  expect(app.shows("id:conversation-list")).toBe(false);
  // The project card can render before the whole session page has arrived;
  // the collapse affordance exists only once every session of the Bot group
  // (including the newest one) is loaded. Wait for it instead of racing it.
  await app.waitFor("text:收起");
  await app.press("text:收起");
  await app.waitFor("text:查看其余 1 条会话");
  await app.waitFor("id:session-row-demo-parked", { state: "gone" });
  await app.waitFor("id:session-row-located-demo-parked", { state: "gone" });
  expect(app.texts()).toContain("查看其余 1 条会话");
});

test("TUI: project creation explains that this host cannot render the icon", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });
  const botId = fixtureBotId("support");
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-projects");
  await app.waitFor("id:work-new-project");
  await app.press("id:work-new-project");
  await app.waitFor("text:项目说明");
  await app.waitFor(`id:project-member-${botId}`);
  await app.press(`id:project-member-${botId} >> role:checkbox`);
  await app.waitFor("text:1 位");
  await app.type("id:project-name", "项目成员旅程");
  // The TUI host has no offscreen canvas: the product keeps the text input but
  // disables the save and says why (identity icons must be rendered images).
  expect(app.enabled("id:project-create-submit")).toBe(false);
  await app.waitFor("id:project-logo-unavailable");
  expect(app.texts().join("\n")).toContain("当前宿主不支持生成图片图标");
});

test("TUI: waiting session row opens with its pending tool visible", async () => {
  const app = await openApp();
  await app.waitFor("id:session-row-demo-parked");
  await app.press("id:session-row-demo-parked");
  await app.waitFor("id:conversation-list");
  await app.waitFor("text:/预发包已就绪/");
  await app.waitFor("text:/1 个工具/");
  expect(app.texts()).toContain("等待确认");
  expect(app.texts()).not.toContain("工作中");
});

test("TUI: 空闲会话不前置投递模式；建议只预填，外观切换不丢草稿", async () => {
  const app = await openWideApp();
  await app.waitFor("id:session-row-demo-empty");
  await app.press("id:session-row-demo-empty");
  await app.waitFor("id:conversation-welcome");
  await app.waitFor("id:composer-input");
  expect(app.shows("id:composer-mode")).toBe(false);
  expect(app.texts()).toContain("新会话 · 刚刚");

  const suggestion = "先问我几句，再帮我梳理今天的优先事项";
  // Owner #604: the welcome rows are sg Suggestion; their per-item testIDs keep
  // `conversation-welcome-suggestion-N` and the accessible name is the row text.
  await app.press("id:conversation-welcome-suggestion-1");
  await app.waitFor(`text:/${suggestion}/`);
  expect(app.value("id:composer-input")).toBe(suggestion);
  expect(app.shows("id:conversation-welcome")).toBe(true);

  await app.press("id:native-sidebar >> label:切换到浅色主题");
  expect(app.value("id:composer-input")).toBe(suggestion);
  expect(app.shows("id:conversation-welcome")).toBe(true);
  await app.press("id:native-sidebar >> label:切换到深色主题");
  expect(app.value("id:composer-input")).toBe(suggestion);
});

test("TUI: 从设置·员工进入时强制回到 Bots 名单，即使上次停在 Projects", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-projects");
  await app.waitFor("id:work-projects-list");
  await openSettings(app);
  await app.waitFor("id:settings-page");
  await openSettingsSection(app, "team");
  await app.waitFor("id:settings-chapters");
  await app.press("id:settings-open-bots");
  await app.waitFor("id:work-bots-list");
  expect(app.shows("id:work-projects-list")).toBe(false);
  expect(app.texts()).toContain("客服一号");
});

test("TUI: 多员工租户的新建入口是名单行，不再有头部「新建」", async () => {
  const app = await openWideApp();
  // The header's eager "新建" is gone: Work lists every employee first.
  expect(app.shows("id:session-new")).toBe(false);
  await app.press("id:work-mode-bots");
  await app.press("label:展开或收起员工 客服一号 的会话");
  await app.waitFor("text:/客服一号 的会话/");
  await app.press("label:为 客服一号 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  expect(app.texts().join("\n")).toContain("会话会在你发出第一条消息时创建");
});

test("TUI: 打开草稿预取会话输入，关闭草稿后原样恢复", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:composer-input");
  await app.type("id:composer-input", "CONVERSATION-DRAFT-KEEP");
  expect(app.value("id:composer-input")).toBe("CONVERSATION-DRAFT-KEEP");
  await app.press("id:work-mode-bots");
  await app.waitFor("id:work-bots-list");
  await app.press("label:展开或收起员工 客服一号 的会话");
  await app.waitFor("text:/客服一号 的会话/");
  await app.press("label:为 客服一号 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  expect(app.value("id:composer-input")).toBe("");
  await app.press("id:work-draft-back");
  await app.waitFor("id:composer-input");
  await app.waitUntil(() => app.value("id:composer-input") === "CONVERSATION-DRAFT-KEEP");
  expect(app.value("id:composer-input")).toBe("CONVERSATION-DRAFT-KEEP");
});

test("TUI: 关闭草稿保留本 Bot 的输入，重新打开原样恢复", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-bots");
  await app.waitFor("id:work-bots-list");
  if (!app.texts().join("\n").includes("售后升级 的会话")) await app.press("label:展开或收起员工 售后升级 的会话");
  await app.waitFor("text:/售后升级 的会话/");
  await app.press("label:为 售后升级 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  await app.type("id:composer-input", "DRAFT-KEEP-ON-BACK");
  expect(app.value("id:composer-input")).toBe("DRAFT-KEEP-ON-BACK");
  await app.press("id:work-draft-back");
  await app.waitFor("id:work-mode-tabs");
  if (!app.texts().join("\n").includes("售后升级 的会话")) await app.press("label:展开或收起员工 售后升级 的会话");
  await app.press("label:为 售后升级 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  await app.waitUntil(() => app.value("id:composer-input") === "DRAFT-KEEP-ON-BACK");
  expect(app.value("id:composer-input")).toBe("DRAFT-KEEP-ON-BACK");
});

test("TUI: 草稿中从侧栏打开会话后，再开该 Bot 草稿保留输入", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-bots");
  await app.waitFor("id:work-bots-list");
  if (!app.texts().join("\n").includes("知识库 的会话")) await app.press("label:展开或收起员工 知识库 的会话");
  await app.waitFor("text:/知识库 的会话/");
  await app.press("label:为 知识库 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  await app.type("id:composer-input", "DRAFT-KEEP-ON-SESSION");
  await app.press("id:work-mode-sessions >> nth=0");
  await app.waitFor("id:session-list");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:composer-input");
  expect(app.shows("id:work-draft-page")).toBe(false);
  await app.press("id:work-mode-bots >> nth=0");
  await app.waitFor("id:work-bots-list");
  if (!app.texts().join("\n").includes("知识库 的会话")) await app.press("label:展开或收起员工 知识库 的会话");
  await app.waitFor("text:/知识库 的会话/");
  await app.press("label:为 知识库 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  await app.waitUntil(() => app.value("id:composer-input") === "DRAFT-KEEP-ON-SESSION");
  expect(app.value("id:composer-input")).toBe("DRAFT-KEEP-ON-SESSION");
});

test("TUI: 草稿章节往返后关闭，仍恢复首次打开前的对话输入", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-sessions >> nth=0");
  await app.waitFor("id:session-list");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:composer-input");
  await app.type("id:composer-input", "CONV-KEEP-DETOUR");
  await app.press("id:work-mode-bots >> nth=0");
  await app.waitFor("id:work-bots-list");
  if (!app.texts().join("\n").includes("管家 的会话")) await app.press("label:展开或收起员工 管家 的会话");
  await app.waitFor("text:/管家 的会话/");
  await app.press("label:为 管家 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  await openPrimaryNav(app, "teams");
  await app.waitFor("id:teams-index");
  await openPrimaryNav(app, "workspace");
  await app.waitFor("id:work-draft-page");
  await app.press("id:work-draft-back");
  await app.waitFor("id:composer-input");
  await app.waitUntil(() => app.value("id:composer-input") === "CONV-KEEP-DETOUR");
  expect(app.value("id:composer-input")).toBe("CONV-KEEP-DETOUR");
});

test("TUI: 草稿或详情打开时，外部打开会话会切回对话面", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:composer-input");
  // Draft open, then open the already-active session from the sidebar.
  await app.press("id:work-mode-bots");
  await app.waitFor("id:work-bots-list");
  await app.press("label:展开或收起员工 订单查询 的会话");
  await app.waitFor("text:/订单查询 的会话/");
  await app.press("label:为 订单查询 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  await app.press("id:work-mode-sessions >> nth=0");
  await app.waitFor("id:session-list");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:composer-input");
  expect(app.shows("id:work-draft-page")).toBe(false);
  // Detail open, then open a session from the sidebar.
  await app.press("id:work-mode-bots >> nth=0");
  await app.waitFor("id:work-bots-list");
  await app.press("label:展开或收起员工 客服一号 的会话");
  await app.waitFor("text:/客服一号 的会话/");
  await app.press("label:查看员工详情");
  await app.waitFor("id:bot-page");
  await app.press("id:work-mode-sessions >> nth=0");
  await app.waitFor("id:session-list");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:composer-input");
  expect(app.shows("id:bot-page")).toBe(false);
});

test("TUI: 无 session.read 时 Projects 仍可用，宽屏只渲染一份 Workspace 主导航", async () => {
  const app = await open("./App.tsx", {
    locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440,
    host: { params: { fixture: true, fixtureNavigationDeniedPermissions: ["session.read"] } },
  });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-bots >> nth=0");
  await app.waitFor("id:work-bots-list");
  expect(app.texts().filter((text) => text === "新建员工").length).toBe(1);
  await app.press("id:work-mode-projects >> nth=0");
  await app.waitFor("id:work-projects-list");
  expect(app.shows("id:work-permission")).toBe(false);
  expect(app.shows("id:projects-permission")).toBe(false);
  expect(app.texts().filter((text) => text === "新建员工").length).toBe(1);
});

test("TUI: 普通返回工作保留 Projects，只有名单入口强制 Bots", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1440, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("label:展开或收起员工 客服一号 的会话");
  await app.waitFor("text:/客服一号 的会话/");
  await app.press("label:查看员工详情");
  await app.waitFor("id:bot-page");
  await app.press("id:bot-collapse");
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-projects");
  await app.waitFor("id:work-projects-list");
  await openPrimaryNav(app, "teams");
  await app.waitFor("id:teams-index");
  await openPrimaryNav(app, "workspace");
  await app.waitFor("id:work-mode-tabs");
  await app.waitUntil(() => app.shows("id:work-projects-list"));
  expect(app.shows("id:work-bots-list")).toBe(false);
});

test("TUI: 会话列表 → 打开会话 → 输入 → 显示回复", async () => {
  const app = await openApp();
  expect(app.texts()).toContain("发布准备周报");
  expect(app.texts()).toContain("发布审批");
  // A4.4f: the connection state is on the settings page's account card now,
  // not in the session list's footer.
  expect(app.texts()).not.toContain("未连接");

  await app.press(TITLE("发布准备周报"));
  await app.waitFor("text:/本周发布准备已基本就绪/");
  await app.waitFor("text:/完成,/");

  await app.type("id:composer-input", "请给我一份发布检查清单");
  await app.press("label:发送");
  await app.waitFor("text:/已检查当前工作区/", { timeout: 10_000 });
  await app.waitFor("text:/下一步建议/");
});

test("TUI: 审批卡一键作答", async () => {
  const app = await openApp();
  await app.press(TITLE("发布审批"));
  await app.waitFor("text:需要你的确认");
  expect(app.texts()).toContain("推荐");
  await app.press("text:批准发布");
  await app.waitFor("text:/已确认/");
  await app.waitFor("text:/已记录你的选择/");
});

test("TUI: guide 等待与停止", async () => {
  const app = await openApp();
  await app.press(TITLE("会议纪要整理"));
  await app.waitFor("text:等待引导当前任务…");
  await app.press("text:引导");
  await app.type("id:composer-input", "把行动项按负责人分组，并标注截止日期。");
  await app.press("label:发送");
  await app.waitFor("text:等待引导当前任务…");
  await app.press("label:停止当前任务");
  await app.waitFor("text:/已停止/");
});

test("TUI: 逐字预览开关", async () => {
  const app = await openApp();
  // The token-level partial switch lives in the settings page's 通用 section
  // (change keel-harness-shell: the sidebar footer carries only the connection
  // badge — the workspace shows no switch). One switch, the store's one fact.
  await openPhoneSettings(app);
  await app.waitFor("id:settings-page");
  await openSettingsSection(app, "general");
  await app.waitFor("text:逐字预览 开");
  await app.press("id:settings-partials >> role:switch");
  await app.waitFor("text:逐字预览 关");
  expect(app.texts()).toContain("逐字预览 关");
});

test("TUI: 设置页——模型分区两层结构（默认卡 + provider 卡片）与读写重置", async () => {
  const app = await openApp();
  await app.press(TITLE("发布准备周报"));
  await app.waitFor("text:/本周发布准备已基本就绪/");

  // 工作区入口（窄屏在会话列表头部）→ 独立设置页（工作区不再是当前 shell）。
  await app.press("label:返回会话列表");
  await openPhoneSettings(app);
  await app.waitFor("text:当前默认模型");
  expect(app.texts()).toContain("部署默认");
  expect(app.texts().join("\n")).toContain("第 3 版");
  // The name the reader picks by, and the wire identity as the detail line.
  expect(app.texts()).toContain("DeepSeek V4.1 Flash · 高");
  expect(app.texts().join("\n")).toContain("s2api/deepseek-v4.1-flash");
  // 第一级是一个 provider 一张卡片：名字、状态徽标、模型 chips。
  expect(app.texts()).toContain("S2API");
  expect(app.texts()).toContain("A6API");
  expect(app.texts()).toContain("Anthropic");
  expect(app.texts()).toContain("已配置");
  expect(app.texts()).toContain("不可用");
  expect(app.shows("id:provider-card-s2api")).toBe(true);
  // 旧的超长滚动页（模型列表 / 服务商列表）已经消失。
  expect(app.texts()).not.toContain("模型列表");
  expect(app.texts()).not.toContain("服务商列表");

  // 第二级：点「配置」只编辑这一个 provider；字段回填后取消。
  await app.press("label:配置 S2API");
  await app.waitFor("id:provider-config-dialog");
  expect(app.value("id:provider-config-endpoint")).toBe("https://s2api.top/v1");
  await app.press("label:取消");
  await app.waitFor("id:provider-config-dialog", { state: "gone" });

  // 坏文档：400 的字段级 issues 原样呈现。原始文档在「高级」折叠里（spec：
  // 原始 JSON 只放折叠内），先展开再编辑。整份文档一次粘贴进去，正是一个
  // 读者从外部带回配置的方式；在 TUI 里分块 `type` 会让原生 caret 停在第一
  // 行的换行处，第二块就插进文档中间（host 的按键节奏，不是产品行为）。
  await app.press("label:原始配置文档");
  await app.waitFor("id:settings-raw-document");
  const enterRawDocument = async (text: string) => {
    await app.clear("id:settings-raw-document");
    await app.paste("id:settings-raw-document", { text });
    expect(app.value("id:settings-raw-document")).toBe(text);
  };
  // 保存的提示是底部右侧的 toast，六秒内盖住同一行的动作按钮；读者按下它
  // 自己的关闭按钮再继续（真实的提示交互，不是测试后门）。
  const dismissNotice = async () => {
    if (!app.shows("label:关闭提示")) return;
    await app.press("label:关闭提示");
    await app.waitFor("label:关闭提示", { state: "gone" });
  };
  await enterRawDocument(
    '{"schemaVersion":1,"providers":[{"id":"s2api","api":{"type":"openai-chat-completions","baseUrl":"https://s2api.top/v1"},"access":{"type":"api-key","env":"S2API_KEY"},"modelIds":["deepseek-v4.1-flash"]}],"selection":{"providerId":"s2api","modelId":"nope"}}',
  );
  await app.press("label:保存配置");
  await app.waitFor("text:/保存被拒绝/");
  expect(app.texts()).toContain("selection.modelId");
  expect(app.texts()).toContain("selection s2api/nope does not match any declared model");
  // 版本号没有被写走（失败的保存不留痕）。
  expect(app.texts().join("\n")).toContain("第 3 版");
  await dismissNotice();

  // 好文档：保存即生效，版本号 +1，来源变「已保存覆盖」。
  await enterRawDocument(
    '{"schemaVersion":1,"providers":[{"id":"s2api","api":{"type":"openai-chat-completions","baseUrl":"https://s2api.top/v1"},"access":{"type":"api-key","env":"S2API_KEY"},"modelIds":["deepseek-v4.1-flash"]}],"selection":{"providerId":"s2api","modelId":"deepseek-v4.1-flash","reasoningLevel":"low"}}',
  );
  await app.press("label:保存配置");
  await app.waitFor("text:/第 4 版/");
  expect(app.texts()).toContain("已保存覆盖");
  await app.waitFor("text:/DeepSeek V4\\.1 Flash · 低/");
  await dismissNotice();

  // 重置（两步）→ 回部署默认。
  await app.press("label:重置为部署默认");
  await app.waitFor("text:/重置会删除已保存的覆盖/");
  await app.press("label:确认重置");
  await app.waitFor("text:/已重置为部署默认/");
  expect(app.texts()).toContain("部署默认");
  await app.waitFor("text:/第 5 版/");

  // 分区导航：密钥（名字与时间，值不回显）与插件（清单/触发器）。桌面走
  // NativeShell 的分组二级列，手机会先回设置首页再用内容分组卡。
  await openSettingsSection(app, "secrets");
  await app.waitFor("text:写入 / 覆盖");
  expect(app.texts()).toContain("webhook-token");
  expect(app.texts()).toContain("secret:webhook-token");

  await openSettingsSection(app, "plugins");
  await app.waitFor("text:插件清单");
  expect(app.texts()).toContain("3 个工具 · 3 个插件");
  expect(app.texts()).toContain("keel.team");
  expect(app.texts()).toContain("demo.workflow");
  expect(app.texts()).toContain("start failed: listen tcp 127.0.0.1:0: permission denied");
  // 装载语义必须写清：插件在启动时装载，这里只看状态与控制触发。
  expect(app.texts()).toContain(
    "插件在进程启动时装载并与依赖一起装配；这里看状态与控制触发，不做代码级配置。",
  );

  // 手动触发触发器并看到结果。
  await app.press("label:手动触发 demo.workflow.daily");
  await app.waitFor("text:/触发结果/");

  // 插件页（独立路由 /plugins）：详情折叠里渲染 provides.cli 的能力树——
  // 每条命令带风险徽标、可重试标记、权限列表、可调用方与复制动作，声明即所见。
  await app.press("label:打开插件页");
  await app.waitFor("text:已装插件");
  await app.press("label:Demo Workflow 详情");
  await app.waitFor("text:/CLI 能力 2 条/");
  expect(app.texts()).toContain("keel workflow plan");
  expect(app.texts()).toContain("写入");
  expect(app.texts()).toContain("keel workflow status");
  expect(app.texts()).toContain("只读");
  expect(app.texts()).toContain("可重试");
  expect(app.texts().join("\n")).toContain("可调用：人工 · Bot");
  // 权限列表是 manifest 的 permissions 原样渲染（词汇开放，不做翻译）。
  expect(app.texts().join("\n")).toContain("权限：workflow.write");
  expect(app.texts().join("\n")).toContain("权限：workflow.read");

  // 复制动作可达：按下去不崩，平台自己给出的结果（已复制 / 当前平台不支持）
  // 就落在该命令行内，命令文字本身仍在屏幕上可选。
  await app.press("label:复制命令 keel workflow plan");
  await app.waitFor("text:/已复制到剪贴板|复制失败/");
  // The platform's own answer decides which branch ran; when it said the copy
  // happened, the command really is on the clipboard (the terminal host
  // implements Clipboard.writeText).
  if (app.texts().includes("已复制到剪贴板")) {
    expect(app.clipboard()).toBe("keel workflow plan");
  }
  // 返回工作区：工作区原样回来（会话列表仍在，原会话仍是打开状态——store 持有
  // activeId/engine，跨 shell 切换不丢；列表行回到会话即见到此前的内容）。
  await app.press("label:返回工作区");
  await app.waitFor("text:发布准备周报");
  await app.press(TITLE("发布准备周报"));
  await app.waitFor("id:composer-model-chip");
  await app.waitFor("text:/本周发布准备已基本就绪/");
}, 60_000);

test("TUI: 本会话模型选择器——选择/恢复默认与租户默认分开", async () => {
  const app = await openApp();
  await app.press(TITLE("发布准备周报"));
  await app.waitFor("text:/本周发布准备已基本就绪/");

  // 对话框内模型控件未选择时显示租户默认的展示名（打开会话时载入生效文档）：
  // header 不再有 chip（change keel-composer-model-context-access #745）。
  await app.waitFor("text:/DeepSeek V4\\.1 Flash · 高/");
  expect(app.shows("id:session-model-chip")).toBe(false);
  expect(app.shows("id:composer-model-chip")).toBe(true);
  await app.press("id:composer-model-chip");
  await app.waitFor("text:本会话当前");
  expect(app.texts()).toContain("租户默认");
  expect(app.texts()).toContain("DeepSeek V4.1 Flash · 高");
  // 主标签是展示名；裸 id 只作详情行（弹层内），不做主标签。
  expect(app.texts()).toContain("s2api/deepseek-v4.1-flash · 高");

  // 选择 claude-sonnet-5（fixture 里 anthropic 无凭据 → 不在选择器里）。
  expect(app.texts()).not.toContain("claude-sonnet-5");
  // 两个 provider 都声明了同名模型：选项按 provider 分组，取第一组。
  await app.press("label:选择模型 DeepSeek V4.1 Flash >> nth=0");
  await app.waitFor("text:本会话使用中");
  // 思考档：选择器内点「低」（两个 provider 同名模型的档位都叫「低」，取第一个）。
  await app.press("label:低 >> nth=0");
  await app.press("label:关闭");
  await app.waitFor("id:session-model-picker", { state: "gone" });
  expect(app.texts()).toContain("DeepSeek V4.1 Flash · 低");

  // 之后的输入携带该选择；输入本身不带任何模型文字。
  await app.type("id:composer-input", "用当前会话模型回一句话");
  await app.press("label:发送");
  await app.waitFor("text:/已收到/", { timeout: 10_000 });
  // The reply streams while the run is still active: the busy composer is one
  // terminal row taller (mode tabs + Stop), so the dock controls row shifts
  // when the run finishes. A press resolved mid-stream lands where the chip
  // no longer is, so wait for the run to settle before pressing it.
  await app.waitFor("id:composer-stop", { state: "gone", timeout: 10_000 });

  // 恢复默认：输入不再带选择（chip 回到租户默认）。
  await app.press("id:composer-model-chip");
  await app.waitFor("text:本会话当前");
  await app.press("label:恢复默认");
  await app.press("label:关闭");
  await app.waitFor("id:session-model-picker", { state: "gone" });
  expect(app.texts()).toContain("DeepSeek V4.1 Flash · 高");
});

test("TUI: 宽屏——模型 chip 在对话框内，header 不再重复模型", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1200, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  await app.press(TITLE("发布准备周报"));
  await app.waitFor("text:/本周发布准备已基本就绪/");

  // Wide: the composer dock's model control carries the model (the header
  // carries none, #745); the second toolbar line is the run-state word, not a
  // duplicate model line (S2-C moves both facts into NativeShell's
  // title/subtitle slots).
  expect(app.shows("id:session-model-chip")).toBe(false);
  expect(app.shows("id:composer-model-chip")).toBe(true);
  expect(app.texts().join("\n")).toContain("DeepSeek V4.1 Flash · 高");
  expect(app.shows("id:native-shell-title")).toBe(true);
  expect(app.shows("id:native-shell-subtitle")).toBe(true);
  // Exactly one model line: the composer control's own text (the desktop
  // subtitle is the run-state word, not a second copy of the model).
  expect(app.texts().filter((text) => text === "DeepSeek V4.1 Flash · 高").length).toBe(1);
});

test("TUI: 390px 单列——对话框模型 chip 与标题下模型行都在，状态词让位", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 390, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  await app.press(TITLE("发布准备周报"));
  await app.waitFor("text:/本周发布准备已基本就绪/");

  // Standard：header 不再有模型 chip（#745）；单列下 NativeShell 的副标题写出
  // 当前模型，对话框内的模型控件在 composer 里（绘图宿主 icon-only，终端保留文字）。
  expect(app.shows("id:session-model-chip")).toBe(false);
  expect(app.shows("id:composer-model-chip")).toBe(true);
  expect(app.shows("id:native-shell-title")).toBe(true);
  expect(app.shows("id:native-shell-subtitle")).toBe(true);
  // The readable model line lives in the subtitle; the composer model control
  // (icon-only on a drawn host, text on the terminal grid).
  expect(app.texts().filter((text) => text === "DeepSeek V4.1 Flash · 高").length).toBeGreaterThanOrEqual(1);
  // 单列：状态词让位，返回入口在场。
  expect(app.shows("label:返回会话列表")).toBe(true);
});

// The workspace-polish change (keel-workspace-polish) on the same fixture:
// titles never leak ids, a parked question is not "thinking", a failed turn
// carries its reason in a banner that can retry, and a suggestion only
// prefills the composer (never sends).
test("TUI: 打磨——不落裸 id/等待确认不是思考/错误横幅与重试/空态只预填", async () => {
  // 审批完成后 fixture 仍有定时投影；用官方时钟让点击与原生行挂载处于同一步，
  // 避免 wall-clock 定时器在 NSH 的 pick → native bounds 间替换目标行。
  const app = await openApp(true);
  const screen = () => app.texts().join("\n");

  // C1：行上是标题（未命名会话是「新会话 · 时间」）；屏幕上没有任何裸 session id。
  await app.waitFor("text:/新会话 · /");
  expect(screen()).not.toContain("demo-");
  expect(app.texts()).toContain("发布准备周报");
  // C2（列表侧）：停在未决问句上的会话带「等待确认」。
  expect(app.texts()).toContain("等待确认");

  // C2（对话侧）：等待 ≠ 思考——问句在场时对话自己说的是「等待确认」，
  // 段头不再自称「工作中」（等待态的工具行也不转圈：同一道 waiting 门）。
  await app.press(TITLE("发布审批"));
  await app.waitFor("text:需要你的确认");
  expect(app.texts()).toContain("等待确认");
  expect(app.texts()).not.toContain("工作中");
  await app.press("text:批准发布");
  await app.waitFor("text:/已确认/");

  // The pending-tool row is verified by its own isolated fixture test above;
  // keep this journey focused on approval, compression and failure states.

  // C3 的诚实性：没有已提交输入的回合（只剩压缩摘要）不给「重试」，
  // 也不渲染成助手空壳（只有压缩分隔条，没有 Keel 头）。
  await ensureSessionList(app);
  await app.press("id:session-row-demo-compact-only");
  await app.waitFor("text:/消息已压缩/");
  expect(app.shows("label:重试本回合")).toBe(false);
  expect(app.count("text:Keel")).toBe(0);

  // C6/C3：失败回合的横幅先说人话（原文收进详情），重试把同一输入再次提交。
  await ensureSessionList(app);
  await app.press(TITLE("生成发布说明"));
  await app.waitFor("text:这次运行失败了");
  expect(app.texts()).toContain("模型服务限流，约 30 秒后可重试。");
  expect(app.texts()).not.toContain("这次运行没有完成；原因与重试见失败横幅。");
  expect(app.texts().join("\n")).toContain("失败, 1.2s");
  expect(app.texts().join("\n")).not.toContain("upstream 429: rate limit exceeded (retry-after 30s)");
  // 原始 provider 串只在「详情」里，展开后全屏只出现一次（气泡不再复读）。
  await app.press("label:回合失败 >> label:详情");
  await app.waitFor("text:/upstream 429/");
  expect(app.texts().filter((text) => text.includes("upstream 429")).length).toBe(1);
  await app.press("label:回合失败 >> label:重试本回合");
  await app.waitFor("text:/已检查当前工作区/", { timeout: 15_000 });
  expect(app.texts()).not.toContain("这次运行失败了");

  // C8：空态建议只预填——草稿就是建议原文，且空态仍在（没有自动发送）。
  await app.press("label:返回会话列表");
  // The approval-prompt sessions also have no messages yet; open the fixture's
  // empty session by id instead of the now-ambiguous preview text.
  await app.press("id:session-row-demo-empty");
  await app.waitFor("text:从一件事开始");
  await app.press("id:conversation-welcome-suggestion-2");
  await app.waitFor("text:/把这段材料整理成清晰的行动项/");
  expect(app.value("id:composer-input")).toBe("把这段材料整理成清晰的行动项");
  expect(app.shows("id:conversation-welcome")).toBe(true);
});

// The global command palette (change keel-harness-shell, S2): Mod+K opens it
// over the workspace; its search field takes the keys at once (a bare key
// lands in the field — no press on it first); a row runs its action (the
// settings entry leaves the workspace for the settings page); Escape with an
// empty query closes the palette.
test("TUI: 命令面板——Mod+K 打开、焦点在搜索框、选中设置", async () => {
  const app = await openApp();
  await app.waitFor("id:native-shell-fill");

  await app.keyboard.press("mod+k");
  await app.waitFor("id:command-palette");

  // The field has the focus on open: a key pressed without addressing it is
  // the query (sg-v1.11.1 `Command.autoFocus`, forwarded by the adapter).
  await app.keyboard.press("s");
  expect(app.value("id:command-palette")).toBe("s");
  // The query filters: `settings` (the settings row's keyword) is the search
  // that leaves the settings entry, and pressing it runs `store.openSettings`.
  await app.type("id:command-palette", "ettings");
  await app.waitFor("text:打开设置");
  // Scoped to the palette: the session list's own header carries a settings
  // action with the same text, and the palette's row is the one being tested.
  await app.press("id:command-palette >> text:打开设置");
  await app.waitFor("text:当前默认模型");
});

test("TUI: delayed navigation projection renders its real loading state", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true, fixtureNavigationDelayMs: 800 } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-projects");
  await app.waitFor("id:work-navigation-loading");
  await app.waitFor("text:发布准备", { timeout: 10_000 });
});

test("TUI: Projects fixture navigation failure retries successfully", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true, fixtureNavigationFailOnce: true } } });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-projects");
  await app.waitFor("id:projects-error");
  expect(app.shows("id:projects-retry")).toBe(true);
  await app.press("id:projects-retry");
  await app.waitFor("text:发布准备");
  expect(app.shows("id:projects-error")).toBe(false);
});

test("TUI: Projects capability denial explains missing project.read", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, fixtureNavigationDeniedPermissions: ["project.read", "project.manage"] } },
  });
  await app.waitFor("id:work-mode-tabs");
  await app.press("id:work-mode-projects");
  await app.waitFor("id:projects-permission");
  expect(app.texts()).toContain("当前账号没有浏览项目的权限。请联系管理员授予「查看项目」后重试。");
});

test("TUI: a wide window without session.read keeps the roster and gates only sessions", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    host: {
      params: {
        fixture: true,
        fixtureNavigationDeniedPermissions: ["session.read", "project.read", "project.manage", "session.pin"],
      },
    },
  });
  await app.waitFor("id:native-shell-fill");
  await app.waitFor("id:work-roster-count", { timeout: 30_000 });
  // The mode is persisted; this test is about the roster, so name it.
  await app.press("id:work-mode-bots >> nth=0");
  await app.waitFor("id:work-bots-list");
  expect(app.texts()).toContain("客服一号");
  expect(app.shows("id:conversation-viewport")).toBe(false);
  expect(app.shows("id:native-shell-subtitle")).toBe(false);
  await app.press("id:work-mode-sessions >> nth=0");
  await app.waitFor("id:work-permission", { timeout: 30_000 });
  expect(app.texts()).toContain("当前账号没有查看工作区的权限。请联系管理员在团队权限中授予「查看会话」，然后重试。");
  expect(app.texts().join("\n")).toContain("session.read");
}, 120_000);

test("TUI: 命令面板——Esc 关闭", async () => {
  const app = await openApp();
  await app.waitFor("id:native-shell-fill");
  await app.keyboard.press("mod+k");
  await app.waitFor("id:command-palette");
  // The palette opens on an empty query: one Escape closes it (the native
  // command reports cancel; with a typed query its own view-level Escape
  // binding clears the query first — the file's header note).
  await app.keyboard.press("escape");
  await app.wait(150);
  expect(app.shows("id:command-palette")).toBe(false);
});

// change feat-mcp-apps-events P2.8: the terminal host must not mount a
// WebView for a tool result that carries an app binding. The text result and
// one readable capability line stay; the app's own frame has no view at all.
test("TUI: MCP app 结果——不挂 iframe，文本兜底与能力提示", async () => {
  const app = await openApp();
  await app.press(TITLE("天气面板"));
  await app.waitFor("text:/24°C/");

  // The call row is a lone tool (family「工具」): the activity group starts
  // collapsed (DESIGN-LANGUAGE-V2's reading column; `conversation.tui.test.tsx`
  // pins that default), so open the group, then expand the row to read the
  // result and the app slot's degradation line.
  await app.press("label:工具调用组");
  await app.press("label:工具 mcp");
  await app.waitFor("text:/此结果带交互界面；当前客户端以文本显示。|此部署未配置沙箱域/");
  if (app.texts().join("\n").includes("此部署未配置沙箱域")) {
    // A graphical headless host is not the terminal: the capability gate lets
    // the slot try to mount, and the fixture deployment has no sandbox origin,
    // so its one honest face is the source error plus the text result.
    await app.waitFor("text:/已回退为文本结果/");
  } else {
    // The spec's TUI rule: the app's title and document link stay readable.
    await app.waitFor("text:/\\/v1\\/mcp\\/apps\\/mcpapp_0123456789abcdef\\/view\\?v=/");
  }
  expect(app.texts()).toContain("上海 24°C 多云，湿度 62%");
  expect(app.shows("id:mcp-app-frame-call-mcp-app")).toBe(false);
  expect(app.shows("id:mcp-app-fallback-call-mcp-app")).toBe(false);
});

test("TUI: 设置页——检查点策略读取、收窄与恢复租户默认", async () => {
  const app = await openApp();
  await openPhoneSettings(app);
  await app.waitFor("id:settings-page");
  await openSettingsSection(app, "checkpoints");
  await app.waitFor("id:settings-checkpoint-section");
  await app.waitFor("id:settings-checkpoint-effective", { timeout: 15_000 });
  const initial = app.texts().join("\n");
  expect(initial).toContain("自动压缩 开");
  expect(initial).toContain("来源：租户默认");

  // A session can only narrow: requesting 10 checkpoints is clamped to the
  // tenant's 3 and the clamp is visible.
  await app.clear("id:settings-checkpoint-max");
  await app.paste("id:settings-checkpoint-max", { text: "10" });
  await app.press("id:settings-checkpoint-save");
  await app.waitFor("id:settings-checkpoint-narrowed", { timeout: 15_000 });
  // The save's finally block clears the busy flag after the response lands;
  // reset is disabled while it is set.
  await app.waitFor("id:settings-checkpoint-saving", { state: "gone", timeout: 15_000 });
  if (app.shows("label:关闭提示")) await app.press("label:关闭提示");
  const saved = app.texts().join("\n");
  expect(saved).toContain("来源：会话覆盖");
  // The request and the result are separate lines: the stored override says
  // 10, the effective policy keeps the tenant's 3.
  expect(saved).toContain("会话覆盖：最多 10 个");
  expect(saved).toContain("最多 3 个");
  expect(saved).toContain("最大检查点数：tenant maximum checkpoint count applies");

  // TUI degradation: the effective policy is one readable text sentence, not
  // only color/badges.
  expect(saved).toContain("自动压缩 开 · 手动压缩 开 · 保留 20000 tokens");

  // Clearing the override returns the tenant projection.
  await app.press("id:settings-checkpoint-reset");
  await app.waitFor("text:/来源：租户默认/", { timeout: 15_000 });
  expect(app.texts().join("\n")).toContain("会话覆盖：未设置（完全继承租户策略）");
}, 60_000);

test("TUI: 历史消息搜索——命中跨会话正文，点结果打开会话", async () => {
  const app = await openApp();
  await app.type("id:session-search", "发布准备");
  // The server read is debounced; the section appears when it lands.
  await app.waitFor("id:session-message-hits", { timeout: 15_000 });
  await app.waitFor("id:session-message-hit-demo-chat-1", { timeout: 15_000 });
  const hits = app.texts().join("\n");
  expect(hits).toContain("消息结果");
  expect(hits).toContain("发布准备周报");
  expect(hits).toContain("本周发布准备");

  await app.press("id:session-message-hit-demo-chat-1");
  await app.waitFor("text:/本周发布准备已基本就绪/", { timeout: 10_000 });
});

test("TUI: 交付物——清单里的路径/大小/哈希与一份预览", async () => {
  const app = await openWideApp();
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("text:/本周发布准备已基本就绪/", { timeout: 10_000 });
  await app.press("label:展开右侧状态栏");
  await app.waitFor("id:deliverables-section", { timeout: 15_000 });
  await app.waitFor("id:deliverable-row-src/composer.tsx", { timeout: 15_000 });
  const list = app.texts().join("\n");
  expect(list).toContain("交付物 · 工作区变更");
  expect(list).toContain("src/composer.tsx");
  expect(list).toContain("docs/release.md");
  expect(list).toContain("这些是会话文件清单里的写入");

  await app.press("id:deliverable-row-src/composer.tsx");
  await app.waitFor("id:deliverable-preview", { timeout: 15_000 });
  const preview = app.texts().join("\n");
  expect(preview).toContain("发布准备周报的输入组件");
  expect(preview).toContain("与引用一致");
});

test("TUI: 导出会话——一页有界消息复制到剪贴板", async () => {
  const app = await openWideApp();
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("text:/本周发布准备已基本就绪/", { timeout: 10_000 });
  await app.press("label:展开右侧状态栏");
  await app.waitFor("id:session-export", { timeout: 15_000 });
  await app.press("id:session-export");
  await app.waitFor("text:/已复制 \\d+ 条消息|这个部署没有提供会话导出|不能写入剪贴板/", {
    timeout: 15_000,
  });
});

test("TUI: NativeShell 一级导航——分组列表、设置末项，无自定义收起按钮", async () => {
  const app = await openWideApp();
  // NativeShell renders the grouped sidebar: 工作 / 任务 / 团队 under 导航 and
  // 设置 as the last group/item (railFooter is only a content slot).
  expect(app.shows("id:native-shell")).toBe(true);
  expect(app.shows("id:native-toolbar")).toBe(true);
  expect(app.shows("id:native-sidebar")).toBe(true);
  expect(app.shows(sidebarItem("workspace"))).toBe(true);
  expect(app.shows(sidebarItem("board"))).toBe(true);
  expect(app.shows(sidebarItem("teams"))).toBe(true);
  expect(app.shows(sidebarItem("settings"))).toBe(true);
});

test("TUI: 存储的收起偏好在 NativeShell 首帧前恢复", async () => {
  const app = await open("./App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1440,
    storage: { "keel:shell:primary-nav-collapsed": "1" },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell");
  // defaultCollapsed was read before NativeShell's first mount: the sidebar
  // starts collapsed, and S2-A does not fake a write-through toggle.
  expect(app.shows("id:native-sidebar")).toBe(false);
  expect(app.shows("id:native-toolbar")).toBe(true);
  expect(app.storage()["keel:shell:primary-nav-collapsed"]).toBe("1");
});

test("TUI: 手机一级导航是三 tab + 更多，设置与员工章节不再占一级", async () => {
  const app = await open("./App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 390, host: { params: { fixture: true } } });
  await app.waitFor("id:native-mobile-nav");
  for (const id of ["workspace", "board", "teams"] as const) {
    expect(app.shows(mobileItem(id))).toBe(true);
  }
  // 工作 / 任务 / 团队 + 更多 (4 cells); Settings lives in the More sheet.
  expect(app.shows(`id:native-mobile-nav >> label:${primaryNavLabel("settings")}`)).toBe(false);
  expect(app.shows(moreButton())).toBe(true);
  await openMoreSheet(app);
  expect(app.shows(morePanelItem("settings"))).toBe(true);
  expect(app.shows(morePanelItem("teams"))).toBe(true);
  await app.press(morePanelItem("board"));
  await app.waitUntil(() => !app.shows("id:native-more-panel"));
  expect(app.shows(mobileItem("board"))).toBe(true);
  await app.waitFor("text:任务队列", { timeout: 15_000 });
});
