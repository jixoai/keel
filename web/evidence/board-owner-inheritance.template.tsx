// Issue #203 UI evidence — not a discovered test (`.template.tsx`).
// The runner copies it to `web/board-owner-inheritance.test.tsx`, substitutes
// __REPORT_DIR__, runs `nsh test --target web`, and removes the copy.
//
// The sheet is a real state transition: the TUI harness opens the channel
// management sheet, the test presses 所有者 on work/production, and the fixture
// transport reports the owner inherited from `work`. No mock image is used.
import { open, test } from "nsh/test";

const OUT = "__REPORT_DIR__/shots";

const view = (width: number, height: number) =>
  open("./src/screens/board/harness.tsx", {
    width,
    height,
    host: { params: { scenario: "channel-manage" } },
  });

const shot = async (
  app: { screenshot: (path?: string | null) => Promise<Uint8Array> },
  name: string,
) => {
  await app.screenshot(`${OUT}/${name}.png`);
};

const inside = (
  app: { layout: (selector: string) => { x: number; width: number } | null },
  selector: string,
  width: number,
) => {
  const box = app.layout(selector);
  if (!box) throw new Error(`no layout for ${selector}`);
  if (box.x < 0 || box.x + box.width > width + 1) {
    throw new Error(`${selector} overflows ${width}px: x=${box.x} width=${box.width}`);
  }
};

const assertInherited = (app: { texts: () => string[] }, where: string) => {
  const text = app.texts().join("\n");
  if (!text.includes("继承自 work")) throw new Error(`${where} lacks the inherited label:\n${text}`);
  if (!text.includes("1 位继承")) throw new Error(`${where} lacks the inherited count:\n${text}`);
  if (!text.includes("父频道所有者自动继承")) throw new Error(`${where} lacks the inherit explanation:\n${text}`);
};

const assertGroup = (app: { texts: () => string[] }, where: string) => {
  const text = app.texts().join("\n");
  if (!text.includes("群组 tenant-admin（系统授权）")) throw new Error(`${where} lacks tenant-admin:\n${text}`);
  if (!text.includes("群组 bot-operator（系统授权）")) throw new Error(`${where} lacks bot-operator:\n${text}`);
};

test("board evidence: inherited owner sheet 1440", async () => {
  const app = await view(1440, 900);
  await app.waitFor("id:board-channel-manage-row-work/production", { timeout: 20_000 });
  await app.press("id:board-channel-owners-work/production");
  await app.waitFor("text:/继承自 work/", { timeout: 20_000 });
  assertInherited(app, "1440");
  inside(app, "id:board-channel-manage-row-work/production", 1440);
  await shot(app, "owner-inherited-1440x900");
}, 300_000);

test("board evidence: inherited owner sheet 390", async () => {
  const app = await view(390, 844);
  await app.waitFor("id:board-channel-manage-row-work/production", { timeout: 20_000 });
  await app.press("id:board-channel-owners-work/production");
  await app.waitFor("text:/继承自 work/", { timeout: 20_000 });
  assertInherited(app, "390");
  await shot(app, "owner-inherited-390x844");
}, 300_000);

const groupView = (width: number, height: number) =>
  open("./src/screens/board/harness.tsx", {
    width,
    height,
    host: { params: { scenario: "channel-manage-group" } },
  });

test("board evidence: group-owned superagent sheet 1440", async () => {
  const app = await groupView(1440, 900);
  await app.waitFor("id:board-channel-manage-row-superagent", { timeout: 20_000 });
  await app.press("id:board-channel-owners-superagent");
  await app.waitFor("text:/群组 tenant-admin（系统授权）/", { timeout: 20_000 });
  assertGroup(app, "group 1440");
  await shot(app, "owner-group-superagent-1440x900");
}, 300_000);

test("board evidence: group-owned superagent sheet 390", async () => {
  const app = await groupView(390, 844);
  await app.waitFor("id:board-channel-manage-row-superagent", { timeout: 20_000 });
  await app.press("id:board-channel-owners-superagent");
  await app.waitFor("text:/群组 tenant-admin（系统授权）/", { timeout: 20_000 });
  assertGroup(app, "group 390");
  await shot(app, "owner-group-superagent-390x844");
}, 300_000);
