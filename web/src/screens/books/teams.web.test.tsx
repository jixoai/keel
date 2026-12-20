// Teams mission tooltip (Slice 5 P2): the cell keeps two lines, but the full
// sentence is reachable on hover. Browser-only: a terminal has no pointer.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { openPrimaryNav, openSettings } from "../shell-test-helpers";

setLocale("zh-CN");
const MISSION = "在 4 小时内解决客户问题。先查订单与物流；无法解决时升级给人工，并附上订单号、已尝试的步骤和客户原话。";

async function browserTarget(view: Awaited<ReturnType<typeof open>>) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

test("WEB: Teams mission shows its full text in a tooltip on hover", async () => {
  const view = await open("../../../App.tsx", {
    width: 1280,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  await openPrimaryNav(view, "teams");
  await view.waitFor("id:teams-table-head", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain(MISSION);
  await view.hover(`text:${MISSION}`);
  await view.waitUntil(() => view.texts().filter((text) => text === MISSION).length > 1, { timeout: 10_000 });
  expect(view.texts().filter((text) => text === MISSION).length).toBeGreaterThan(1);
}, 120_000);
