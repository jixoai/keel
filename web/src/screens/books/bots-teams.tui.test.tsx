// TUI verification for the 员工 / 团队 / 运行 chapters — change
// keel-bot-identity-access, A4.4b.
//
// Success faces run on the fixture transport (the design board's sample
// deployment): six Bots, three teams and one real (in-memory) run ledger. The
// five states run in a harness inside the app's module graph, because a test's
// module graph is not the app's.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { Storage } from "nsh";
import { LOCALE_STORAGE_KEY } from "../../ui/locale";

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

test("TUI: 新建 Bot 表单——名字/账号用户名/人设/模型四个 Field，缺项不可提交", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("id:bots-create");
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
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("id:bots-create");
  await view.waitFor("id:bot-create-dialog");
  await view.type("id:bot-create-name", "精灵验收");
  await view.type("id:bot-create-username", "sprite-acceptance");
  await view.type("id:bot-create-persona", "你是验收精灵。先核对事实，再回答；无法核实就升级人工。");
  await view.press("id:bot-create-model");
  await view.press("text:DeepSeek V4.1 Flash · s2api");
  expect(view.enabled("id:bot-create-confirm")).toBe(true);
  await view.press("id:bot-create-confirm");
  // The created Bot opens; its identity shows the name and the persona role.
  await view.waitFor("id:bot-capabilities");
  expect(view.shows("id:bot-create-dialog")).toBe(false);
  expect(view.texts()).toContain("精灵验收");
  expect(view.texts().join("\n")).toContain("归属者");
  // The inline create refreshed the profile projection: the persona is no
  // longer "未读取" after the new Bot opens.
  expect(view.texts().join("\n")).not.toContain("人设未读取");

  // The same flow created the account: it is searchable in the identity index.
  await view.press("id:books-settings");
  await view.waitFor("id:settings-page");
  await view.press("id:settings-group-team");
  await view.press("id:settings-section-team");
  await view.waitFor("id:settings-chapters");
  await view.press("id:books-chapter-identity");
  await view.waitFor("id:identity-index");
  await view.type("id:accounts-search", "sprite-acceptance");
  expect(view.texts()).toContain("精灵验收");
});

test("TUI: 新建 Bot 失败按 code/字段归因——同名、用户名占用、格式错误", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("id:bots-create");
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
  await view.waitFor("id:bots-head");
  await view.press("id:bots-create");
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
  await view.waitFor("id:bots-head");
  await view.press("id:bots-create");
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
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  await view.press("id:teams-create");
  await view.waitFor("id:team-create-dialog");
  const form = view.texts().join("\n");
  expect(form).toContain("团队名");
  expect(form).toContain("使命");
  expect(form).toContain("队长");
  expect(view.enabled("id:team-create-confirm")).toBe(false);
});

test("TUI: 员工索引——真实 Bot、账号、模型、状态与筛选", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  expect(view.texts()).toContain("客服一号");
  expect(view.texts()).toContain("订单查询");
  expect(view.texts()).toContain("财务助手");
  expect(view.texts()).toContain("已归档");
  // The shell's top band is the brand / plugin strip; the chapter rail carries
  // the destinations, and no gray 「未连接」 sits on a page that never opened a
  // stream.
  expect(view.texts()).toContain("KEEL");
  expect(view.shows("id:books-rail")).toBe(true);
  expect(view.texts()).not.toContain("未连接");
  // No implementation language leaks into the product copy.
  const screen = view.texts().join("\n");
  expect(screen).not.toContain("A4.4b");
  expect(screen).not.toContain("这一片");

  // Status filter: archived only.
  await view.press("label:按状态筛选");
  await view.press("text:已归档 >> nth=1");
  await view.waitFor("text:财务助手");
  expect(view.texts()).not.toContain("客服一号");

  // Search finds by name.
  await view.press("label:按状态筛选");
  await view.press("text:全部状态");
  await view.type("id:bots-search", "退款");
  expect(view.texts()).toContain("退款专员");
  expect(view.texts()).not.toContain("订单查询");
});

test("TUI: Bot 页——五列能力表、Harness 编辑、账本高危确认", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:打开 Bot 客服一号");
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
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:打开 Bot 客服一号");
  await view.waitFor("id:bot-capabilities");
  await view.press("id:bot-section-work");
  await view.waitFor("id:bot-work");
  expect(view.texts()).toContain("模型类型");
  expect(view.texts()).toContain("默认模型");
  expect(view.texts()).toContain("工作说明");
  await view.type("id:bot-instruction", "先查订单，再拟回复；金额异常时升级人工。");
  await view.waitFor("text:/有未保存的变更/");
  await view.press("id:bot-save");
  await view.waitFor("text:确认 1 项变更");
  await view.press("id:bot-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: Bot 页——高危能力保存必须先勾选", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:打开 Bot 客服一号");
  await view.waitFor("id:bot-capabilities");
  // 读取密钥值 is a critical key the account does not hold; allowing it in the
  // harness is still a high-risk edit and must be confirmed.
  await view.press("label:读取密钥值 的 Bot 授权");
  await view.press("text:允许 >> nth=8");
  await view.waitFor("text:1 项高危 · 需确认");
  await view.press("id:bot-save");
  await view.waitFor("text:确认 1 项变更");
  expect(view.texts().join("\n")).toContain("勾选后才能登记");
  await view.press("id:bot-high-risk-secret.read.value");
  await view.press("id:bot-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: Bot 页——密钥列表、签发（明文只显示一次）与吊销", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:打开 Bot 客服一号");
  await view.waitFor("id:bot-capabilities");
  await view.press("id:bot-section-keys");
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
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:打开 Bot 客服一号");
  await view.waitFor("id:bot-capabilities");
  await view.press("label:试跑这个 Bot");
  await view.waitFor("id:bot-try-run");
  await view.press("id:bot-try-run");
  await view.waitFor("id:bot-try-success");
  expect(view.texts().join("\n")).toContain("这一轮已经创建了会话");
  expect(view.texts()).toContain("打开会话");
});

test("TUI: 团队索引——队长、使命、状态与待处理", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  expect(view.texts()).toContain("客服团队");
  expect(view.texts()).toContain("内容运营");
  expect(view.texts()).toContain("财务对账");
  expect(view.texts()).toContain("有成员需处理");
  // The cross-object todo count left the top band (A4.4f); the team page's own
  // summary still reports the same pending item.
  expect(view.texts().join("\n")).toContain("1 项待处理");
});

test("TUI: 团队页——使命、名单、启动前检查与启动", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服团队");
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
  expect(view.texts()).toContain("客服团队");
  expect(view.texts()).toContain("售后升级");
  expect(view.texts().join("\n")).toContain("缺「调用 Bot」能力");
});

test("TUI: 团队页——添加成员走账本确认", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服团队");
  await view.waitFor("id:team-roster");
  await view.press("id:team-add-member");
  await view.waitFor("id:team-member-search");
  await view.press("label:加入 管家");
  await view.waitFor("text:/有未保存的变更/");
  await view.press("id:team-save");
  await view.waitFor("text:确认 1 项变更");
  expect(view.texts().join("\n")).toContain("管家");
  await view.press("id:team-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
  expect(view.texts().join("\n")).toContain("6 名成员");
});

test("TUI: 团队页——更换队长必须高危确认", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服团队");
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
  await view.press("id:team-high-risk-captain");
  await view.press("id:team-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: Bot 头像——文字输入保存后存储的是图片引用", async () => {
  const view = await harness(1440, { scenario: "bot-ok", chapter: "bots" });
  await view.waitFor("id:bots-head");
  await view.press("label:打开 Bot 客服一号");
  await view.waitFor("id:bot-capabilities");
  await view.press("id:bot-section-identity");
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
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:打开 Bot 客服一号");
  await view.waitFor("id:bot-capabilities");
  await view.press("id:bot-section-identity");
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
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:打开 Bot 客服一号");
  await view.waitFor("id:bot-capabilities");
  await view.press("label:更多 Bot 操作");
  await view.press("text:归档 Bot");
  await view.waitFor("id:bot-archive-dialog");
  await view.press("id:bot-archive-dialog-confirm");
  await view.waitFor("text:/Bot 已归档/");
  expect(view.texts()).toContain("已归档");
});

test("TUI: 团队页——使命保存走账本确认", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服团队");
  await view.waitFor("id:team-roster");
  await view.press("id:team-section-mission");
  await view.waitFor("id:team-mission");
  await view.type("id:team-mission-input", "更新后的使命：先查订单，再升级人工。");
  await view.waitFor("text:/有未保存的变更/");
  await view.press("id:team-save");
  await view.waitFor("text:确认 1 项变更");
  expect(view.texts().join("\n")).toContain("影响下一次启动");
  await view.press("id:team-ledger-confirm");
  await view.waitFor("text:/已登记 1 项变更/");
});

test("TUI: 运行页——泳道、失败横条、默认失败检查器与图切换", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服团队");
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
  // Tools come from the captain's own ledger.
  expect(view.texts()).toContain("运行事件");

  await view.press("id:run-mode-graph");
  await view.waitFor("id:run-graph");
  expect(view.texts()).toContain("下发使命");
  await view.press("id:run-mode-lanes");
  await waitRun(view);
});

test("TUI: 团队页——启动后出现最近运行入口", async () => {
  const view = await app(1440);
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服团队");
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
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head");
  await view.press("label:打开团队 客服团队");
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

test("TUI: 四档——1440 页边+检查器、1024 页边、768 摘要带+检查器入口、390 时间线", async () => {
  const wide = await app(1440);
  await wide.press("id:books-chapter-bots");
  await wide.waitFor("id:bots-head");
  await wide.press("label:打开 Bot 客服一号");
  await wide.waitFor("id:bot-spine");
  expect(wide.shows("id:bot-segment")).toBe(false);

  const mid = await app(1024);
  await mid.press("id:books-chapter-bots");
  await mid.waitFor("id:bots-head");
  await mid.press("label:打开 Bot 客服一号");
  await mid.waitFor("id:bot-spine");

  const pad = await app(768);
  await pad.press("id:books-chapter-bots");
  await pad.waitFor("id:bots-head");
  await pad.press("label:打开 Bot 客服一号");
  await pad.waitFor("id:bot-segment");
  expect(pad.shows("id:bot-spine")).toBe(false);

  const phone = await app(390);
  await phone.press("id:books-tab-bots");
  await phone.waitFor("id:bots-head");
  await phone.press("label:打开 Bot 客服一号");
  await phone.waitFor("id:bot-segment");
  expect(phone.shows("id:bot-spine")).toBe(false);
  expect(phone.shows("id:bot-mobile-bar")).toBe(true);
});

test("TUI: 运行页四档——768 检查器入口、390 时间线与检查器 Sheet", async () => {
  const pad = await app(768);
  await pad.press("id:books-chapter-teams");
  await pad.waitFor("id:teams-head");
  await pad.press("label:打开团队 客服团队");
  await pad.waitFor("id:team-roster");
  await pad.press("id:team-start");
  await pad.waitFor("id:team-start-dialog");
  await pad.press("id:team-start-dialog-confirm");
  await waitRun(pad);
  expect(pad.shows("id:run-inspector-entry")).toBe(true);
  await pad.press("id:run-open-inspector");
  await pad.waitFor("text:对象归属者");

  const phone = await app(390);
  await phone.press("id:books-tab-teams");
  await phone.waitFor("id:teams-head");
  await phone.press("label:打开团队 客服团队");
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
  await loading.waitFor("id:bots-index-loading");
  // The Bot table is four tracks with an avatar in the first; the skeleton
  // renders the same tracks, so a lost text bar is visible to this test.
  for (const index of [0, 1, 2, 3]) {
    expect(loading.shows(`id:skeleton-head-bar-${index}`)).toBe(true);
    expect(loading.shows(`id:skeleton-row-0-bar-${index}`)).toBe(true);
  }
  expect(loading.shows("id:skeleton-row-0-lead")).toBe(true);
  const loadedBots = await harness(1440, { scenario: "bots-success", chapter: "bots" });
  await loadedBots.waitFor("id:bots-table-head", { timeout: 20_000 });
  for (const index of [0, 1, 2, 3]) {
    expect(loading.layout(`id:skeleton-head-cell-${index}`)?.x).toBe(loadedBots.layout(`id:bots-head-cell-${index}`)?.x);
  }

  const empty = await harness(1440, { scenario: "bot-empty", chapter: "bots" });
  await empty.waitFor("id:bots-index-empty");
  expect(empty.texts()).toContain("还没有 AI 员工");

  const broken = await harness(1440, { scenario: "bot-error", chapter: "bots" });
  await broken.waitFor("id:bots-index-error");
  expect(broken.texts()).toContain("没能读到 Bot 列表");
  expect(broken.texts()).toContain("请求编号 k-test-1");

  const denied = await harness(1440, { scenario: "bot-permission", chapter: "bots" });
  await denied.waitFor("id:page-permission");
  expect(denied.texts().join("\n")).toContain("需要「查看 Bot」能力");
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
  expect(denied.texts()).toContain("客服团队");
});

test("TUI: 员工 / 团队详情五态——错误带请求编号与重试", async () => {
  const bot = await harness(1440, { scenario: "bot-detail-error", chapter: "bots" });
  await bot.waitFor("id:bots-head");
  await bot.press("label:打开 Bot 客服一号");
  await bot.waitFor("id:bot-error");
  expect(bot.texts()).toContain("没能读到这个 Bot");
  expect(bot.texts()).toContain("请求编号 k-test-1");

  const team = await harness(1440, { scenario: "team-detail-error", chapter: "teams" });
  await team.waitFor("id:teams-head");
  await team.press("label:打开团队 客服团队");
  await team.waitFor("id:team-error");
  expect(team.texts()).toContain("没能读到这个团队");
  expect(team.texts()).toContain("请求编号 k-test-1");
});

test("TUI: 内联 Bot 创建四键门控；新建精灵同样需要 bot.create", async () => {
  const noProfile = await harness(1440, { scenario: "no-profile-manage", chapter: "bots" });
  await noProfile.waitFor("id:bots-head");
  expect(noProfile.shows("id:bots-create")).toBe(false);
  expect(noProfile.shows("id:bots-create-sprite")).toBe(false);

  // bot.create alone is not enough to create an identity: bot-operator has no
  // account/role/profile document keys, so neither create action appears.
  const operator = await harness(1440, { scenario: "bot-operator", chapter: "bots" });
  await operator.waitFor("id:bots-head");
  expect(operator.shows("id:bots-create")).toBe(false);
  expect(operator.shows("id:bots-create-sprite")).toBe(false);

  // 新建精灵账号 opens the same account dialog in fixed sprite mode, but a
  // 精灵 is a real Bot: the submit path calls POST /v1/bots, which requires
  // bot.create first. Identity-only (no bot.create) cannot start it.
  const identityOnly = await harness(1440, { scenario: "identity-only", chapter: "bots" });
  await identityOnly.waitFor("id:bots-head");
  expect(identityOnly.shows("id:bots-create")).toBe(false);
  expect(identityOnly.shows("id:bots-create-sprite")).toBe(false);

  // Adding bot.create completes the server's inline-create gate, so the sprite
  // entry appears and opens the fixed-type dialog.
  const spriteCreator = await harness(1440, { scenario: "identity-bot-create", chapter: "bots" });
  await spriteCreator.waitFor("id:bots-head");
  expect(spriteCreator.shows("id:bots-create")).toBe(true);
  expect(spriteCreator.shows("id:bots-create-sprite")).toBe(true);
  await spriteCreator.press("id:bots-create-sprite");
  await spriteCreator.waitFor("id:account-create-dialog");
  expect(spriteCreator.texts().join("\n")).toContain("从 Bot 页打开：类型固定为精灵。");
});
test("TUI: Teams English — index, table and detail are coherent English", async () => {
  const view = await open("../../../App.tsx", {
    width: 1280,
    height: 900,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { fixture: true } },
  });
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-head", { timeout: 20_000 });
  const index = view.texts().join("\n");
  expect(index).toContain("Teams");
  expect(index).toContain("New team");
  expect(index).toContain("All statuses");
  expect(index).toContain("Captain");
  expect(index).toContain("Mission");
  expect(index).toContain("Status");
  expect(index).not.toContain("给团队一句使命");
  await view.press("label:Open team 客服团队");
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
  const check = async (params: Record<string, string>, capability: string) => {
    const denied = await enHarness(params);
    await denied.waitFor("id:page-permission");
    const text = denied.texts().join("\n");
    expect(text).toContain("You do not have permission to view this page");
    expect(text).toContain(capability);
    expect(text).toContain("Copy request");
    expect(text).toContain("Back to workspace");
    expect(text).not.toContain("你没有");
    expect(text).not.toContain("复制申请说明");
    const page = denied.layout("id:page-permission");
    const back = denied.layout("id:page-permission-back");
    const copy = denied.layout("id:page-permission-copy");
    for (const [label, box] of [["page", page], ["back", back], ["copy", copy]] as const) {
      expect({ label, inside: !!box && box.x >= 0 && box.x + box.width <= 390 + 4 && box.y >= 0 }).toEqual({
        label,
        inside: true,
      });
    }
  };
  await check({ scenario: "bot-permission", chapter: "bots" }, "View Bots");
  await check({ scenario: "team-permission", chapter: "teams" }, "View teams");
}, 120_000);

test("TUI: Slice 4 P2 — Bots 表头合并模型列；Teams 使命在 1280 完整", async () => {
  const view = await app(1280);
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-table-head");
  // The low-signal “Model kind” column is merged into the model cell; its
  // English header used to wrap into two lines at 1280.
  expect(view.count("id:bots-table-head >> text:模型类型")).toBe(0);
  expect(view.count("id:bots-table-head >> text:默认模型")).toBe(1);
  expect(view.texts()).toContain("DeepSeek V4.1 Flash");
  await view.press("id:books-chapter-teams");
  await view.waitFor("id:teams-table-head");
  // The fixture mission is longer than the old 200px column; the table must
  // carry the whole sentence, not a 12-character ellipsis.
  const mission = "先查订单与物流；无法解决时升级给人工，并附上订单号、已尝试的步骤和客户原话。";
  expect(view.texts().join("\n")).toContain(mission);
  // The table cell keeps two lines and the full sentence is still rendered
  // there; the tooltip/accessibility wrapper is asserted by the component
  // wiring (the kit's Tooltip tests), not by a TUI label lookup.
}, 120_000);

test("TUI: Slice 4 P2 — Bots 英文表头不折行，错误/空态不伪造计数与重复 Add", async () => {
  const en = () =>
    open("./bots.harness.tsx", {
      width: 1280,
      locale: "en",
      localeSettings: { languages: ["en"] },
      host: { params: { scenario: "bot-success" } },
    });
  const english = await en();
  await english.waitFor("id:bots-table-head");
  expect(english.count("id:bots-table-head >> text:Model kind")).toBe(0);
  expect(english.count("id:bots-table-head >> text:Default model")).toBe(1);

  const error = await harness(1280, { scenario: "bot-error", chapter: "bots" });
  await error.waitFor("id:bots-index-error");
  const errorText = error.texts().join("\n");
  expect(errorText).not.toContain("0 个 Bot");
  expect(errorText).not.toContain("0 个可用");

  const empty = await harness(390, { scenario: "bot-empty", chapter: "bots" });
  await empty.waitFor("id:bots-index-empty");
  expect(empty.shows("id:bots-create")).toBe(false);
  expect(empty.shows("id:bots-empty-create")).toBe(true);

  const teamsEmpty = await harness(390, { scenario: "team-empty", chapter: "teams" });
  await teamsEmpty.waitFor("id:teams-index-empty");
  expect(teamsEmpty.shows("id:teams-create")).toBe(false);
  expect(teamsEmpty.shows("id:teams-empty-create")).toBe(true);
}, 120_000);
