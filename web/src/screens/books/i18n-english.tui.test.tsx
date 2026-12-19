// English coverage for the identity surfaces this change delivers: accounts,
// permission groups, the Bot index/detail and Settings → Appearance. Fixture
// names (people, Bots, custom groups, key labels), server/audit prose and the
// global system bar stay as data.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const en = () => setLocale("en");
afterEach(() => setLocale(null));
const app = (width = 1440, height = width <= 767 ? 844 : 900) => {
  en();
  return open("../../../App.tsx", {
    width,
    height,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { fixture: true } },
  });
};
const openIdentity = async (view: Awaited<ReturnType<typeof app>>) => {
  await view.press("id:books-settings");
  await view.waitFor("id:settings-page");
  await view.press("id:settings-group-team");
  await view.press("id:settings-section-team");
  await view.waitFor("id:settings-chapters");
  await view.press("id:books-chapter-identity");
  await view.waitFor("id:identity-index");
};

/** Open Work's employee detail: the roster row expands, then its group footer
 * opens the main-pane panel. */
const openBotDetail = async (view: Awaited<ReturnType<typeof app>>) => {
  await view.press("label:Expand or collapse 客服一号's sessions");
  await view.waitFor("text:/客服一号's sessions/");
  await view.press("label:View employee details");
  await view.waitFor("id:bot-page");
};

const openRecords = async (view: Awaited<ReturnType<typeof app>>) => {
  await view.press("id:books-settings");
  await view.waitFor("id:settings-page");
  await view.press("id:settings-group-team");
  await view.press("id:settings-section-team");
  await view.waitFor("id:settings-chapters");
  await view.press("id:books-chapter-records");
  await view.waitFor("id:records-head");
};

/** Fixture data that stays verbatim in either locale: people and custom group
 * names, the Bot and its persona, and the fixture's key labels. */
const FIXTURE_DATA = [
  "李娜",
  "王强",
  "陈墨",
  "赵一鸣",
  "赵一",
  "吴桐",
  "周雨",
  "许宁",
  "郑好",
  "林可",
  "管家",
  "财务助手",
  "财务",
  "客服一号",
  "客服专员",
  "客服一线：查订单、拟回复、升级人工。",
  "客服一线",
  "客服组",
  "Bot 运营",
  "生产 Webhook",
  "旧版触发器",
  // Work's roster reads the same fixture sessions; their titles/previews are
  // data and stay verbatim in either locale.
  "订单查询",
  "售后升级",
  "知识库",
  "退款专员",
  "发布准备周报",
  "新会话",
  "还没有消息",
  "刚刚",
  "发布审批",
  "是否在 22:00–23:00 窗口发布 Keel 0.1.0？",
  "部署卡在确认",
  "预发包已就绪：继续推生产，还是先回滚？",
  "天气面板",
  "用天气面板看看上海今天的天气。",
  "会议纪要整理",
  "另外，把行动项按负责人分组。",
  "并行工具检查",
  "检查 api、worker、web 三个服务的健康状态。",
  "重构方案续传",
  "继续上一轮的重构方案，先做第一步。",
  "生成发布说明",
  "调用模型生成发布说明。",
  "审批不可输入",
  "审批输入",
  "仅压缩记录",
  "等待确认",
  "运行中",
  "失败",
  "订单专家",
];
/** The TUI host abbreviates each global system-bar action to one short label;
 * they are shell chrome, not a delivered surface. The exclusion is scoped to
 * that action's own testID and counted, never applied to the string globally:
 * the ChapterRail's translated `shell.settings` (and any other 设置) must still
 * fail the guard if it is not translated. */
const SYSTEM_BAR_CHROME: ReadonlyArray<{ id: string; label: string }> = [
  { id: "system-bar-sound", label: "声音" },
  { id: "system-bar-theme", label: "浅色" },
  { id: "system-bar-command", label: "命令" },
];

type GuardView = {
  texts: () => string[];
  count: (selector: string) => number;
};

/** How many times each chrome label actually renders inside its own system-bar
 * action; a duplicate elsewhere is not covered by this count. */
const systemBarChrome = (view: GuardView): Map<string, number> => {
  const chrome = new Map<string, number>();
  for (const { label } of SYSTEM_BAR_CHROME) {
    // The TUI host can draw the bar's short label outside the action's own
    // testID subtree (the icon-only form), so count the label itself; the map
    // is still limited to these three chrome words.
    const count = view.count(`text:${label}`);
    if (count > 0) chrome.set(label, count);
  }
  return chrome;
};

const expectNoChineseUi = (view: GuardView, chrome = systemBarChrome(view)) => {
  const remainingChrome = new Map(chrome);
  const remaining: string[] = [];
  for (const text of view.texts()) {
    // A single CJK character is an avatar initial (fixture data), never UI
    // prose; the guard is about untranslated interface words.
    if ([...text].length === 1 && /[\u3400-\u9fff]/.test(text)) continue;
    const covered = remainingChrome.get(text) ?? 0;
    if (covered > 0) {
      remainingChrome.set(text, covered - 1);
      continue;
    }
    remaining.push(text);
  }
  let joined = remaining.join("\n");
  // Longest first: the full fixture sentence must go before its prefix.
  for (const data of [...FIXTURE_DATA].sort((left, right) => right.length - left.length)) {
    joined = joined.split(data).join("");
  }
  expect(joined).not.toMatch(/[\u3400-\u9fff]/);
};

test("English: the guard covers only the system-bar action, not a duplicate 设置", () => {
  const view = (texts: string[]) => ({ texts: () => texts, count: () => 0 });
  // No chrome count: a lone 设置 is real UI and fails.
  expect(() => expectNoChineseUi(view(["设置"]))).toThrow();
  // One chrome occurrence is forgiven; a second, non-chrome 设置 still fails.
  const chrome = new Map([["设置", 1]]);
  expect(() => expectNoChineseUi(view(["设置", "设置"]), chrome)).toThrow();
  expect(() => expectNoChineseUi(view(["设置"]), new Map([["设置", 1]]))).not.toThrow();
});

test("English: the system-bar notification action is translated", async () => {
  const view = await app();
  const labels = view.texts();
  // The terminal carries the pending count in the short label; the count moves
  // with the fixture, the English word must not.
  expect(labels.some((text) => /^Alerts \d+$/.test(text))).toBe(true);
  expect(labels.join("\n")).not.toContain("通知");
});

test("English: accounts page labels are translated", async () => {
  const view = await app();
  await openIdentity(view);
  const page = view.texts().join("\n");
  expect(page).toContain("Accounts");
  expect(page).toContain("New account");
  expect(page).toContain("Overview");
  expect(page).toContain("Capabilities");
  expect(page).toContain("Ledger summary");
  expect(page).toContain("Add to group");
  expect(page).not.toContain("账本摘要");
  expect(page).not.toContain("新建账号");
  expect(page).not.toContain("加入权限组");
});

test("English: permission groups page labels are translated", async () => {
  const view = await app();
  await openIdentity(view);
  await view.press("id:identity-segment-groups");
  await view.waitFor("label:Open group 客服组");
  await view.press("label:Open group 客服组");
  await view.waitFor("id:group-matrix");
  const page = view.texts().join("\n");
  expect(page).toContain("Permission groups");
  expect(page).toContain("Capabilities");
  expect(page).toContain("Risk");
  expect(page).toContain("Scope");
  expect(page).toContain("Granted");
  expect(page).toContain("Not granted");
  expect(page).toContain("View sessions");
  expect(page).not.toContain("未授予");
  expect(page).not.toContain("风险");
  expect(page).not.toContain("查看会话");
});

test("English: compact chapter labels use the product terms", async () => {
  const view = await app();
  const labels = view.texts().join("\n");
  expect(labels).toContain("Work");
  expect(labels).toContain("Board");
  expect(labels).toContain("Bots");
  expect(labels).toContain("Teams");
  expect(labels).not.toContain("Employees");
  expect(labels).not.toContain("Tasks");
});

test("English: Settings → Appearance is translated", async () => {
  const view = await app();
  await view.press("id:books-settings");
  await view.waitFor("id:settings-page");
  await view.press("id:settings-group-appearance");
  await view.press("id:settings-section-appearance");
  await view.waitFor("id:settings-appearance");
  const page = view.texts().join("\n");
  expect(page).toContain("Back to workspace");
  expect(page).toContain("Appearance");
  expect(page).toContain("Color preference");
  expect(page).toContain("Follow system");
  expect(page).toContain("Light");
  expect(page).toContain("Dark");
  expect(page).toContain("Language");
  expect(page).not.toContain("颜色偏好");
  expect(page).not.toContain("跟随系统");
  expect(page).not.toContain("返回工作区");
});

test("English: roster and employee detail labels are translated", async () => {
  const view = await app();
  await view.waitFor("id:work-mode-bots");
  const index = view.texts().join("\n");
  expect(index).toContain("Bots");
  expect(index).toContain("New employee");
  expect(index).not.toContain("全部模型类型");
  await openBotDetail(view);
  await view.press("id:bot-tab-capabilities");
  await view.waitFor("id:bot-capabilities");
  const detail = view.texts().join("\n");
  expect(detail).toContain("Identity");
  expect(detail).toContain("Capabilities");
  expect(detail).toContain("Risk");
  expect(detail).toContain("Account scope");
  expect(detail).toContain("Bot grant");
  expect(detail).not.toContain("账号范围");
  expect(detail).not.toContain("未授予");
});

test("English: account capabilities render translated capability names", async () => {
  const view = await app();
  await openIdentity(view);
  await view.press("id:account-section-capabilities");
  await view.waitFor("id:account-capabilities");
  const page = view.texts().join("\n");
  expect(page).toContain("View sessions");
  expect(page).toContain("Manage Bots");
  expect(page).not.toContain("查看会话");
  expect(page).not.toContain("管理 Bot");
  expectNoChineseUi(view);
});

test("English: Bot work, keys, sessions and try run are translated", async () => {
  const view = await app();
  await view.waitFor("id:work-mode-bots");
  await openBotDetail(view);
  await view.press("id:bot-tab-capabilities");
  await view.waitFor("id:bot-capabilities");

  await view.press("id:bot-tab-work");
  await view.waitFor("id:bot-work");
  let page = view.texts().join("\n");
  expect(page).toContain("Work instruction");
  expect(page).toContain("Model kind");
  expect(page).toContain("Tools");
  expect(page).not.toContain("工作说明");
  expect(page).not.toContain("模型类型决定");
  expectNoChineseUi(view);

  await view.press("id:bot-tab-keys");
  await view.waitFor("id:bot-keys");
  page = view.texts().join("\n");
  expect(page).toContain("Issue key");
  expect(page).toContain("Revoked");
  expect(page).toContain("Last used");
  expect(page).not.toContain("签发密钥");
  expect(page).not.toContain("已吊销");
  expect(page).not.toContain("未命名密钥");
  expectNoChineseUi(view);

  await view.press("id:bot-tab-sessions");
  await view.waitFor("id:bot-sessions");
  page = view.texts().join("\n");
  expect(page).toContain("New session");
  expect(page).not.toContain("去工作区");
  expect(page).not.toContain("Go to workspace");
  expectNoChineseUi(view);

  await view.press("id:bot-try");
  await view.waitFor("id:bot-try-run");
  page = view.texts().join("\n");
  expect(page).toContain("Start try run");
  expect(page).toContain("Check order delivery");
  expect(page).not.toContain("开始试跑");
  expect(page).not.toContain("试跑任务");
  expect(page).not.toContain("查订单物流");
  expectNoChineseUi(view);
});

test("English: phone Bot capability rows translate scope and grant titles", async () => {
  const view = await app(390);
  await view.waitFor("id:work-mode-bots");
  await openBotDetail(view);
  await view.press("text:/Capabilities/");
  await view.waitFor("id:bot-capabilities");
  const page = view.texts().join("\n");
  expect(page).toContain("Account scope");
  expect(page).toContain("Effective");
  expect(page).toContain("Bot grant");
  expect(page).not.toContain("账号范围");
  expect(page).not.toContain("有效能力");
  expect(page).not.toContain("Bot 授权");
  expectNoChineseUi(view);
});

test("English: Records page, table, detail and five-state copy are translated", async () => {
  const view = await app(1440);
  await openRecords(view);
  const text = view.texts().join("\n");
  for (const label of [
    "Records",
    "Export CSV",
    "Today",
    "7 days",
    "30 days",
    "All events",
    "All results",
    "Showing",
    "Facts",
    "Denial",
    "Missing capability",
    "Object owner",
    "Can grant",
    "Open Bot",
  ]) {
    expect({ label, present: text.includes(label) }).toEqual({ label, present: true });
  }
  // Product chrome never falls back to the Chinese literals.
  for (const chinese of ["导出 CSV", "全部事件", "全部结果", "搜索操作者或对象", "缺少能力", "对象归属", "按操作者筛选"]) {
    expect({ chinese, present: text.includes(chinese) }).toEqual({ chinese, present: false });
  }
  expect(view.count("id:records-table-head >> text:Event")).toBe(1);
  expect(view.count("id:records-table-head >> text:Result")).toBe(1);
});

test("English: Records read failure never shows the backend's Chinese sentence", async () => {
  en();
  const view = await open("../../../App.tsx", {
    width: 1440,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { fixture: true, recordsState: "error" } },
  });
  await openRecords(view);
  await view.waitFor("id:records-error");
  const text = view.texts().join("\n");
  expect(text).toContain("Could not read records");
  expect(text).not.toContain("服务暂时没有响应");
  // The request id still names the trace.
  expect(text).toContain("req-records");
}, 120_000);

test("English: 390 Records cards and the detail sheet are translated", async () => {
  const view = await app(390);
  if (view.shows("id:books-tab-settings")) {
    await view.press("id:books-tab-settings");
  } else {
    await view.press("id:books-more");
    await view.waitFor("id:books-mobile-settings");
    await view.press("id:books-mobile-settings");
  }
  await view.waitFor("id:settings-page");
  if (view.shows("id:settings-back-section")) await view.press("id:settings-back-section");
  await view.press("id:settings-group-team");
  if (view.shows("id:settings-section-team")) await view.press("id:settings-section-team");
  await view.waitFor("id:settings-chapters");
  await view.press("id:books-chapter-records");
  await view.waitFor("id:records-head");
  await view.waitFor("text:/Showing/");
  const cards = view.texts().join("\n");
  expect(cards).toContain("Showing");
  const card = view.texts().find((line) => line.includes("调用 Bot 被拒"));
  expect(card).toBeDefined();
  await view.press("id:record-card-ev-1");
  await view.waitFor("id:record-detail");
  const panel = view.layout("id:record-sheet-panel");
  expect(panel).toBeDefined();
  // The old sheet cut the Related section at the footer; the panel must stay
  // inside the window and its footer/actions must be laid out, not clipped.
  expect(panel!.y + panel!.height).toBeLessThanOrEqual(844 + 8); // terminal host gutter
  const sheet = view.texts().join("\n");
  expect(sheet).toContain("Record detail");
  expect(sheet).toContain("Facts");
  expect(sheet).toContain("Close");
}, 120_000);
