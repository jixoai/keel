// TUI geometry · the identity tables' columns — issue #94, P0-1/P0-2.
//
// This is a product smoke, not the regression guard: the TUI engine lays every
// flex cell out at an equal track width, so the old flex table and the template
// table both look aligned here. The mechanism is pinned by
// `web/src/ui/kit/components/table-layout.test.tsx` (rows receive the template,
// cells carry no width, a columns+width cell throws, track/cell counts must
// agree) and by `scripts/table-columns.mjs` (the five screens still declare
// `columns`, carry no `Th`/`Td` width, and the employee status track is wide
// enough for two badges). The packaged web evidence script measures the real
// absolute boxes at 1024/1280/1440.
//
// What this file still catches in the TUI engine: the five product tables
// render their declared column count, every header cell lines up with its data
// cell, and the employee status track is at least the two-badge width on every
// row. Accounts and groups render their tables below 1440; at 1440 the identity
// chapter swaps them for the index + detail layout by design.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

type Box = { x: number; y: number; width: number; height: number };

const layout = (app: { layout: (selector: string) => Box | null }, selector: string): Box => {
  const box = app.layout(selector);
  if (!box) throw new Error(`no layout for ${selector}`);
  return box;
};

/** A header cell and its data cell are the same column: same left edge, same
 * width. The message carries the measured delta, so a regression names the
 * pixels (the pre-fix numbers were 32–221px) instead of only "expected 0". */
const assertAligned = (
  app: { layout: (selector: string) => Box | null },
  label: string,
  headSelector: string,
  cellSelector: string,
) => {
  const head = layout(app, headSelector);
  const cell = layout(app, cellSelector);
  const dx = Math.abs(head.x - cell.x);
  const dw = Math.abs(head.width - cell.width);
  expect(`${label} x delta ${dx}`).toBe(`${label} x delta 0`);
  expect(`${label} width delta ${dw}`).toBe(`${label} width delta ${dw <= 1 ? dw : ">1"}`);
};

const openApp = (width: number) => {
  setLocale("zh-CN");
  return open("../../../App.tsx", {
    width,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
};

const toIdentity = async (app: Awaited<ReturnType<typeof openApp>>) => {
  await app.press("id:books-settings");
  await app.waitFor("id:settings-page");
  if (app.shows("id:settings-back-section")) await app.press("id:settings-back-section");
  await app.press("id:settings-group-team");
  await app.press("id:settings-section-team");
  await app.waitFor("id:settings-chapters");
  await app.press("id:books-chapter-identity");
};

const toRecords = async (app: Awaited<ReturnType<typeof openApp>>) => {
  await app.press("id:books-settings");
  await app.waitFor("id:settings-page");
  if (app.shows("id:settings-back-section")) await app.press("id:settings-back-section");
  await app.press("id:settings-group-team");
  await app.press("id:settings-section-team");
  await app.waitFor("id:settings-chapters");
  await app.press("id:books-chapter-records");
  await app.waitFor("id:records-table");
};

for (const width of [1280, 1024, 1440]) {
  test(`TUI ${width}: 员工/团队/账号/权限组/记录的表头压住数据列`, async () => {
    const app = await openApp(width);

    // 员工 — the row the audit measured (客服一号).
    await app.press("id:books-chapter-bots");
    await app.waitFor("id:bots-table");
    const botRow = "id:bot-row-ee6e29c9-1111-4111-8111-ee6e29c9ee6e";
    assertAligned(app, `${width} bots Bot`, "id:bots-table-head >> role:columnheader[Bot]", `${botRow} >> role:cell[客服一号 ee6e29c9-1111-4111-8111-ee6e29c9ee6e]`);
    assertAligned(app, `${width} bots account`, "id:bots-table-head >> role:columnheader[所属账号]", `${botRow} >> role:cell[李娜]`);
    assertAligned(app, `${width} bots kind`, "id:bots-table-head >> role:columnheader[模型类型]", `${botRow} >> role:cell[文本]`);
    assertAligned(app, `${width} bots model`, "id:bots-table-head >> role:columnheader[默认模型]", `${botRow} >> role:cell[DeepSeek V4.1 Flash s2api]`);
    assertAligned(app, `${width} bots status`, "id:bots-table-head >> role:columnheader[状态]", `${botRow} >> role:cell[可用 已共享 1]`);
    // P0-2: the two-badge state needs ≥126px (24 padding + 38 + 4 gap + 60).
    // TUI cells resolve the same track; every row is measured, not just the
    // first, because the badge set differs per row.
    const botRows: Array<[string, string]> = [
      ["da2c36be-1111-4111-8111-da2c36beda2c", "可用"],
      ["ee6e29c9-1111-4111-8111-ee6e29c9ee6e", "可用 已共享 1"],
      ["184367c8-1111-4111-8111-184367c81843", "可用"],
      ["f4920e3e-1111-4111-8111-f4920e3ef492", "可用"],
      ["691a7bf8-1111-4111-8111-691a7bf8691a", "可用"],
      ["e769e876-1111-4111-8111-e769e876e769", "可用"],
      ["2a1ff9d4-1111-4111-8111-2a1ff9d42a1f", "已归档"],
    ];
    for (const [botId, statusText] of botRows) {
      const status = layout(app, `id:bot-row-${botId} >> role:cell[${statusText}]`);
      expect(`${width} bot ${botId.slice(0, 8)} status width ${status.width}`).toBe(
        `${width} bot ${botId.slice(0, 8)} status width ${status.width >= 126 ? status.width : "<126"}`,
      );
    }

    // 团队 — the row the audit measured (客服团队).
    await app.press("id:books-chapter-teams");
    await app.waitFor("id:teams-table");
    const teamRow = "id:team-row-bfb7f85f-1111-4111-8111-bfb7f85fbfb7";
    assertAligned(app, `${width} teams name`, "id:teams-table-head >> role:columnheader[团队]", `${teamRow} >> role:cell[客服团队 bfb7f85f-1111-4111-8111-bfb7f85fbfb7]`);
    assertAligned(app, `${width} teams captain`, "id:teams-table-head >> role:columnheader[队长]", `${teamRow} >> role:cell[客服一号]`);
    assertAligned(app, `${width} teams mission`, "id:teams-table-head >> role:columnheader[使命]", `${teamRow} >> role:cell[在 4 小时内解决客户问题。先查订单与物流；无法解决时升级给人工，并附上订单号、已尝试的步骤和客户原话。]`);
    assertAligned(app, `${width} teams members`, "id:teams-table-head >> role:columnheader[成员]", `${teamRow} >> role:cell[5]`);
    assertAligned(app, `${width} teams status`, "id:teams-table-head >> role:columnheader[状态]", `${teamRow} >> role:cell[待启动]`);

    if (width < 1440) {
      // 账号 — the same Th/Td pair; at 1440 identity is index + detail.
      await toIdentity(app);
      await app.waitFor("id:accounts-table");
      const accountRow = "id:account-row-0032aff0-1111-4111-8111-0032aff00032";
      assertAligned(app, `${width} accounts name`, "id:accounts-table-head >> role:columnheader[账号]", `${accountRow} >> role:cell[李娜 lina]`);
      assertAligned(app, `${width} accounts type`, "id:accounts-table-head >> role:columnheader[类型]", `${accountRow} >> role:cell[用户]`);
      assertAligned(app, `${width} accounts groups`, "id:accounts-table-head >> role:columnheader[权限组]", `${accountRow} >> role:cell[租户管理员（内置组） · 客服组 · Bot 运营]`);
      assertAligned(app, `${width} accounts status`, "id:accounts-table-head >> role:columnheader[状态]", `${accountRow} >> role:cell[启用]`);

      // 权限组 — the groups table's own template (four fixed tracks).
      await app.press("id:identity-segment-groups");
      await app.waitFor("id:groups-table");
      const groupRow = "id:group-row-4a856a81-1111-4111-8111-4a856a814a85";
      assertAligned(app, `${width} groups name`, "id:groups-table-head >> role:columnheader[权限组]", `${groupRow} >> role:cell[客服组]`);
      assertAligned(app, `${width} groups type`, "id:groups-table-head >> role:columnheader[类型]", `${groupRow} >> role:cell[自定义]`);
      assertAligned(app, `${width} groups members`, "id:groups-table-head >> role:columnheader[成员]", `${groupRow} >> role:cell[8 人]`);
      assertAligned(app, `${width} groups capabilities`, "id:groups-table-head >> role:columnheader[能力]", `${groupRow} >> role:cell[6 项]`);
    }

    // 记录 — the ledger's fifth table on the shared pair.
    await toRecords(app);
    const recordRow = "id:record-row-ev-7";
    assertAligned(app, `${width} records time`, "id:records-table-head >> role:columnheader[时间]", `${recordRow} >> role:cell[今天 09:18]`);
    assertAligned(app, `${width} records event`, "id:records-table-head >> role:columnheader[事件]", `${recordRow} >> role:cell[签发 Bot 密钥]`);
    assertAligned(app, `${width} records actor`, "id:records-table-head >> role:columnheader[操作者]", `${recordRow} >> role:cell[李娜]`);
    assertAligned(app, `${width} records object`, "id:records-table-head >> role:columnheader[对象]", `${recordRow} >> role:cell[客服一号 · 生产 Webhook]`);
    assertAligned(app, `${width} records result`, "id:records-table-head >> role:columnheader[结果]", `${recordRow} >> role:cell[成功]`);
  }, 90000);
}
