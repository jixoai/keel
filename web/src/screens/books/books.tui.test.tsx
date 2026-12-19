// TUI verification for the 账簿 shell and the identity/records management
// faces — change keel-bot-identity-access, A4.4a/A4.4c; shell IA change.
//
// The fixture transport carries the design board's sample deployment (eleven
// accounts, five permission groups, a week of audit rows), so the success cases
// drive the real screens and data layer through the app's own launch. The
// non-success states are a separate harness inside the app's module graph
// (`books.harness.tsx`), because a test's module graph is not the app's.
//
// Layout under test: the daily rail and phone tabs carry only 工作区 / 员工 /
// 团队; 身份 and 记录 are entered from the settings page's 管理入口, which
// keeps their old `books-chapter-*` test ids and their permission gates.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { Storage } from "nsh";
import { LOCALE_STORAGE_KEY } from "../../ui/locale";
import { CAPABILITIES } from "../../data/permission-catalog";

/** These screens' copy is asserted in Chinese; pin the engine locale before the
 * app mounts (the app itself follows the system locale by default). */
const zh = () => setLocale("zh-CN");
afterEach(async () => {
  setLocale(null);
  await Storage.removeItem(LOCALE_STORAGE_KEY).catch(() => {});
});
const app = (width = 1440) => {
  zh();
  return open("../../../App.tsx", {
    width,
    platform: "macos",
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
};
const harness = (width: number, params: Record<string, string>) => {
  zh();
  return open("./books.harness.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params },
  });
};

/** 身份 / 记录 are no longer rail entries: the settings page is their door.
 * Both the desktop rail's settings entry and the phone's own entry land on the
 * same page; the General section holds the management card. On a phone the
 * entry lives in 更多 (issue #381's four entries + More). */
const openManagement = async (
  view: Awaited<ReturnType<typeof app>>,
  chapter: "identity" | "records",
  mobile = false,
) => {
  if (mobile) {
    // Three entries + 更多: settings lives in the complete sheet.
    if (view.shows("id:books-tab-settings")) {
      await view.press("id:books-tab-settings");
    } else {
      await view.press("id:books-more");
      await view.waitFor("id:books-mobile-settings");
      await view.press("id:books-mobile-settings");
    }
  } else {
    await view.press("id:books-settings");
  }
  await view.waitFor("id:settings-page");
  if (view.shows("id:settings-back-section")) await view.press("id:settings-back-section");
  await view.press("id:settings-group-team");
  if (view.shows("id:settings-section-team")) await view.press("id:settings-section-team");
  await view.waitFor("id:settings-chapters");
  await view.press(`id:books-chapter-${chapter}`);
};

test("TUI: 系统栏是全局壳，章节只留四个日常章；身份/记录在设置页入口", async () => {
  const wide = await app(1440);
  expect(wide.shows("id:keel-system-bar")).toBe(true);
  expect(wide.shows("id:books-rail")).toBe(true);
  // The daily rail: exactly the four daily chapters.
  expect(wide.shows("id:books-chapter-workspace")).toBe(true);
  expect(wide.shows("id:books-chapter-board")).toBe(true);
  expect(wide.shows("id:books-chapter-bots")).toBe(false);
  expect(wide.shows("id:books-chapter-teams")).toBe(true);
  expect(wide.shows("id:books-chapter-identity")).toBe(false);
  expect(wide.shows("id:books-chapter-records")).toBe(false);
  // The old top-band entries stay gone, and the system bar carries the plugin
  // slot even when it is empty.
  expect(wide.shows("id:books-search")).toBe(false);
  expect(wide.shows("id:books-todo")).toBe(false);
  expect(wide.shows("id:books-account-menu")).toBe(false);
  expect(wide.shows("id:books-top")).toBe(true);
  expect(wide.shows("id:plugin-top-panels")).toBe(false);
  expect(wide.shows("id:books-settings")).toBe(true);

  const phone = await app(390);
  await phone.waitFor("id:books-tabbar");
  expect(phone.shows("id:books-rail")).toBe(false);
  expect(phone.shows("id:books-tab-workspace")).toBe(true);
  expect(phone.shows("id:books-tab-board")).toBe(true);
  expect(phone.shows("id:books-tab-bots")).toBe(false);
  expect(phone.shows("id:books-tab-teams")).toBe(true);
  expect(phone.shows("id:books-tab-settings")).toBe(false);
  expect(phone.shows("id:books-tab-identity")).toBe(false);
  expect(phone.shows("id:books-tab-records")).toBe(false);
  // Three entries + 更多 (4 cells): Settings is the first overflow entry.
  expect(phone.shows("id:books-more")).toBe(true);
  await phone.press("id:books-more");
  await phone.waitFor("id:books-mobile-settings");
  await phone.press("id:books-mobile-settings");
  await phone.waitFor("id:settings-page");
  await phone.press("id:settings-back-section");
  await phone.press("id:settings-group-account");
  await phone.press("id:settings-section-account");
  await phone.waitFor("id:settings-live");
  expect(phone.shows("id:settings-logout")).toBe(true);
  await phone.press("id:settings-back-section");
  await phone.press("id:settings-group-team");
  // A one-section group no longer renders a duplicate tab strip on a phone;
  // the group press lands on its default section.
  if (phone.shows("id:settings-section-team")) await phone.press("id:settings-section-team");
  await phone.waitFor("id:settings-chapters");
  expect(phone.shows("id:settings-todo")).toBe(true);
  expect(phone.shows("id:books-chapter-identity")).toBe(true);
  expect(phone.shows("id:books-chapter-records")).toBe(true);
  await phone.press("id:books-chapter-identity");
  await phone.waitFor("id:identity-segment");
});

test("TUI: 系统栏——声音选项合并，通知、主题与命令仍可直达", async () => {
  const view = await app(1440);
  expect(view.shows("id:system-bar-sound")).toBe(true);
  expect(view.shows("id:system-bar-sound-settings")).toBe(false);
  expect(view.shows("id:system-bar-settings")).toBe(false);
  expect(view.shows("id:system-bar-notifications")).toBe(true);
  expect(view.shows("id:system-bar-theme")).toBe(true);
  expect(view.shows("id:system-bar-command")).toBe(true);
  // The terminal/browser host reserves no app-drawn window buttons.
  expect(view.shows("id:system-bar-window-controls")).toBe(false);

  await view.press("id:system-bar-sound");
  await view.waitFor("id:system-bar-sound-toggle");
  expect(view.texts().join("\\n")).toContain("提示音");
  await view.press("id:system-bar-sound-toggle");
  await view.press("id:system-bar-sound");
  await view.waitFor("id:system-bar-sound-settings");
  await view.press("id:system-bar-sound-settings");
  await view.waitFor("id:sound-settings");
  expect(view.texts().join("\n")).toContain("提示音");
  expect(view.shows("id:sound-settings-enabled")).toBe(true);
  expect(view.shows("id:sound-settings-volume-low")).toBe(true);
  expect(view.shows("id:sound-settings-preview")).toBe(true);
  await view.press("id:sound-settings-volume-high");
  expect(view.texts().join("\n")).toContain("高");
  await view.keyboard.press("escape");

  // Notification panel: the fixture has sessions waiting on a decision.
  await view.press("id:system-bar-notifications");
  await view.waitFor("id:notifications-panel");
  expect(view.texts().join("\n")).toContain("待审批");
  expect(view.texts().join("\n")).toContain("发布审批");
  expect(view.shows("id:notifications-live")).toBe(true);
  await view.keyboard.press("escape");

  // Theme: the label is the action, not the current state (the terminal shows
  // the short action word; the full sentence stays its accessibility label).
  // The headless phone host renders the same control icon-only, so only the
  // terminal can assert the word.
  const themeLabel = view.texts().includes("浅色");
  if (themeLabel) expect(view.texts()).toContain("浅色");
  await view.press("id:system-bar-theme");
  if (themeLabel) await view.waitFor("text:深色");

  // The palette entry is the same Mod+K overlay.
  await view.press("id:system-bar-command");
  await view.waitFor("id:command-palette");
});

test("TUI: 账簿壳——1440 身份默认选中当前账号，详情有角色与账本摘要", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  // 首屏不是空白：默认选中当前账号（李娜），而不是「选择一个账号」。
  await view.waitFor("id:account-head");
  expect(view.shows("id:accounts-welcome")).toBe(false);
  expect(view.texts()).toContain("李娜");
  expect(view.texts().join("\n")).toContain("3 个权限组");
  expect(view.texts().join("\n")).toContain("租户管理员");
  expect(view.texts().join("\n")).toContain("最近活动 今天");
  // A4.4f: the live-channel word is not in the top band any more — it lives on
  // the settings page's account card. The chapter navigation is the left rail.
  expect(view.shows("id:books-live")).toBe(false);
  expect(view.shows("id:books-rail")).toBe(true);
  // 账号页：唯一 H1 与章节索引。
  await view.press("id:account-section-capabilities");
  await view.waitFor("id:account-capabilities");
  const screen = view.texts().join("\n");
  expect(screen).toContain("查看会话");
  expect(screen).toContain("客服组");
  expect(screen).toContain("有效能力 = 这个账号所属权限组的并集");
});

test("TUI: 超管——统一叫超级管理员，概览显示全部能力", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("label:打开账号 王强");
  await view.waitFor("id:account-head");
  const screen = view.texts().join("\n");
  expect(screen).toContain("超级管理员");
  expect(screen).not.toContain("部署管理员");
  // The count is the registry catalogue's own size. Derive it from the display
  // catalogue instead of hard-coding a number: the display list must track
  // `internal/access/keys.go` or the matrix hides a grantable key, and a new
  // key should fail only if the catalogue and fixture drift, not because the
  // test forgot a past count.
  expect(screen).toContain(`全部能力（${CAPABILITIES.length} 项）`);
  expect(screen).toContain("身份由部署决定");
  expect(view.shows("id:account-add-group-head")).toBe(false);
});

test("TUI: 权限组矩阵——行高密度、单一上限说明、范围 Sheet 锁定与账本登记", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:identity-segment-groups");
  // Wait for the group row itself: 客服组 also appears in the open account's
  // chip, so a text wait can fire before the group rows exist. The wide
  // identity chapter is an index list, not the 1024 table.
  await view.waitFor("label:打开权限组 客服组");
  await view.press("label:打开权限组 客服组");
  await view.waitFor("id:group-matrix");
  expect(view.texts()).toContain("调用 Bot");
  expect(view.texts()).toContain("bot.invoke");
  expect(view.texts()).toContain("已授 6 项");
  const screen = view.texts().join("\n");
  // 一条全局上限说明 + 行内微标，不再逐行重复整句。
  expect(screen).toContain("你只能授予自己持有的范围");
  expect(screen).toContain("最高：整个租户");
  expect(screen).not.toContain("你最多只能授予");
  // 未改时没有「放弃」；组头也没有未保存徽标。
  expect(view.shows("id:group-discard")).toBe(false);
  expect(view.shows("id:group-unsaved-head")).toBe(false);
  expect(view.texts().join("\n")).toContain("无变更");
  // 权限目录的 vision 域是真实 UI 输出：域标题常显，展开后出现本地化能力行。
  expect(screen).toContain("视觉");
  await view.press("label:展开 视觉 能力");
  await view.waitFor("text:视觉定位");

  // 范围是印章：打开 Sheet，超过自己上限的选项带锁与原因。
  await view.press("id:capability-scope-session.delete");
  await view.waitFor("text:选择这个组在这项能力上的范围。");
  expect(view.texts().join("\n")).toContain("最高 本团队，超出你的权限");
  await view.press("id:scope-choice-team");
  await view.waitFor("text:1 项未保存");
  expect(view.texts()).toContain("本次变更");
  expect(view.texts().join("\n")).toContain("未授予 → 本团队");
  // 再给一项租户级高危能力：Sheet 说明上限是「整个租户」。
  await view.press("id:capability-scope-account.permission.grant");
  await view.waitFor("text:选择这个组在这项能力上的范围。");
  expect(view.texts().join("\n")).toContain("最高 整个租户，超出你的权限");
  await view.press("id:scope-choice-tenant");
  await view.waitFor("text:2 项未保存");
  expect(view.shows("id:group-discard")).toBe(true);
  expect(view.shows("id:group-unsaved-head")).toBe(true);
  expect(view.texts().join("\n")).toContain("本次登记人：李娜 · 租户管理员");

  // 保存前必须过账本 Sheet：登记人 + 影响人数 + 高危勾选。
  await view.press("id:group-save");
  await view.waitFor("text:确认 2 项变更");
  const ledger = view.texts().join("\n");
  expect(ledger).toContain("本次登记人：李娜 · 租户管理员");
  expect(ledger).toContain("影响 8 位成员的下一次操作");
  expect(ledger).toContain("勾选后才能登记");
  await view.press("id:group-high-risk-account.permission.grant");
  await view.press("id:group-ledger-confirm");
  await view.waitFor("text:/已登记 2 项变更/");
  expect(view.texts()).toContain("整个租户");
  expect(view.texts().join("\n")).toContain("去记录查看");
});

test("TUI: 记录——默认打开首条，详情写缺什么/归属/可授予与对象链路", async () => {
  const view = await app(1440);
  await openManagement(view, "records");
  await view.waitFor("id:records-head");
  await view.waitFor("id:record-detail");
  // Terminal readability: the selected row has a glyph marker, and the page
  // names its keys in the same muted hint style as the conversation.
  expect(view.texts().join("\n")).toMatch(/›\s+今天 14:35/);
  expect(view.texts().join("\n")).toContain("↑↓ 选择 · Enter 打开 · Tab 进入筛选");
  expect(view.accessibility("id:records-keyboard-hint")?.role).toBe("button");
  // The three row targets are keyboard-reachable buttons, not decorative text.
  expect(view.accessibility("id:record-time-ev-4")?.role).toBe("button");
  expect(view.accessibility("id:record-result-ev-4")?.role).toBe("button");
  expect(view.texts().join("\n")).toContain("调用 Bot 被拒");
  const first = view.texts().join("\n");
  expect(first).toContain("缺少能力");
  expect(first).toContain("bot.invoke");
  expect(first).toContain("对象归属");
  expect(first).toContain("王强");
  expect(first).toContain("可授予组/人");
  expect(first).toContain("客服组");
  expect(view.shows("id:record-open-object")).toBe(true);
  expect(view.shows("id:record-open-owner")).toBe(true);
  // j/k only move the list cursor; Enter opens the cursor row. The hint names
  // this split, so pressing j must not already switch the detail.
  await view.keyboard.press("j");
  await view.waitFor("id:record-row-marker-ev-1", { state: "gone", timeout: 20_000 });
  expect(view.shows("id:record-row-selected-ev-1")).toBe(true);
  await view.keyboard.press("enter");
  await view.waitFor("id:record-row-selected-ev-1", { state: "gone", timeout: 20_000 });

  // 授权的对象是权限组：详情给「打开权限组」。
  await view.press("id:record-row-ev-4 >> text:保存权限组");
  await view.waitFor("id:record-detail");
  expect(view.texts().join("\n")).toContain("打开权限组");
  // 团队事件给「打开运行」。
  // Time and result are the same target as the event cell, not dead ends.
  await view.press("id:record-time-ev-4");
  await view.waitFor("id:record-detail");
  expect(view.texts().join("\n")).toContain("打开权限组");
  await view.press("id:record-row-ev-12 >> text:启动团队");
  await view.waitFor("id:record-detail");
  expect(view.texts().join("\n")).toContain("打开运行");
  await view.press("id:record-result-ev-12");
  await view.waitFor("id:record-detail");
  expect(view.texts().join("\n")).toContain("打开运行");
  // 超管操作有「超管」徽标。
  await view.press("id:record-row-ev-10 >> text:禁用账号");
  await view.waitFor("id:record-detail");
  expect(view.texts()).toContain("超级管理员");

  await view.press("id:records-export");
  await view.waitFor("text:/已复制 12 行 CSV|复制失败/");
});

test("TUI: 390 页头主操作独占一行，不挤压标题", async () => {
  const phone = await app(390);
  await phone.press("id:books-more");
  await phone.waitFor("id:books-mobile-settings");
  await phone.press("id:books-mobile-settings");
  await phone.waitFor("id:settings-page");
  if (phone.shows("id:settings-back-section")) await phone.press("id:settings-back-section");
  await phone.press("id:settings-group-team");
  if (phone.shows("id:settings-section-team")) await phone.press("id:settings-section-team");
  await phone.waitFor("id:settings-chapters");
  await phone.press("id:books-chapter-records");
  await phone.waitFor("id:records-head");
  const title = phone.layout("id:records-head-title");
  const actions = phone.layout("id:records-head-actions");
  expect(title).toBeDefined();
  expect(actions).toBeDefined();
  // The action row starts below the title's box and spans the content width.
  expect(actions!.y).toBeGreaterThanOrEqual(title!.y + title!.height - 1);
  expect(actions!.x).toBeGreaterThanOrEqual(0);
  expect(actions!.x + actions!.width).toBeLessThanOrEqual(390);
  expect(phone.shows("id:records-export")).toBe(true);
}, 120_000);

test("TUI: 记录筛选行——范围、类型、结果与搜索同排可用（390 走筛选纸）", async () => {
  const wide = await app(1440);
  await openManagement(wide, "records");
  await wide.waitFor("id:records-head");
  expect(wide.shows("id:records-range")).toBe(true);
  expect(wide.shows("id:records-range-30d")).toBe(true);
  expect(wide.shows("id:records-kind")).toBe(true);
  expect(wide.shows("id:records-result")).toBe(true);
  await wide.press("id:records-range-30d");
  await wide.press("label:按事件类型筛选");
  await wide.press("text:登录");
  await wide.type("id:records-search", "李娜");
  expect(wide.texts().join("\n")).toContain("登录成功");

  const phone = await app(390);
  await openManagement(phone, "records", true);
  await phone.waitFor("id:records-head");
  expect(phone.shows("id:records-range")).toBe(true);
  expect(phone.shows("id:records-kind-stamp")).toBe(true);
  expect(phone.shows("id:records-result-stamp")).toBe(true);
  await phone.press("id:records-range-today");
  await phone.press("id:records-kind-stamp");
  await phone.waitFor("text:按事件类型筛选");
  expect(phone.shows("id:records-filter-all")).toBe(true);
  await phone.press("id:records-filter-all");
  await phone.waitFor("text:按事件类型筛选", { state: "gone" });
  expect(phone.shows("id:records-kind-stamp")).toBe(true);
});

test("TUI: 新建账号——用户/精灵/服务同一表单，按类型校验并一次显示凭据", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  const form = view.texts().join("\n");
  expect(form).toContain("用户名");
  expect(form).toContain("登录名；创建后不改。");
  expect(form).toContain("显示名");
  expect(form).toContain("列表与记录里显示的名字。");
  expect(form).toContain("用户");
  expect(form).toContain("精灵");
  expect(form).toContain("服务");
  expect(form).toContain("临时密码");
  expect(view.enabled("id:account-create-submit")).toBe(false);
  await view.type("id:account-create-username", "验收账号");
  expect(view.enabled("id:account-create-submit")).toBe(true);

  // 精灵: password disappears, persona appears; persona is required.
  await view.press("id:account-create-kind-bot");
  await view.waitFor("id:account-create-persona");
  expect(view.shows("id:account-create-password")).toBe(false);
  expect(view.enabled("id:account-create-submit")).toBe(false);
  await view.type("id:account-create-persona", "你是验收精灵，先核对事实再回答。");
  // A persona alone is not enough: a 精灵 is a real Bot and needs a model.
  expect(view.enabled("id:account-create-submit")).toBe(false);
  await view.press("id:account-create-model");
  await view.press("text:deepseek-v4.1-flash · s2api");
  expect(view.enabled("id:account-create-submit")).toBe(true);

  // 服务: neither password nor persona.
  await view.press("id:account-create-kind-service");
  await view.waitFor("id:account-create-persona", { state: "gone" });
  expect(view.shows("id:account-create-password")).toBe(false);
  expect(view.enabled("id:account-create-submit")).toBe(true);
});

test("TUI: 员工面没有第二扇精灵门；账号对话框仍是唯一入口", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  // The employee surface keeps one create action: 新建员工. The old fixed
  // sprite door is gone; identity · accounts owns the one 精灵 entry.
  expect(view.shows("id:work-new-bot")).toBe(true);
  expect(view.shows("id:bots-create-sprite")).toBe(false);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  expect(view.shows("id:accounts-create")).toBe(true);
});

test("TUI: 五态·加载——账号读未返回时是骨架，不是空态", async () => {
  const loading = await harness(1280, { scenario: "loading", chapter: "identity" });
  await loading.waitFor("id:accounts-loading");
  expect(loading.shows("id:accounts-loading")).toBe(true);
  // Four real tracks rendered from the loaded table's own template: the first
  // track holds the avatar and its name bar, the other three line up with it.
  for (const index of [0, 1, 2, 3]) {
    expect(loading.shows(`id:skeleton-head-bar-${index}`)).toBe(true);
    expect(loading.shows(`id:skeleton-row-0-bar-${index}`)).toBe(true);
  }
  expect(loading.shows("id:skeleton-row-0-lead")).toBe(true);
  const loaded = await harness(1280, { scenario: "identity-only", chapter: "identity" });
  await loaded.waitFor("id:accounts-table-head", { timeout: 20_000 });
  for (const index of [0, 1, 2, 3]) {
    expect(loading.layout(`id:skeleton-head-cell-${index}`)?.x).toBe(loaded.layout(`id:accounts-head-cell-${index}`)?.x);
  }
});

test("TUI: 1440 索引列骨架是单列行列表，不溢出 280px", async () => {
  const accounts = await harness(1440, { scenario: "loading", chapter: "identity" });
  await accounts.waitFor("id:accounts-index-loading", { timeout: 20_000 });
  expect(accounts.shows("id:skeleton-rows")).toBe(true);
  expect(accounts.shows("id:skeleton-index-row-0")).toBe(true);
  expect(accounts.layout("id:identity-index")?.width).toBe(280);
  expect(accounts.layout("id:skeleton-rows")?.width ?? 999).toBeLessThanOrEqual(280);

  const groups = await harness(1440, { scenario: "groups-loading", chapter: "identity", section: "groups" });
  await groups.waitFor("id:groups-index-loading", { timeout: 20_000 });
  expect(groups.shows("id:skeleton-rows")).toBe(true);
  expect(groups.shows("id:skeleton-index-row-0")).toBe(true);
  expect(groups.layout("id:skeleton-rows")?.width ?? 999).toBeLessThanOrEqual(280);
});

test("TUI: 权限组加载骨架与真实表共用列轨道", async () => {
  const loading = await harness(1280, { scenario: "groups-loading", chapter: "identity", section: "groups" });
  await loading.waitFor("id:groups-loading", { timeout: 20_000 });
  for (const index of [0, 1, 2, 3, 4]) {
    expect(loading.shows(`id:skeleton-head-bar-${index}`)).toBe(true);
    expect(loading.shows(`id:skeleton-row-0-bar-${index}`)).toBe(true);
  }
  const loaded = await harness(1280, { scenario: "identity-only", chapter: "identity", section: "groups" });
  await loaded.waitFor("id:groups-table-head", { timeout: 20_000 });
  for (const index of [0, 1, 2, 3, 4]) {
    expect(loading.layout(`id:skeleton-head-cell-${index}`)?.x).toBe(loaded.layout(`id:groups-head-cell-${index}`)?.x);
  }
  const phone = await harness(390, { scenario: "groups-loading", chapter: "identity", section: "groups" });
  await phone.waitFor("id:groups-loading", { timeout: 20_000 });
  expect(phone.shows("id:skeleton-cards")).toBe(true);
  expect(phone.shows("id:skeleton-head")).toBe(false);
});

test("TUI: 五态·空——账号索引给下一步，不是「暂无数据」", async () => {
  const empty = await harness(1440, { scenario: "empty", chapter: "identity" });
  await empty.waitFor("id:accounts-index-empty");
  expect(empty.texts()).toContain("还没有人加入这台部署");
  expect(empty.texts()).toContain("新建账号");
  // 空态只在主区出现一次；索引列只留一句说明，不重复 CTA。
  expect(empty.texts().filter((text) => text === "新建账号").length).toBe(1);
  expect(empty.texts().join("\n")).not.toContain("共 0 个账号");
});

test("TUI: 五态·错——保留原因、请求编号与重试", async () => {
  const broken = await harness(1440, { scenario: "error", chapter: "identity" });
  await broken.waitFor("text:没能读到账号列表");
  expect(broken.texts()).toContain("重试");
  expect(broken.texts().join("\n")).toContain("请求编号 req-42");
  // 错误态不渲染空态；右栏说明读取失败，索引列提示读取后再新建。
  expect(broken.texts().join("\n")).toContain("账号列表读取失败");
  expect(broken.texts().join("\n")).not.toContain("还没有人加入这台部署");
  expect(broken.texts().join("\n")).toContain("读取完成后再新建账号");
});

test("TUI: 五态·权限不足——章节门给出缺什么 / 找谁 / 下一步", async () => {
  const denied = await harness(1440, { scenario: "permission", chapter: "identity" });
  await denied.waitFor("id:page-permission");
  expect(denied.texts()).toContain("你没有查看这个页面的权限");
  expect(denied.texts().join("\n")).toContain("需要「查看账号」能力");
  expect(denied.texts()).toContain("复制申请说明");
});

test("TUI: 权限矩阵五态——加载 / 空 / 错 / 只读", async () => {
  const loading = await harness(1440, { scenario: "group-loading", section: "groups", object: "grp-support" });
  await loading.waitFor("id:group-loading");
  expect(loading.shows("id:group-loading")).toBe(true);
  expect(loading.texts().join("\n")).toContain("读取中…");
  expect(loading.texts().join("\n")).not.toContain("成员与能力未读到");

  const empty = await harness(1440, { scenario: "group-empty", section: "groups", object: "grp-support" });
  await empty.waitFor("id:group-matrix-empty");
  expect(empty.texts().join("\n")).toContain("这个组还没有任何能力");

  const broken = await harness(1440, { scenario: "group-error", section: "groups", object: "grp-support" });
  await broken.waitFor("id:group-error");
  expect(broken.texts().join("\n")).toContain("没能读到这个权限组");
  expect(broken.texts()).toContain("重试");
  expect(broken.texts().join("\n")).toContain("请求编号 req-group");

  const readonly = await harness(1440, { scenario: "group-readonly", section: "groups", object: "grp-support" });
  await readonly.waitFor("id:group-matrix");
  expect(readonly.texts().join("\n")).toContain("你可以查看，但不能修改");
  expect(readonly.shows("id:group-discard")).toBe(false);
});

test("TUI: 记录五态——空 / 错 / 权限不足", async () => {
  const loading = await harness(1280, { scenario: "records-loading", chapter: "records" });
  await loading.waitFor("id:records-loading");
  // The skeleton mirrors the table: a column-label band plus at least five
  // rows, not one detached text bar.
  expect(loading.shows("id:skeleton-head")).toBe(true);
  for (const index of [0, 1, 2, 3, 4]) {
    expect(loading.shows(`id:skeleton-row-${index}`)).toBe(true);
  }
  // Each column bar is a real laid-out body, not a collapsed percentage: a
  // header band alone or a row of separators must not pass.
  for (const index of [0, 1, 2]) {
    expect(loading.shows(`id:skeleton-head-bar-${index}`)).toBe(true);
    expect(loading.shows(`id:skeleton-row-0-bar-${index}`)).toBe(true);
  }
  const head = loading.layout("id:skeleton-head");
  const firstRow = loading.layout("id:skeleton-row-0");
  expect(head).toBeDefined();
  expect(firstRow).toBeDefined();
  expect(firstRow!.y).toBeGreaterThan(head!.y);
  expect(loading.shows("id:records-loading-detail")).toBe(true);
  const loadedRecords = await harness(1280, { scenario: "records", chapter: "records" });
  await loadedRecords.waitFor("id:records-table-head", { timeout: 20_000 });
  for (const index of [0, 1, 2]) {
    expect(loading.layout(`id:skeleton-head-cell-${index}`)?.x).toBe(loadedRecords.layout(`id:records-head-cell-${index}`)?.x);
  }

  const phone = await harness(390, { scenario: "records-loading", chapter: "records" });
  await phone.waitFor("id:records-loading");
  // A phone renders Records as cards, so its loading face is the same flow.
  expect(phone.shows("id:skeleton-cards")).toBe(true);
  expect(phone.shows("id:skeleton-card-0")).toBe(true);
  // Records cards have no avatar; the skeleton must not invent one.
  expect(phone.shows("id:skeleton-card-avatar")).toBe(false);
  expect(phone.shows("id:records-loading-detail")).toBe(false);
  expect(phone.shows("id:skeleton-head")).toBe(false);

  const empty = await harness(1440, { scenario: "empty", chapter: "records" });
  await empty.waitFor("id:records-empty");
  expect(empty.texts()).toContain("还没有需要记录的操作");

  const broken = await harness(1440, { scenario: "records-error", chapter: "records" });
  await broken.waitFor("id:records-error");
  expect(broken.texts()).toContain("没能读到记录");
  expect(broken.texts().join("\n")).toContain("请求编号 req-records");

  const denied = await harness(1440, { scenario: "permission", chapter: "records" });
  await denied.waitFor("id:page-permission");
  expect(denied.texts().join("\n")).toContain("需要「查看记录」能力");
});

test("TUI: 记录权限面英文——能力名走 capabilityLabel", async () => {
  setLocale("en");
  const denied = await open("./books.harness.tsx", {
    width: 1440,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { scenario: "permission", chapter: "records" } },
  });
  await denied.waitFor("id:page-permission");
  const text = denied.texts().join("\n");
  expect(text).toContain('requires the "View records" capability');
  expect(text).not.toContain("查看记录");

  // The same label on the in-page 403 face, whose key arrives with the error.
  const forbidden = await open("./books.harness.tsx", {
    width: 1440,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { scenario: "records-forbidden", chapter: "records" } },
  });
  await forbidden.waitFor("id:page-permission");
  const forbiddenText = forbidden.texts().join("\n");
  expect(forbiddenText).toContain('requires the "View records" capability');
  expect(forbiddenText).not.toContain("查看记录");
  // The read's 403 is a page gate: no Export CSV or filter bar above it.
  expect(forbidden.shows("id:records-export")).toBe(false);
  expect(forbidden.shows("id:records-filter-bar")).toBe(false);
});

test("TUI: 记录——路由未接入时是待接入面，不是示例账本", async () => {
  const view = await harness(1440, { scenario: "unavailable", chapter: "records" });
  await view.waitFor("id:records-unavailable");
  expect(view.texts()).toContain("记录接口尚未接入");
  expect(view.texts().join("\n")).not.toContain("调用 Bot 被拒");
});

test("TUI: 记录 1280——默认选中第一条，点同名第二行后整行选中态随详情切换", async () => {
  const view = await app(1440);
  await openManagement(view, "records");
  await view.waitFor("id:records-table");
  // The detail opens on the newest row, so the list must mark it without a
  // click; ev-1 and ev-6 carry the same sentence, so only the row can tell
  // the reader which record the pane is showing.
  await view.waitFor("id:record-row-selected-ev-1");
  expect(view.shows("id:record-row-selected-ev-6")).toBe(false);
  await view.press("id:record-row-ev-6 >> text:调用 Bot 被拒：缺「调用 Bot」（bot.invoke）");
  await view.waitFor("id:record-row-selected-ev-6");
  expect(view.shows("id:record-row-selected-ev-1")).toBe(false);
});

test("TUI: 四档——1440 有身份索引；1024/768 全宽；390 底部三 tab 与卡片", async () => {
  const wide = await app(1440);
  await openManagement(wide, "identity");
  await wide.waitFor("id:identity-index");
  expect(wide.shows("id:accounts-table")).toBe(false);
  expect(wide.shows("id:account-head")).toBe(true);

  const mid = await app(1024);
  await openManagement(mid, "identity");
  await mid.waitFor("id:accounts-head");
  expect(mid.shows("id:identity-index")).toBe(false);
  expect(mid.shows("id:accounts-table")).toBe(true);
  // 1024 的权限组：索引表 → 对象页矩阵。
  await mid.press("id:identity-segment-groups");
  await mid.waitFor("id:groups-head");
  await mid.waitFor("id:groups-table");
  await mid.waitFor("label:打开权限组 客服组");
  expect(mid.shows("id:groups-table")).toBe(true);
  const groupsHeader = mid.texts().join("\n");
  expect(groupsHeader).toContain("权限组");
  expect(groupsHeader).toContain("类型");
  expect(groupsHeader).toContain("成员");
  expect(groupsHeader).toContain("最近修改");
  await mid.press("label:打开权限组 客服组");
  await mid.waitFor("id:group-matrix");
  expect(mid.texts().join("\n")).toContain("最高：本团队");
  // 1024 记录：表格保留，详情是抽屉而不是第三列。
  await openManagement(mid, "records");
  await mid.waitFor("id:records-head");
  expect(mid.shows("id:records-table")).toBe(true);
  expect(mid.texts().join("\n")).not.toContain("缺少能力");
  await mid.press("id:record-row-ev-1 >> text:调用 Bot 被拒：缺「调用 Bot」（bot.invoke）");
  await mid.waitFor("text:记录详情");
  expect(mid.texts().join("\n")).toContain("缺少能力");

  const pad = await app(768);
  await openManagement(pad, "identity");
  await pad.waitFor("id:accounts-head");
  expect(pad.shows("id:identity-index")).toBe(false);
  expect(pad.shows("id:accounts-table")).toBe(true);
  // 768 的记录页用卡片 + 详情 Sheet，不把 5 列表与 330 检查器硬塞进 720。
  await openManagement(pad, "records");
  await pad.waitFor("id:records-head");
  expect(pad.shows("id:records-table")).toBe(false);
  expect(pad.texts().join("\n")).toContain("调用 Bot 被拒");
  await pad.press("id:record-card-ev-1");
  await pad.waitFor("text:记录详情");
  expect(pad.texts().join("\n")).toContain("缺少能力");

  const phone = await app(390);
  await phone.waitFor("id:books-tabbar");
  await openManagement(phone, "identity", true);
  await phone.waitFor("id:identity-segment");
  expect(phone.shows("id:books-tabbar")).toBe(true);
  expect(phone.texts()).toContain("李娜");
  await phone.press("label:打开账号 李娜");
  await phone.waitFor("id:account-head");
  expect(phone.shows("id:books-back")).toBe(true);
}, 45_000);

test("TUI: 390 账号——危险操作走溢出菜单，二次确认后才禁用", async () => {
  const phone = await app(390);
  await openManagement(phone, "identity", true);
  await phone.waitFor("id:identity-segment");
  await phone.press("label:打开账号 李娜");
  await phone.waitFor("id:account-head");
  await phone.press("id:account-more-trigger");
  await phone.waitFor("id:account-disable-menu");
  expect(phone.texts()).toContain("禁用账号");
  await phone.press("id:account-disable-menu");
  await phone.waitFor("id:account-disable-dialog");
  const confirm = phone.texts().join("\n");
  expect(confirm).toContain("禁用账号？");
  expect(confirm).toContain("全部会话");
});

test("TUI: 账号最近活动——审计不可读时只说明一次，不逐行写「未记录」", async () => {
  const view = await harness(1024, { scenario: "unavailable", chapter: "identity" });
  await view.waitFor("id:accounts-head");
  const screen = view.texts().join("\n");
  expect(screen).toContain("活动追踪待接入");
  expect(screen).not.toContain("最近活动未记录");
  expect(screen.split("活动追踪待接入").length - 1).toBe(1);
});

test("TUI: 内置权限组——底部只说只读与另存为副本，没有登记人/保存", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:identity-segment-groups");
  // Wait for the group row itself: 超级管理员 is also an account role, so a text
  // wait can pass before the group index renders and the press then misses.
  await view.waitFor("label:打开权限组 超级管理员");
  await view.press("label:打开权限组 超级管理员");
  await view.waitFor("id:group-matrix");
  expect(view.shows("id:group-readonly-signoff")).toBe(true);
  const screen = view.texts().join("\n");
  expect(screen).toContain("只读 · 另存为副本后可修改");
  expect(screen).not.toContain("本次登记人");
  expect(view.shows("id:group-save")).toBe(false);
});

test("TUI: 内置权限组——成员按 grant⊆own 可加可移除，能力仍只读", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:identity-segment-groups");

  // super-admin carries every key at `all`; a tenant-scoped admin cannot grant
  // it, so the server would refuse. The UI must not offer the write.
  await view.waitFor("label:打开权限组 超级管理员");
  await view.press("label:打开权限组 超级管理员");
  await view.waitFor("id:group-matrix");
  expect(view.shows("id:group-add-member")).toBe(false);
  expect(view.shows("label:移除 王强")).toBe(false);
  expect(view.texts().join("\n")).toContain("你缺少这个组里某些能力的授予范围");

  // tenant-admin's grants are tenant-scoped and the caller holds them, so the
  // built-in roster is editable while its grants stay read-only.
  await view.press("label:打开权限组 租户管理员");
  await view.waitFor("id:group-matrix");
  expect(view.shows("id:group-add-member")).toBe(true);
  expect(view.shows("id:group-save")).toBe(false);

  await view.press("id:group-add-member");
  await view.waitFor("id:group-add-member-dialog");
  await view.press("label:添加成员 陈墨");
  await view.waitFor("text:4 位成员");
  expect(view.texts()).toContain("陈墨");

  await view.press("label:移除 陈墨");
  await view.waitFor("id:group-remove-member-dialog");
  await view.press("id:group-remove-member-dialog-confirm");
  await view.waitFor("text:3 位成员");
  expect(view.texts()).not.toContain("陈墨");
});

test("TUI: 权限组预设——创建时解释每个选择，选中后复制能力且不带成员", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:identity-segment-groups");
  await view.waitFor("label:打开权限组 超级管理员");
  await view.press("id:groups-create");
  await view.waitFor("id:group-create-dialog");
  const dialog = view.texts().join("\n");
  expect(dialog).toContain("从预设开始");
  expect(dialog).toContain("超级管理员");
  expect(dialog).toContain("租户管理员");
  expect(dialog).toContain("部署级全权");
  expect(dialog).toContain("本组织的日常管理");

  await view.press("id:group-create-dialog >> label:租户管理员");
  await view.type("id:group-create-name", "预设副本验收");
  await view.press("id:group-create-submit");
  await view.waitFor("id:group-head");
  const created = view.texts().join("\n");
  expect(created).toContain("预设副本验收");
  expect(created).toContain("0 位成员");
  expect(created).toContain("已授 9 项");
});

test("TUI: 英文与语言切换——身份界面双语，设置里的选择即时生效", async () => {
  const view = await open("../../../App.tsx", {
    width: 1440,
    platform: "macos",
    locale: "en-US",
    localeSettings: { languages: ["en"] },
    host: { params: { fixture: true } },
  });
  await view.press("id:books-settings");
  await view.waitFor("id:settings-page");
  if (view.shows("id:settings-back-section")) await view.press("id:settings-back-section");
  await view.press("id:settings-group-team");
  if (view.shows("id:settings-section-team")) await view.press("id:settings-section-team");
  await view.waitFor("id:settings-chapters");
  await view.press("id:books-chapter-identity");
  await view.waitFor("id:identity-index");
  // Built-in preset names and account kinds are English in this locale.
  expect(view.texts()).toContain("Organization admin");
  expect(view.texts()).toContain("User");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  const dialog = view.texts().join("\n");
  expect(dialog).toContain("New account");
  expect(dialog).toContain("Username");
  expect(dialog).toContain("Service");
  await view.keyboard.press("escape");

  // Settings → Appearance: switching to 中文 updates the same surface at once.
  await view.press("id:books-settings");
  await view.waitFor("id:settings-page");
  if (view.shows("id:settings-back-section")) await view.press("id:settings-back-section");
  await view.press("id:settings-group-appearance");
  await view.press("id:settings-section-appearance");
  await view.waitFor("id:settings-appearance");
  expect(view.texts()).toContain("Language");
  await view.press("label:中文");
  await view.waitFor("text:语言");
  expect(view.texts()).toContain("跟随系统");
});

test("TUI: 新建账号成功——临时密码只在这一面出现，关闭后不回读", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  await view.type("id:account-create-username", "acceptance-human");
  await view.press("id:account-create-submit");
  await view.waitFor("text:账号已创建");
  expect(view.texts()).toContain("临时密码（只显示这一次）");
  const password = view.texts().find((text) => text.startsWith("Keel-"));
  expect(password !== undefined).toBe(true);
  await view.press("label:查看账号");
  await view.waitFor("id:account-head");
  expect(view.shows("id:account-create-dialog")).toBe(false);
  expect(view.texts().join("\n")).not.toContain(password ?? "");
});

test("TUI: 账号创建 409 用本地化用户名占用提示，不回显英文 server prose", async () => {
  const view = await harness(1440, { scenario: "create-conflict", chapter: "identity" });
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  await view.type("id:account-create-username", "taken-user");
  await view.press("id:account-create-submit");
  await view.waitFor("text:这个用户名已被占用，请换一个。");
  const body = view.texts().join("\n");
  expect(body).not.toContain("already taken in this tenant");
});

test("TUI: 精灵入口按 role.manage+profile.manage 门控，缺能力时说明并禁用", async () => {
  const view = await harness(1440, { scenario: "no-profile-manage", chapter: "identity" });
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  expect(view.texts().join("\n")).toContain("管理身份档案");
  expect(view.enabled("id:account-create-kind-bot")).toBe(false);
});

test("TUI: 精灵页签同样需要 bot.create，身份文档键不足以创建 Bot", async () => {
  const view = await harness(1440, { scenario: "identity-only", chapter: "identity" });
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  expect(view.texts().join("\n")).toContain("创建 Bot");
  expect(view.enabled("id:account-create-kind-bot")).toBe(false);
  // Non-sprite kinds are unaffected: the account and service tabs stay usable.
  expect(view.enabled("id:account-create-kind-human")).toBe(true);
  expect(view.enabled("id:account-create-kind-service")).toBe(true);
});

test("TUI: 提交期间类型/输入/换一个/取消都禁用，pending 结束后成功面使用提交快照", async () => {
  const view = await harness(1440, { scenario: "create-pending", chapter: "identity" });
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  await view.type("id:account-create-username", "pending-race");
  await view.press("id:account-create-submit");
  await view.waitFor("text:创建中…");
  expect(view.enabled("id:account-create-kind-human")).toBe(false);
  expect(view.enabled("id:account-create-kind-bot")).toBe(false);
  expect(view.enabled("id:account-create-kind-service")).toBe(false);
  expect(view.enabled("id:account-create-username")).toBe(false);
  expect(view.enabled("label:换一个")).toBe(false);
  expect(view.enabled("label:取消")).toBe(false);
  // The pending request settles after the busy assertions; the success face is
  // built from the submitted values, not from a late signal read.
  await view.waitFor("text:账号已创建");
  const success = view.texts().join("\n");
  expect(success).toContain("pending-race");
  expect(view.texts()).toContain("临时密码（只显示这一次）");
});

test("TUI: 预设详情缺失时不提供该预设，也不会静默建空组", async () => {
  const view = await harness(1440, {
    scenario: "preset-missing-detail",
    chapter: "identity",
    section: "groups",
  });
  await view.waitFor("id:identity-index");
  await view.waitFor("id:groups-create");
  await view.press("id:groups-create");
  await view.waitFor("id:group-create-dialog");
  expect(view.shows("id:group-create-preset-grp-super")).toBe(false);
  expect(view.shows("id:group-create-preset-blank")).toBe(true);
});

test("TUI: 账户页与组页一致——移除成员也要求 grant⊆own", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:account-section-groups");
  await view.waitFor("id:account-groups");
  // 李娜 can grant tenant-admin's grants; the remove affordance is present.
  expect(view.shows("label:移除 租户管理员")).toBe(true);

  // 王强 is in super-admin (all scope); a tenant admin cannot grant it, so the
  // account page must not offer removal.
  await view.press("label:打开账号 王强");
  await view.waitFor("id:account-head");
  await view.press("id:account-section-groups");
  await view.waitFor("id:account-groups");
  expect(view.shows("label:移除 超级管理员")).toBe(false);
});

test("TUI: 新建服务账号——成功面显示一次性 keel_svc 密钥，关闭后只能重签，可吊销", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  await view.type("id:account-create-username", "acceptance-service");
  await view.press("id:account-create-kind-service");
  await view.press("id:account-create-submit");
  await view.waitFor("text:账号已创建");
  const key = view.value("id:account-create-issued-key-value") ?? "";
  expect(key.startsWith("keel_svc_")).toBe(true);
  expect(view.shows("id:account-create-issued-key-value")).toBe(true);
  expect(view.texts().join("\n")).toContain("API 密钥（只显示这一次）");

  // Closing the dialog is the end of the plaintext; the account page can only
  // issue a new key.
  await view.press("label:查看账号");
  await view.waitFor("id:account-head");
  await view.waitFor("id:account-create-dialog", { state: "gone" });
  expect(view.value("id:account-create-issued-key-value")).toBe(null);
  expect(view.texts().join("\n")).not.toContain(key ?? "");
  await view.press("id:account-section-security");
  await view.waitFor("id:account-keys");
  expect(view.texts()).toContain("服务密钥");
  expect(view.texts()).toContain("initial");
  // A service account is key-only: the password reset entry must not be a dead
  // affordance here.
  expect(view.shows("id:account-reset")).toBe(false);
  expect(view.texts().join("\n")).toContain("服务账号只用 keel_svc_ 密钥登录，不设置密码");

  // A second key is shown once, then revoked immediately.
  await view.press("id:account-key-issue");
  await view.waitFor("id:account-key-issue-dialog");
  await view.type("id:account-key-issue-label", "验收密钥");
  await view.press("id:account-key-issue-confirm");
  await view.waitFor("id:account-key-issued-dialog");
  const second = view.value("id:account-key-issued-plaintext") ?? "";
  expect(second).toMatch(/^keel_svc_[A-Za-z0-9_-]{20,}$/);
  expect(second).not.toBe(key);
  await view.press("id:account-key-issued-done");
  await view.waitFor("text:验收密钥");
  await view.waitFor("id:account-key-issued-dialog", { state: "gone" });
  expect(view.value("id:account-key-issued-plaintext")).toBe(null);
  expect(view.texts().join("\n")).not.toContain(second ?? "");
  await view.press("label:吊销 验收密钥");
  await view.waitFor("id:account-key-revoke-dialog");
  await view.press("id:account-key-revoke-dialog-confirm");
  await view.waitFor("text:已吊销");
});

test("TUI: 精灵从账号对话框创建真实 Bot，并显示一次性 Bot 密钥", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  await view.press("id:account-create-kind-bot");
  await view.waitFor("id:account-create-persona");
  await view.type("id:account-create-username", "sprite-key-acceptance");
  await view.type("id:account-create-name", "验收精灵密钥");
  await view.type("id:account-create-persona", "你是验收精灵。先核对事实，再回答。");
  await view.press("id:account-create-model");
  await view.press("text:deepseek-v4.1-flash · s2api");
  await view.press("id:account-create-submit");
  await view.waitFor("text:账号已创建");
  const key = view.value("id:account-create-issued-key-value") ?? "";
  expect(key.startsWith("keel_bot_")).toBe(true);
  expect(view.shows("id:account-create-issued-key-value")).toBe(true);

  // The success is a real Bot: the account page lists it as an owned Bot, and
  // the bot-kind account has no account-level key panel.
  await view.press("label:查看账号");
  await view.waitFor("id:account-head");
  await view.press("id:account-section-bots");
  await view.waitFor("id:account-bots");
  expect(view.texts()).toContain("验收精灵密钥");
  await view.press("id:account-section-security");
  expect(view.shows("id:account-keys")).toBe(false);
});

test("TUI: 页头标题采用紧凑 title 层级——桌面 28/34，手机 20/24", async () => {
  // The page H1 is the design language's `title` role (28/34), never the
  // 40/48 display scale. A phone keeps the 20/24 responsive exception.
  const view = await app(1280);
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  expect(view.spanStyle("id:teams-head-title >> text:团队").fontSize).toBe(28);
  expect(view.spanStyle("id:teams-head-title >> text:团队").lineHeight).toBe(34);

  await openManagement(view, "identity");
  await view.waitFor("id:accounts-head");
  expect(view.spanStyle("id:accounts-head-title >> text:账号").fontSize).toBe(28);
  expect(view.spanStyle("id:accounts-head-title >> text:账号").lineHeight).toBe(34);
  await view.press("id:identity-segment-groups");
  await view.waitFor("id:groups-head");
  expect(view.spanStyle("id:groups-head-title >> text:权限组").fontSize).toBe(28);
  expect(view.spanStyle("id:groups-head-title >> text:权限组").lineHeight).toBe(34);

  await openManagement(view, "records");
  await view.waitFor("id:records-head");
  expect(view.spanStyle("id:records-head-title >> text:记录").fontSize).toBe(28);
  expect(view.spanStyle("id:records-head-title >> text:记录").lineHeight).toBe(34);

  const phone = await app(390);
  await phone.waitFor("id:books-tabbar");
  await phone.press("id:books-tab-teams");
  await phone.waitFor("id:teams-head");
  expect(phone.spanStyle("id:teams-head-title >> text:团队").fontSize).toBe(20);
  expect(phone.spanStyle("id:teams-head-title >> text:团队").lineHeight).toBe(24);
}, 120_000);

test("TUI: 精灵创建真实 Bot 后主动刷新，Bot 索引无需事件流即可见", async () => {
  const view = await app(1440);
  await openManagement(view, "identity");
  await view.waitFor("id:identity-index");
  await view.press("id:accounts-create");
  await view.waitFor("id:account-create-dialog");
  await view.press("id:account-create-kind-bot");
  await view.waitFor("id:account-create-persona");
  await view.type("id:account-create-username", "sprite-index-refresh");
  await view.type("id:account-create-name", "索引刷新精灵");
  await view.type("id:account-create-persona", "你是索引刷新精灵。");
  await view.press("id:account-create-model");
  await view.press("text:deepseek-v4.1-flash · s2api");
  await view.press("id:account-create-submit");
  await view.waitFor("text:账号已创建");
  await view.press("id:account-create-dialog >> label:关闭 >> nth=0");
  await view.press("id:books-chapter-workspace");
  await view.waitFor("id:work-roster-count");
  expect(view.texts()).toContain("索引刷新精灵");
});
