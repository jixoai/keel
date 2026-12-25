// The answered approval receipt's facts (#228 Slice 3): the card shows the
// server's `answeredBy`/`answeredAt` when the wire carries them, and falls
// back to the neutral "irreversible" note when it does not. Never an invented
// actor or a local-clock timestamp.
import { expect, open, test } from "nsh/test";

const opened = (scenario: string) =>
  open("./approval-conversation.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });

test("TUI: 已答审批——显示服务端审批人与时间", async () => {
  const app = await opened("answered");
  await app.waitFor("id:approval-answered-note", { timeout: 20_000 });
  const note = app.texts().find((text) => text.includes("李娜")) ?? "";
  expect(note).toContain("由 李娜 于");
  expect(note).toContain("确认");
  expect(app.texts().join("\n")).not.toContain("此决定已记录，不可撤销");
}, 120_000);

test("TUI: 已答审批缺审批事实——只显示不可撤销，不编造审批人", async () => {
  const app = await opened("answered-no-facts");
  await app.waitFor("id:approval-answered-note", { timeout: 20_000 });
  const note = app.texts().find((text) => text.includes("不可撤销")) ?? "";
  expect(note).toContain("不可撤销");
  expect(note).not.toContain("由 ");
}, 120_000);
