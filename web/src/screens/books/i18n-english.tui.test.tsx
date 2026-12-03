// English coverage for the identity surfaces this change delivers: accounts,
// permission groups, the Bot index/detail and Settings → Appearance. Fixture
// names (people, custom groups) and server/audit prose stay as data.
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
