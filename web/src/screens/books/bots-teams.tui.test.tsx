// TUI verification for the 员工 / 团队 / 运行 chapters — change
// keel-bot-identity-access, A4.4b.
//
// Success faces run on the fixture transport (the design board's sample
// deployment): six Bots, three teams and one real (in-memory) run ledger. The
// five states run in a harness inside the app's module graph, because a test's
// module graph is not the app's.
import { afterEach, expect, open, test } from "nsh/test";
import { mobileItem, openPrimaryNav, openSettings } from "../shell-test-helpers";
import { openSettingsSection } from "../settings-test-helpers";
import { setLocale } from "nsh/i18n";
import { Storage } from "nsh";
import { LOCALE_STORAGE_KEY } from "../../ui/locale";
import { fixtureBotId } from "../../data/fixture-identity";

afterEach(async () => {
  setLocale(null);
  await Storage.removeItem(LOCALE_STORAGE_KEY).catch(() => {});
});

const zh = () => setLocale("zh-CN");
const app = (width = 1440) => {
  zh();
  return open("../../../App.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
};
const harness = (width: number, params: Record<string, string>) => {
  zh();
  return open("./bots.harness.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params },
  });
};
const waitRun = (view: { waitFor: (selector: string, options?: { timeout?: number }) => Promise<void> }) =>
  view.waitFor("id:run-lanes", { timeout: 20000 });

/** Open Work's employee detail from the roster: the row expands, then its
 * group footer's 详情 button opens the main-pane panel. */
const openBotDetail = async (view: Awaited<ReturnType<typeof app>>) => {
  await view.press("label:展开或收起员工 客服一号 的会话");
  await view.waitFor("text:/客服一号 的会话/");
  await view.press("label:查看员工详情");
  await view.waitFor("id:bot-page");
};

test("TUI: 新建 Bot 表单——名字/账号用户名/人设/模型四个 Field，缺项不可提交", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await view.press("id:work-new-bot");
  await view.waitFor("id:bot-create-dialog");
  const form = view.texts().join("\n");
  expect(form).toContain("名字");
  expect(form).toContain("账号用户名");
  expect(form).toContain("人设（Markdown）");
  expect(form).toContain("模型类型");
  expect(form).toContain("默认模型");
  expect(form).not.toContain("身份档案（账号 + 人设）");
  expect(view.enabled("id:bot-create-confirm")).toBe(false);
  await view.type("id:bot-create-name", "验收精灵");
  await view.type("id:bot-create-persona", "你是验收精灵。先核对事实，再回答。");
  // A name + persona is not enough: the default model is still unchosen.
  expect(view.enabled("id:bot-create-confirm")).toBe(false);
});

test("TUI: 新建 Bot——人设直接写在表单里，创建后新账号与 Bot 同时出现", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await view.press("id:work-new-bot");
  await view.waitFor("id:bot-create-dialog");
  await view.type("id:bot-create-name", "精灵验收");
  await view.type("id:bot-create-username", "sprite-acceptance");
  await view.type("id:bot-create-persona", "你是验收精灵。先核对事实，再回答；无法核实就升级人工。");
  await view.press("id:bot-create-model");
  await view.press("text:DeepSeek V4.1 Flash · s2api");
  expect(view.enabled("id:bot-create-confirm")).toBe(true);
  await view.press("id:bot-create-confirm");
  // The created Bot opens; its identity shows the name and the persona role.
  await view.waitFor("id:bot-identity");
  expect(view.shows("id:bot-create-dialog")).toBe(false);
  expect(view.texts()).toContain("精灵验收");
  expect(view.texts().join("\n")).toContain("归属者");
  // The inline create refreshed the profile projection: the persona is no
  // longer "未读取" after the new Bot opens.
  expect(view.texts().join("\n")).not.toContain("人设未读取");

  // The same flow created the account: it is searchable in the identity index.
  await openSettings(view);
  await view.waitFor("id:settings-page");
  await openSettingsSection(view, "team");
  await view.waitFor("id:settings-chapters");
  await view.press("id:settings-open-identity");
  await view.waitFor("id:identity-index");
  await view.type("id:accounts-search", "sprite-acceptance");
  expect(view.texts()).toContain("精灵验收");
});

test("TUI: 新建 Bot 失败按 code/字段归因——同名、用户名占用、格式错误", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await view.press("id:work-new-bot");
  await view.waitFor("id:bot-create-dialog");
  await view.type("id:bot-create-persona", "你是验收精灵。");
  await view.press("id:bot-create-model");
  await view.press("text:DeepSeek V4.1 Flash · s2api");
  const submit = async (name: string, username: string) => {
    await view.clear("id:bot-create-name");
    await view.type("id:bot-create-name", name);
    await view.clear("id:bot-create-username");
    await view.type("id:bot-create-username", username);
    await view.press("id:bot-create-confirm");
  };
  await submit("客服一号", "sprite-unique-one");
  await view.waitFor("text:已经有一个同名 Bot 了，换一个名字。");
  await submit("精灵用户名占用", "lina");
  await view.waitFor("text:这个用户名已被占用，请换一个。");
  await submit("精灵格式错误", "bad name");
  await view.waitFor("text:用户名格式不正确：不能包含空格，且不超过 128 个字符。");
  // The draft survives each failure with its submitted values; nothing was
  // created.
  expect(view.shows("id:bot-create-dialog")).toBe(true);
  expect(view.enabled("id:bot-create-confirm")).toBe(true);
  expect(view.value("id:bot-create-name")).toBe("精灵格式错误");
  expect(view.value("id:bot-create-username")).toBe("bad name");
  expect(view.value("id:bot-create-persona")).toContain("你是验收精灵。");
});

test("TUI: 新建 Bot 提交中——名字/用户名/人设/型号/模型/取消全部禁用", async () => {
  const view = await harness(1440, { scenario: "bot-create-pending", chapter: "bots" });
  await view.waitFor("id:work-roster-count");
  await view.press("id:work-new-bot");
  await view.waitFor("id:bot-create-dialog");
  await view.type("id:bot-create-name", "忙态精灵");
  await view.type("id:bot-create-username", "busy-sprite");
  await view.type("id:bot-create-persona", "你是忙态精灵。");
  await view.press("id:bot-create-model");
  await view.press("text:DeepSeek V4.1 Flash · s2api");
  await view.press("id:bot-create-confirm");
  expect(view.enabled("id:bot-create-name")).toBe(false);
  expect(view.enabled("id:bot-create-username")).toBe(false);
  // The native Textarea reports disabled; the web RichEditor's editable=false
  // does not surface as accessibility-disabled, so prove refusal by typing.
  await view.type("id:bot-create-persona", "不应写入").catch(() => {});
  expect(view.value("id:bot-create-persona")).toBe("你是忙态精灵。");
  // The kit Select keeps its testID on the trigger while the disabled state
  // sits on the control: a press is refused (disabled, or no pressable view).
  const refused = async (selector: string) => {
    let code: string | undefined;
    try {
      await view.press(selector);
    } catch (error) {
      code = (error as { code?: string }).code;
    }
    expect(code === "ERR_NSH_TEST_DISABLED" || code === "ERR_NSH_TEST_NOT_FOUND").toBe(true);
  };
  await refused("id:bot-create-kind");
  await refused("id:bot-create-model");
  expect(view.enabled("id:bot-create-confirm")).toBe(false);
  expect(view.enabled("label:取消")).toBe(false);
});

test("TUI: 新建 Bot 的 403 按 requiredKey 指出缺的能力，草稿保留", async () => {
  const view = await harness(1440, { scenario: "bot-create-forbidden", chapter: "bots" });
  await view.waitFor("id:work-roster-count");
  await view.press("id:work-new-bot");
  await view.waitFor("id:bot-create-dialog");
  await view.type("id:bot-create-name", "权限精灵");
  await view.type("id:bot-create-username", "forbidden-sprite");
  await view.type("id:bot-create-persona", "你是权限精灵。");
  await view.press("id:bot-create-model");
  await view.press("text:DeepSeek V4.1 Flash · s2api");
  await view.press("id:bot-create-confirm");
  await view.waitFor("text:缺少「管理人设」能力（role.manage），不能创建 Bot。");
  expect(view.value("id:bot-create-name")).toBe("权限精灵");
  expect(view.value("id:bot-create-username")).toBe("forbidden-sprite");
  expect(view.value("id:bot-create-persona")).toContain("你是权限精灵。");
});

test("TUI: 新建团队表单——团队名/使命/队长三个 Field，缺项不可提交", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  await view.press("id:teams-create");
  await view.waitFor("id:team-create-dialog");
  const form = view.texts().join("\n");
  expect(form).toContain("团队名");
  expect(form).toContain("使命");
  expect(form).toContain("队长");
  expect(view.enabled("id:team-create-confirm")).toBe(false);
});

test("TUI: 员工名单——全部在任员工，零会话也在；点行展开/收起，无筛选", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  // Every active employee is first-level, including the zero-session ones.
  for (const name of ["客服一号", "订单查询", "售后升级", "知识库", "退款专员", "管家"]) {
    expect(view.texts()).toContain(name);
  }
  // Archived employees are not in the roster at all: no toggle, no row.
  expect(view.texts()).not.toContain("财务助手");
  expect(view.shows("id:bots-kind-filter")).toBe(false);
  expect(view.shows("id:bots-status-filter")).toBe(false);
  expect(view.texts().join("\n")).toContain("还没有会话");

  // A row click expands that employee's sessions; it does not open a draft or
  // a detail page.
  await view.press("label:展开或收起员工 客服一号 的会话");
  await view.waitFor("text:/客服一号 的会话/");
  expect(view.shows("id:bot-page")).toBe(false);
  expect(view.texts()).toContain("详情");
  expect(view.texts()).toContain("新会话");
  // 客服一号 has six fixture sessions: the group shows five, then +5. The
  // footer always renders three actions; 加载更多 only disables when exhausted.
  const moreId = `id:work-bot-load-more-${fixtureBotId("support")}`;
  expect(view.enabled(moreId)).toBe(true);
  await view.press("text:加载更多");
  await view.waitUntil(() => view.enabled(moreId) === false);
  expect(view.texts()).toContain("加载更多");

  // One expansion at a time: opening another employee collapses the first.
  await view.press("label:展开或收起员工 订单查询 的会话");
  await view.waitFor("text:/订单查询 的会话/");
  await view.waitFor("text:/客服一号 的会话/", { state: "gone" });

  // Search narrows the roster by name; it does not change the server's list.
  await view.type("id:session-search", "退款");
  expect(view.texts()).toContain("退款专员");
  expect(view.texts()).not.toContain("订单查询");
});

test("TUI: Bot 页——五列能力表、Harness 编辑、账本高危确认", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("id:bot-tab-capabilities");
  await view.waitFor("id:bot-capabilities");

  const screen = view.texts().join("\n");
  expect(screen).toContain("账号范围");
  expect(screen).toContain("Bot 授权");
  expect(screen).toContain("有效能力");
  expect(screen).toContain("空名单表示它什么也不能做");
  // The high-risk capability is visible by default, not hidden behind a fold.
  expect(view.shows("id:bot-capability-bot.invoke")).toBe(true);
  expect(screen).toContain("调用 Bot");

  // Allow a plain capability: a real draft diff, then the ledger.
  await view.press("label:删除会话 的 Bot 授权");
  // 8 rows already show 「允许」 in their trigger; the 9th exact 「允许」 is the menu item.
  await view.press("text:允许 >> nth=8");
  await view.waitFor("text:1 项未保存");
  expect(view.texts().join("\n")).toContain("本次变更");
  await view.press("id:bot-save");
  await view.waitFor("text:确认 1 项变更");
  expect(view.texts().join("\n")).toContain("本次登记人");
  await view.press("id:bot-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: Bot 页——工作方式编辑走账本确认", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("id:bot-tab-work");
  await view.waitFor("id:bot-work");
  expect(view.texts()).toContain("模型类型");
  expect(view.texts()).toContain("默认模型");
  expect(view.texts()).toContain("工作说明");
  await view.type("id:bot-instruction", "先查订单，再拟回复；金额异常时升级人工。");
  await view.waitFor("text:/项未保存/");
  await view.press("id:bot-save");
  await view.waitFor("text:确认 1 项变更");
  await view.press("id:bot-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: Bot 页——高危能力保存必须先勾选", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("id:bot-tab-capabilities");
  await view.waitFor("id:bot-capabilities");
  // 读取密钥值 is a critical key the account does not hold; allowing it in the
  // harness is still a high-risk edit and must be confirmed.
  await view.press("label:读取密钥值 的 Bot 授权");
  await view.press("text:允许 >> nth=8");
  await view.waitFor("text:1 项高危 · 需确认");
  await view.press("id:bot-save");
  await view.waitFor("text:确认 1 项变更");
  expect(view.texts().join("\n")).toContain("勾选后才能登记");
  await view.press("id:bot-high-risk-secret.read.value >> role:checkbox");
  await view.press("id:bot-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: Bot 页——密钥列表、签发（明文只显示一次）与吊销", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("id:bot-tab-keys");
  await view.waitFor("id:bot-keys");
  expect(view.texts()).toContain("生产 Webhook");
  expect(view.texts()).toContain("已吊销");

  await view.press("id:bot-key-issue");
  await view.waitFor("id:bot-issue-dialog");
  await view.type("id:bot-issue-label", "验收密钥");
  await view.press("id:bot-issue-confirm");
  await view.waitFor("id:bot-issued-dialog");
  expect(view.texts()).toContain("这个密钥只显示一次，关闭后不能回读。");
  expect(view.shows("id:bot-issued-plaintext")).toBe(true);
  await view.press("id:bot-issued-done");
  await view.waitFor("text:验收密钥");

  await view.press("label:吊销密钥 生产 Webhook");
  await view.waitFor("id:bot-revoke-dialog");
  await view.press("id:bot-revoke-dialog-confirm");
  await view.waitFor("text:/密钥已吊销/");
  expect(view.texts()).toContain("已吊销");
});

test("TUI: Bot 页——试跑走真实 invoke 回执并打开会话", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("label:试跑这个 Bot");
  await view.waitFor("id:bot-try-run");
  await view.press("id:bot-try-run");
  await view.waitFor("id:bot-try-success");
  expect(view.texts().join("\n")).toContain("这一轮已经创建了会话");
  expect(view.texts()).toContain("打开会话");
});

test("TUI: 团队索引——队长、使命、状态与待处理", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  expect(view.texts()).toContain("客服一队");
  expect(view.texts()).toContain("内容运营");
  expect(view.texts()).toContain("财务对账");
  expect(view.texts()).toContain("有成员需处理");
  // The cross-object todo count left the top band (A4.4f); the team page's own
  // summary still reports the same pending item.
  expect(view.texts().join("\n")).toContain("1 项待处理");
});

test("TUI: 团队页——使命、名单、启动前检查与启动", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服一队");
  await view.waitFor("id:team-roster");
  const screen = view.texts().join("\n");
  expect(screen).toContain("团队本身不拥有权限");
  expect(screen).toContain("启动前检查");
  expect(screen).toContain("3 / 3");
  expect(screen).toContain("可调用");
  await view.press("id:team-start");
  await view.waitFor("id:team-start-dialog");
  await view.press("id:team-start-dialog-confirm");
  await waitRun(view);
  expect(view.texts()).toContain("客服一队");
  expect(view.texts()).toContain("售后升级");
  expect(view.texts().join("\n")).toContain("缺「调用 Bot」能力");
});

test("TUI: 团队页——添加成员走账本确认", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服一队");
  await view.waitFor("id:team-roster");
  await view.press("id:team-add-member");
  await view.waitFor("id:team-member-search");
  await view.press("label:加入 管家");
  await view.waitFor("text:/项未保存/");
  await view.press("id:team-save");
  await view.waitFor("text:确认 1 项变更");
  expect(view.texts().join("\n")).toContain("管家");
  await view.press("id:team-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
  expect(view.texts().join("\n")).toContain("6 名成员");
});

test("TUI: 团队页——更换队长必须高危确认", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服一队");
  await view.waitFor("id:team-roster");
  await view.press("id:team-change-captain");
  await view.waitFor("id:team-captain-dialog");
  await view.press("text:请选择");
  await view.press("text:订单查询");
  await view.press("id:team-captain-confirm");
  await view.waitFor("text:/1 项高危/");
  await view.press("id:team-save");
  await view.waitFor("text:确认 1 项变更");
  expect(view.texts().join("\n")).toContain("我确认更换队长为「订单查询」（高危）");
  await view.press("id:team-high-risk-captain >> role:checkbox");
  await view.press("id:team-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: Bot 头像——文字输入保存后存储的是图片引用", async () => {
  const view = await harness(1440, { scenario: "bot-ok", chapter: "bots", object: "bot-1" });
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("id:bot-tab-identity");
  await view.waitFor("id:bot-avatar-editor");
  await view.type("id:bot-avatar-text", "售");
  await view.press("id:bot-avatar-save");
  await view.waitFor("text:/头像已保存为图片/");
  const avatarLine = view.texts().find((text) => text.startsWith("avatar="));
  const avatar = JSON.parse((avatarLine ?? "avatar=null").slice("avatar=".length));
  expect(avatar.kind).toBe("image");
  expect(avatar.fileId).toBe("harness-avatar-png");
  // The input remains an input; the stored document has no text/preset recipe.
  expect("text" in avatar).toBe(false);
  expect("preset" in avatar).toBe(false);
});

test("TUI: Bot 页——改绑身份档案", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("id:bot-tab-identity");
  await view.waitFor("id:bot-identity");
  await view.press("id:bot-rebind");
  await view.waitFor("id:bot-rebind-dialog");
  await view.press("text:请选择");
  await view.press("text:李娜 · 订单专家");
  await view.press("id:bot-rebind-confirm");
  await view.waitFor("text:/已改绑身份档案/");
});

test("TUI: Bot 页——归档后只读", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("label:更多 Bot 操作");
  await view.press("text:归档 Bot >> nth=1");
  await view.waitFor("id:bot-archive-dialog");
  await view.press("id:bot-archive-dialog-confirm");
  await view.waitFor("text:/Bot 已归档/");
  expect(view.texts()).toContain("已归档");
});

test("TUI: 团队页——使命保存走账本确认", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服一队");
  await view.waitFor("id:team-roster");
  await view.press("id:team-section-mission");
  await view.waitFor("id:team-mission");
  await view.type("id:team-mission-input", "更新后的使命：先查订单，再升级人工。");
  await view.waitFor("text:/项未保存/");
  await view.press("id:team-save");
  await view.waitFor("text:确认 1 项变更");
  expect(view.texts().join("\n")).toContain("影响下一次启动");
  await view.press("id:team-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: 运行页——泳道、失败横条、默认失败检查器与图切换", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服一队");
  await view.waitFor("id:team-roster");
  await view.press("id:team-start");
  await view.waitFor("id:team-start-dialog");
  await view.press("id:team-start-dialog-confirm");
  await waitRun(view);

  expect(view.shows("id:run-failure-banner")).toBe(true);
  expect(view.texts().join("\n")).toContain("售后升级 失败");
  expect(view.texts().join("\n")).toContain("缺「调用 Bot」能力");
  // Default selection is the failed node; the inspector names its owner.
  expect(view.shows("id:run-inspector-refusal")).toBe(true);
  expect(view.texts().join("\n")).toContain("对象归属者");
  // InspectorTabs is sg Segmented (sg-v2.9.4 radio semantics): the tools
  // segment is a real switch target with role radio and checked state.
  expect(view.accessibility("id:run-inspector-tab-tools")?.role).toBe("radio");
  expect(view.accessibility("id:run-inspector-tab-tools")?.checked).toBe("false");
  await view.press("id:run-inspector-tab-tools");
  await view.waitFor("text:/工具|没有可读的工具调用/");
  expect(view.accessibility("id:run-inspector-tab-tools")?.checked).toBe("true");
  // Tools come from the captain's own ledger.
  expect(view.texts()).toContain("运行事件");

  await view.press("id:run-mode-graph");
  await view.waitFor("id:run-graph");
  expect(view.texts()).toContain("下发使命");
  await view.press("id:run-mode-lanes");
  await waitRun(view);
  // Floating canvas page-surface audit (#602 slice 1): the object spine and
  // the run inspector are inner columns under the transparent page; the card
  // face shows through both while the hairlines stay the boundary.
  expect(view.viewStyle("id:team-spine")?.backgroundColor ?? null).toBe(null);
  expect(view.viewStyle("id:run-spine")?.backgroundColor ?? null).toBe(null);
  expect(view.viewStyle("id:run-inspector")?.backgroundColor ?? null).toBe(null);
  // The card itself is filled, and the inspector's action buttons keep theirs.
  expect(view.viewStyle("id:native-canvas")?.backgroundColor ?? null).not.toBe(null);
  expect(view.viewStyle("id:run-inspector-open")?.backgroundColor ?? null).not.toBe(null);
});

test("TUI: 运行页——390 的手机底栏用卡片页面面，不透明且与卡片同色", async () => {
  const view = await app(390);
  await view.press(mobileItem("teams"));
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服一队");
  await view.waitFor("id:team-roster");
  // 390 shows the team mobile bar; its opaque fill is the floating card face
  // (pageSurface: background under the card tint), never a transparent bar
  // over scrolling content.
  expect(view.shows("id:team-mobile-bar")).toBe(true);
  const bar = view.viewStyle("id:team-mobile-bar")?.backgroundColor ?? null;
  const canvas = view.viewStyle("id:native-canvas")?.backgroundColor ?? null;
  expect(bar).not.toBe(null);
  expect(bar).toBe(canvas);
}, 60_000);

test("TUI: 团队页——启动后出现最近运行入口", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服一队");
  await view.waitFor("id:team-roster");
  await view.press("id:team-start");
  await view.waitFor("id:team-start-dialog");
  await view.press("id:team-start-dialog-confirm");
  await waitRun(view);
  await view.press("id:run-team-section-runs");
  await view.waitFor("id:team-runs");
  expect(view.texts().join("\n")).toContain("运行 · ");
  await view.press("text:/运行 · /");
  await waitRun(view);
});

test("TUI: 运行页——停止二次确认与停止后的状态", async () => {
  const view = await app(1440);
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服一队");
  await view.waitFor("id:team-roster");
  await view.press("id:team-start");
  await view.waitFor("id:team-start-dialog");
  await view.press("id:team-start-dialog-confirm");
  await waitRun(view);
  await view.press("id:run-stop");
  await view.waitFor("id:run-stop-dialog");
  expect(view.texts().join("\n")).toContain("已完成的会话会保留");
  await view.press("id:run-stop-dialog-confirm");
  await view.waitFor("text:/已发出停止信号/");
  expect(view.texts().join("\n")).toContain("已发出停止信号");
  await view.waitFor("text:已停止");
});

test("TUI: 员工详情四档——宽屏顶部五 tab、768/390 五段 segment 与事实带", async () => {
  const wide = await harness(1440, { scenario: "bot-ok", chapter: "bots", object: "bot-1" });
  await wide.waitFor("id:bot-page");
  await wide.waitFor("id:bot-identity");
  expect(wide.shows("id:bot-segment")).toBe(false);
  expect(wide.shows("id:bot-tab-identity")).toBe(true);
  expect(wide.shows("id:bot-fact-owner")).toBe(true);
  expect(wide.shows("id:bot-fact-status")).toBe(true);

  const mid = await harness(1200, { scenario: "bot-ok", chapter: "bots", object: "bot-1" });
  await mid.waitFor("id:bot-page");
  expect(mid.shows("id:bot-tab-identity")).toBe(true);
  expect(mid.shows("id:bot-fact-owner")).toBe(true);

  const pad = await harness(768, { scenario: "bot-ok", chapter: "bots", object: "bot-1" });
  await pad.waitFor("id:bot-page");
  await pad.waitFor("id:bot-segment");
  expect(pad.shows("id:bot-spine")).toBe(false);
  expect(pad.shows("id:bot-fact-owner")).toBe(true);

  const phone = await harness(390, { scenario: "bot-ok", chapter: "bots", object: "bot-1" });
  await phone.waitFor("id:bot-page");
  await phone.waitFor("id:bot-segment");
  expect(phone.shows("id:bot-spine")).toBe(false);
  // The five facts survive at 390 (two columns); 共享 is not dropped.
  for (const id of ["owner", "persona", "activity", "shared", "status"]) {
    expect(phone.shows(`id:bot-fact-${id}`)).toBe(true);
  }
});

test("TUI: 详情「会话」的新会话打开同一草稿，并离开详情路由", async () => {
  const view = await app(1440);
  await view.waitFor("id:work-roster-count");
  await openBotDetail(view);
  await view.press("id:bot-tab-sessions");
  await view.waitFor("id:bot-sessions");
  await view.press("id:bot-sessions-new");
  await view.waitFor("id:work-draft-page");
  expect(view.shows("id:bot-page")).toBe(false);
  expect(view.texts().join("\n")).toContain("会话会在你发出第一条消息时创建");
});

test("TUI: 详情缺 bot.read 渲染权限面且不泄露缓存内容", async () => {
  const view = await harness(1280, { scenario: "detail-permission", chapter: "bots", object: "bot-1" });
  await view.waitFor("id:bot-permission");
  const text = view.texts().join("\n");
  expect(text).toContain("bot.read");
  expect(text).not.toContain("客服一线");
  expect(view.shows("id:bot-identity")).toBe(false);
});

test("TUI: 详情已缓存后撤回 bot.read，头部与名单名称一并消失", async () => {
  const view = await harness(1280, { scenario: "detail-revoke", chapter: "bots", object: "bot-1" });
  await view.waitFor("id:bot-identity");
  await view.waitFor("id:bot-permission");
  const text = view.texts().join("\n");
  expect(text).toContain("bot.read");
  expect(text).not.toContain("客服一号");
  expect(text).not.toContain("试跑");
  expect(text).not.toContain("共享");
  expect(view.shows("id:bot-detail-tabs")).toBe(false);
});

test("TUI: 草稿缺 session.write 渲染权限面，不显示 Composer", async () => {
  const view = await harness(1280, { scenario: "draft-permission", chapter: "bots" });
  await view.waitFor("id:work-draft-permission");
  expect(view.texts().join("\n")).toContain("session.write");
  expect(view.shows("id:composer-input")).toBe(false);
});

test("TUI: 二级会话读取失败在展开组内显示错误与重试，不冒充「还没有会话」", async () => {
  const view = await harness(1280, { scenario: "group-error", chapter: "bots" });
  await view.waitFor("id:work-bots-list");
  await view.press("label:展开或收起员工 客服一号 的会话");
  await view.waitFor("id:work-bot-group-error-bot-1");
  expect(view.shows("id:work-bot-group-empty-bot-1")).toBe(false);
  expect(view.texts().join("\n")).toContain("服务暂时没有响应");
});

test("TUI: 草稿失败后修改文本再重试，发送当前输入并在成功后清空", async () => {
  const view = await harness(1280, { scenario: "draft-retry", chapter: "bots" });
  await view.waitFor("id:work-draft-page");
  await view.waitFor("id:work-draft-error");
  expect(view.value("id:composer-input")).toBe("旧文本");
  await view.clear("id:composer-input");
  await view.type("id:composer-input", "新文本");
  await view.press("id:work-draft-retry");
  await view.waitFor("text:/sent=.*新文本/");
  expect(view.texts().join("\n")).toContain('"pending":0');
  expect(view.value("id:composer-input")).toBe("");
});

test("TUI: 运行页四档——768 检查器入口、390 时间线与检查器 Sheet", async () => {
  const pad = await app(768);
  await openPrimaryNav(pad, "teams");
  await pad.waitFor("id:teams-head");
  await pad.press("label:打开团队 客服一队");
  await pad.waitFor("id:team-roster");
  // Narrow TeamSummary mounts the sg Segmented section switch with item testIDs;
  // sg-v2.9.4 exposes each segment as role radio with checked state — pressing
  // 记录 switches the section and the checked segment.
  expect(pad.shows("id:team-segment-roster")).toBe(true);
  expect(pad.accessibility("id:team-segment-roster")?.role).toBe("radio");
  expect(pad.accessibility("id:team-segment-roster")?.checked).toBe("true");
  await pad.press("id:team-segment-records");
  await pad.waitFor("id:team-records");
  expect(pad.accessibility("id:team-segment-records")?.checked).toBe("true");
  expect(pad.accessibility("id:team-segment-roster")?.checked).toBe("false");
  await pad.press("id:team-segment-roster");
  await pad.waitFor("id:team-roster");
  await pad.press("id:team-start");
  await pad.waitFor("id:team-start-dialog");
  await pad.press("id:team-start-dialog-confirm");
  await waitRun(pad);
  expect(pad.shows("id:run-inspector-entry")).toBe(true);
  await pad.press("id:run-open-inspector");
  await pad.waitFor("text:对象归属者");

  const phone = await app(390);
  await phone.press(mobileItem("teams"));
  await phone.waitFor("id:teams-head");
  await phone.press("label:打开团队 客服一队");
  await phone.waitFor("id:team-roster");
  await phone.press("id:team-start");
  await phone.waitFor("id:team-start-dialog");
  await phone.press("id:team-start-dialog-confirm");
  await phone.waitFor("id:run-timeline", { timeout: 20000 });
  expect(phone.texts()).toContain("查看原因");
  await phone.press("label:查看节点 售后升级，失败");
  await phone.waitFor("text:对象归属者");
  expect(phone.texts().join("\n")).toContain("缺「调用 Bot」能力");
}, 120_000);

test("TUI: 员工五态——加载 / 空 / 错 / 权限不足", async () => {
  const loading = await harness(1440, { scenario: "bot-loading", chapter: "bots" });
  await loading.waitFor("id:work-navigation-loading");

  const loadedBots = await harness(1440, { scenario: "bots-success", chapter: "bots" });
  await loadedBots.waitFor("id:work-bot-bot-1", { timeout: 20_000 });
  expect(loadedBots.texts()).toContain("客服一号");

  const empty = await harness(1440, { scenario: "bot-empty", chapter: "bots" });
  await empty.waitFor("id:work-roster-empty");
  expect(empty.texts()).toContain("还没有员工");

  const broken = await harness(1440, { scenario: "bot-error", chapter: "bots" });
  await broken.waitFor("id:work-roster-error");
  expect(broken.texts()).toContain("没能读到员工名单");
  expect(broken.texts().join("\n")).toContain("请求编号 k-test-1");

  const denied = await harness(1440, { scenario: "bot-permission", chapter: "bots" });
  await denied.waitFor("id:work-roster-permission");
  expect(denied.texts().join("\n")).toContain("bot.read");
});

test("TUI: 团队五态——加载 / 空 / 错 / 权限不足", async () => {
  const loading = await harness(1440, { scenario: "team-loading", chapter: "teams" });
  await loading.waitFor("id:teams-index-loading");
  // The real table has five tracks (team, captain, mission, roster, status);
  // the loading band and its rows use the same tracks, so the table does not
  // appear to grow a column when data arrives.
  expect(loading.shows("id:skeleton-head")).toBe(true);
  for (const index of [0, 1, 2, 3, 4]) {
    expect(loading.shows(`id:skeleton-head-bar-${index}`)).toBe(true);
    expect(loading.shows(`id:skeleton-row-0-bar-${index}`)).toBe(true);
  }
  expect(loading.shows("id:skeleton-row-0-lead")).toBe(true);
  const loadedTeams = await harness(1440, { scenario: "teams-success", chapter: "teams" });
  await loadedTeams.waitFor("id:teams-table-head", { timeout: 20_000 });
  for (const index of [0, 1, 2, 3, 4]) {
    expect(loading.layout(`id:skeleton-head-cell-${index}`)?.x).toBe(loadedTeams.layout(`id:teams-head-cell-${index}`)?.x);
  }

  const phone = await harness(390, { scenario: "team-loading", chapter: "teams" });
  await phone.waitFor("id:teams-index-loading");
  // A phone renders the team list as cards; a desktop table band here would
  // promise a layout the success face never shows.
  expect(phone.shows("id:skeleton-cards")).toBe(true);
  expect(phone.shows("id:skeleton-card-0")).toBe(true);
  expect(phone.shows("id:skeleton-head")).toBe(false);

  const empty = await harness(1440, { scenario: "team-empty", chapter: "teams" });
  await empty.waitFor("id:teams-index-empty");
  expect(empty.texts()).toContain("还没有团队");

  const broken = await harness(1440, { scenario: "team-error", chapter: "teams" });
  await broken.waitFor("id:teams-index-error");
  expect(broken.texts()).toContain("没能读到团队列表");
  expect(broken.texts()).toContain("请求编号 k-test-1");

  const denied = await harness(1440, { scenario: "team-permission", chapter: "teams" });
  await denied.waitFor("id:page-permission");
  expect(denied.texts().join("\n")).toContain("需要「查看团队」能力");
});

test("TUI: 运行五态——错与权限不足（结构可见）", async () => {
  const broken = await harness(1440, { scenario: "run-error", chapter: "run" });
  await broken.waitFor("id:run-error");
  expect(broken.texts()).toContain("没能读到这次运行");
  expect(broken.texts()).toContain("请求编号 k-test-1");

  const denied = await harness(1440, { scenario: "run-permission", chapter: "run" });
  await denied.waitFor("id:run-lanes");
  expect(denied.texts().join("\n")).toContain("只显示已经读到的部分");
  expect(denied.texts()).toContain("客服一队");
});

test("TUI: 员工 / 团队详情五态——错误带请求编号与重试", async () => {
  const bot = await harness(1440, { scenario: "bot-detail-error", chapter: "bots", object: "bot-1" });
  await bot.waitFor("id:bot-error");
  expect(bot.texts()).toContain("没能读到这个 Bot");
  expect(bot.texts()).toContain("请求编号 k-test-1");

  const team = await harness(1440, { scenario: "team-detail-error", chapter: "teams" });
  await team.waitFor("id:teams-head");
  await team.press("label:打开团队 客服一队");
  await team.waitFor("id:team-error");
  expect(team.texts()).toContain("没能读到这个团队");
  expect(team.texts()).toContain("请求编号 k-test-1");
});

test("TUI: 内联 Bot 创建四键门控；精灵账号只剩身份·账号一处入口", async () => {
  const noProfile = await harness(1440, { scenario: "no-profile-manage", chapter: "bots" });
  await noProfile.waitFor("id:work-roster-count");
  expect(noProfile.shows("id:work-new-bot")).toBe(false);

  // bot.create alone is not enough to create an identity: bot-operator has no
  // account/role/profile document keys, so the create action does not appear.
  const operator = await harness(1440, { scenario: "bot-operator", chapter: "bots" });
  await operator.waitFor("id:work-roster-count");
  expect(operator.shows("id:work-new-bot")).toBe(false);

  const identityOnly = await harness(1440, { scenario: "identity-only", chapter: "bots" });
  await identityOnly.waitFor("id:work-roster-count");
  expect(identityOnly.shows("id:work-new-bot")).toBe(false);

  // Adding bot.create completes the server's inline-create gate.
  const creator = await harness(1440, { scenario: "identity-bot-create", chapter: "bots" });
  await creator.waitFor("id:work-roster-count");
  expect(creator.shows("id:work-new-bot")).toBe(true);
  // The second sprite door is gone from the employee surface; identity · accounts
  // keeps the one type-精灵 account entry.
  expect(creator.shows("id:bots-create-sprite")).toBe(false);
  await creator.press("id:work-new-bot");
  await creator.waitFor("id:bot-create-dialog");
});

test("TUI: Teams English — index, table and detail are coherent English", async () => {
  const view = await open("../../../App.tsx", {
    width: 1280,
    height: 900,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { fixture: true } },
  });
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-head", { timeout: 20_000 });
  const index = view.texts().join("\n");
  expect(index).toContain("Teams");
  expect(index).toContain("New team");
  expect(index).toContain("All statuses");
  expect(index).toContain("Captain");
  expect(index).toContain("Mission");
  expect(index).toContain("Status");
  expect(index).not.toContain("给团队一句使命");
  await view.press("label:Open team 客服一队");
  await view.waitFor("id:team-page", { timeout: 20_000 });
  await view.waitFor("id:team-roster", { timeout: 20_000 });
  const detail = view.texts().join("\n");
  expect(detail).toContain("Mission");
  expect(detail).toContain("Members");
  expect(detail).toContain("Preflight");
  expect(detail).toContain("Start team");
  expect(detail).not.toContain("团队本身不拥有权限");
}, 120_000);

test("TUI: Bots/Teams permission faces are English and stay inside 390", async () => {
  const enHarness = (params: Record<string, string>) =>
    open("./bots.harness.tsx", {
      width: 390,
      height: 844,
      locale: "en",
      localeSettings: { languages: ["en"] },
      host: { params },
    });
  const denied = await enHarness({ scenario: "bot-permission", chapter: "bots" });
  await denied.waitFor("id:work-roster-permission");
  const text = denied.texts().join("\n");
  expect(text).toContain("No roster permission");
  expect(text).toContain("bot.read");
  expect(text).not.toContain("暂无员工名单权限");
  const box = denied.layout("id:work-roster-permission");
  expect(box).toBeDefined();
  expect((box?.x ?? -1) >= 0 && (box?.x ?? 0) + (box?.width ?? 0) <= 390 + 4).toBe(true);

  const teamDenied = await enHarness({ scenario: "team-permission", chapter: "teams" });
  await teamDenied.waitFor("id:page-permission");
  const teamText = teamDenied.texts().join("\n");
  expect(teamText).toContain("You do not have permission to view this page");
  expect(teamText).toContain("View teams");
  const page = teamDenied.layout("id:page-permission");
  expect(page).toBeDefined();
  expect((page?.x ?? -1) >= 0 && (page?.x ?? 0) + (page?.width ?? 0) <= 390 + 4).toBe(true);
}, 120_000);

test("TUI: 员工名单不是表；Teams 使命在 1280 完整", async () => {
  const view = await app(1280);
  await view.waitFor("id:work-roster-count");
  // The old index table is gone: the roster is rows, not a table.
  expect(view.shows("id:bots-table-head")).toBe(false);
  expect(view.texts()).toContain("客服一号");
  expect(view.texts()).toContain("订单查询");
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-table-head");
  const mission = "先查订单与物流；无法解决时升级给人工，并附上订单号、已尝试的步骤和客户原话。";
  expect(view.texts().join("\n")).toContain(mission);
}, 120_000);

test("TUI: 员工名单英文不伪造计数，错误/空态各有说法", async () => {
  const en = () =>
    open("./bots.harness.tsx", {
      width: 1280,
      locale: "en",
      localeSettings: { languages: ["en"] },
      host: { params: { scenario: "bot-success", chapter: "bots" } },
    });
  const english = await en();
  await english.waitFor("id:work-roster-count");
  expect(english.shows("id:bots-table-head")).toBe(false);
  expect(english.texts()).toContain("New employee");
  expect(english.texts().join("\n")).toContain("No sessions yet");

});

test("TUI: 员工名单英文错误面——不伪造 0 employees", async () => {
  const error = await open("./bots.harness.tsx", {
    width: 1280,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { scenario: "bot-error", chapter: "bots" } },
  });
  await error.waitFor("id:work-roster-error");
  const errorText = error.texts().join("\n");
  // A failed read is not "0 employees": the count is withheld.
  expect(errorText).not.toContain("0 employees");
  expect(error.texts()).toContain("Could not read the roster");
});

test("TUI: 员工名单英文空态——空态创建入口在、新建按钮不在", async () => {
  const empty = await harness(390, { scenario: "bot-empty", chapter: "bots" });
  await empty.waitFor("id:work-roster-empty");
  expect(empty.shows("id:work-new-bot")).toBe(false);
  expect(empty.shows("id:work-roster-empty-create")).toBe(true);
});

test("TUI: 团队索引英文空态——空态创建入口在、新建按钮不在", async () => {
  const teamsEmpty = await harness(390, { scenario: "team-empty", chapter: "teams" });
  await teamsEmpty.waitFor("id:teams-index-empty");
  expect(teamsEmpty.shows("id:teams-create")).toBe(false);
  expect(teamsEmpty.shows("id:teams-empty-create")).toBe(true);
}, 120_000);
