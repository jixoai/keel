// English coverage for the identity surfaces this change delivers: accounts,
// permission groups, the Bot index/detail and Settings → Appearance. Fixture
// names (people, Bots, custom groups, key labels), server/audit prose and the
// global system bar stay as data.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const en = () => setLocale("en");
afterEach(() => setLocale(null));
const app = (width = 1440) => {
  en();
  return open("../../../App.tsx", {
    width,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { fixture: true } },
  });
};
const openIdentity = async (view: Awaited<ReturnType<typeof app>>) => {
  await view.press("id:books-settings");
  await view.waitFor("id:settings-page");
  await view.press("id:settings-section-general");
  await view.waitFor("id:settings-chapters");
  await view.press("id:books-chapter-identity");
  await view.waitFor("id:identity-index");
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
];
/** The TUI host abbreviates the global system bar to these labels; they are
 * shell chrome, not a delivered surface. Filtered as whole text nodes so the
 * delivered screens are still checked character for character. */
const SYSTEM_BAR_CHROME = new Set(["声", "音设", "通知2", "浅色", "设置", "命令"]);
const expectNoChineseUi = (texts: string[]) => {
  let joined = texts
    .filter((text) => !SYSTEM_BAR_CHROME.has(text))
    .join("\n");
  // Longest first: the full fixture sentence must go before its prefix.
  for (const data of [...FIXTURE_DATA].sort((left, right) => right.length - left.length)) {
    joined = joined.split(data).join("");
  }
  expect(joined).not.toMatch(/[\u3400-\u9fff]/);
};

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

test("English: Settings → Appearance is translated", async () => {
  const view = await app();
  await view.press("id:books-settings");
  await view.waitFor("id:settings-page");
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

test("English: Bot index and identity page labels are translated", async () => {
  const view = await app();
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  const index = view.texts().join("\n");
  expect(index).toContain("Employees");
  expect(index).toContain("Available");
  expect(index).not.toContain("全部模型类型");
  await view.press("label:Open Bot 客服一号");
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
  expectNoChineseUi(view.texts());
});

test("English: Bot work, keys, sessions and try run are translated", async () => {
  const view = await app();
  await view.press("id:books-chapter-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:Open Bot 客服一号");
  await view.waitFor("id:bot-capabilities");

  await view.press("id:bot-section-work");
  await view.waitFor("id:bot-work");
  let page = view.texts().join("\n");
  expect(page).toContain("Work instruction");
  expect(page).toContain("Model kind");
  expect(page).toContain("Tools");
  expect(page).not.toContain("工作说明");
  expect(page).not.toContain("模型类型决定");
  expectNoChineseUi(view.texts());

  await view.press("id:bot-section-keys");
  await view.waitFor("id:bot-keys");
  page = view.texts().join("\n");
  expect(page).toContain("Issue key");
  expect(page).toContain("Revoked");
  expect(page).toContain("Last used");
  expect(page).not.toContain("签发密钥");
  expect(page).not.toContain("已吊销");
  expect(page).not.toContain("未命名密钥");
  expectNoChineseUi(view.texts());

  await view.press("id:bot-section-sessions");
  await view.waitFor("id:bot-sessions");
  page = view.texts().join("\n");
  expect(page).toContain("Recent sessions");
  expect(page).toContain("Go to workspace");
  expect(page).not.toContain("去工作区");
  expectNoChineseUi(view.texts());

  await view.press("id:bot-try");
  await view.waitFor("id:bot-try-run");
  page = view.texts().join("\n");
  expect(page).toContain("Start try run");
  expect(page).toContain("Check order delivery");
  expect(page).not.toContain("开始试跑");
  expect(page).not.toContain("试跑任务");
  expect(page).not.toContain("查订单物流");
  expectNoChineseUi(view.texts());
});

test("English: phone Bot capability rows translate scope and grant titles", async () => {
  const view = await app(390);
  await view.press("id:books-tab-bots");
  await view.waitFor("id:bots-head");
  await view.press("label:Open Bot 客服一号");
  await view.waitFor("id:bot-capabilities");
  const page = view.texts().join("\n");
  expect(page).toContain("Account scope");
  expect(page).toContain("Effective");
  expect(page).toContain("Bot grant");
  expect(page).not.toContain("账号范围");
  expect(page).not.toContain("有效能力");
  expect(page).not.toContain("Bot 授权");
  expectNoChineseUi(view.texts());
});
