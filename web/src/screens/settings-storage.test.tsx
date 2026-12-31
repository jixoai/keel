// TUI gate for Settings › Storage (change keel-storage-mounts, Slice 7 UI).
//
// The page must answer, without a config editor:
//   ① what is the core mount and is it healthy?      → the core card
//   ② which engines exist and what do they really do? → the engine cards
//   ③ which mounts are declared and who uses them?    → the mount rows + probe
//   ④ how is the matrix bound, and what does saving do? → the binding card
//   ⑤ how do I add one?                              → the TOML sample (no write)
//
// The harness answers through a real `KeelHttp`, so these tests exercise the
// wire parsing, the store's read/write state machine and the section. They cover
// the five states (loading, empty, error, permission, success) plus the write
// paths: confirm → restart banner, 409 → reload with the winner, 400 → refusal,
// a failed probe on one row only.
import { expect, open, test, type App } from "nsh/test";

const HARNESS = "./settings-storage.harness.tsx";

const openSection = (scenario: string) => open(HARNESS, { host: { params: { scenario } } });

/** Open at a desktop drawing width so the card geometry is the product's. */
const openAt = (scenario: string, width: number, height: number) =>
  open(HARNESS, { width, height, host: { params: { scenario } } });

/** One card's header rail must keep a real text column at `width`: the title on
 * one line (not one CJK glyph per line), inside the card, ending before the
 * trailing control, and clear of the content below. The core card is the
 * reference; the engines and mounts cards are the ones the full-page capture
 * path squeezed (the live layout is what this asserts). */
function expectHeaderRail(app: App, prefix: string, actionTestID?: string): void {
  const card = app.layout(`id:${prefix}`)!;
  const heading = app.layout(`id:${prefix}-heading`)!;
  const title = app.layout(`id:${prefix}-title`)!;
  const content = app.layout(`id:${prefix}-content`)!;
  // The designed rail, not a min-content column (~one glyph ≈ 15).
  expect(heading.width).toBeGreaterThanOrEqual(120);
  // 16pt title: a one-character-per-line wrap would be four line boxes tall.
  expect(title.height).toBeLessThanOrEqual(32);
  // Inside the card and never over the content below it.
  expect(heading.x).toBeGreaterThanOrEqual(card.x);
  expect(heading.x + heading.width).toBeLessThanOrEqual(card.x + card.width);
  expect(heading.y + heading.height).toBeLessThanOrEqual(content.y + 1);
  if (actionTestID !== undefined) {
    const action = app.layout(`id:${actionTestID}`)!;
    expect(heading.x + heading.width).toBeLessThanOrEqual(action.x);
  }
}

const joined = (app: { texts(): string[] }): string => app.texts().join("\n");

test("TUI: 存储——核心挂载卡显示名称/引擎/位置/版本，引擎能力位来自 API", async () => {
  const app = await openSection("list");
  await app.waitFor("id:settings-storage-core");

  const text = joined(app);
  // ① The core card names the mount and its engine/location/revision.
  expect(text).toContain("核心挂载");
  expect(text).toContain("local");
  expect(text).toContain("sqlite");
  expect(text).toContain("/var/lib/keel/keel.db");
  expect(app.shows("id:settings-storage-core-name")).toBe(true);
  expect(app.shows("id:settings-storage-core-revision")).toBe(true);
  // ② The one compiled engine (liustack/sqlite) is on the page with its
  // display name; the removed postgres engine is never rendered.
  expect(text).toContain("liustack/SQLite (embedded)");
  expect(text).not.toContain("PostgreSQL");
  expect(app.shows("id:settings-storage-engine-sqlite")).toBe(true);
  expect(app.shows("id:settings-storage-engine-postgres")).toBe(false);
  // The capability facts are the descriptor's (embedded, single-process, no
  // RLS, no LISTEN/NOTIFY), not hardcoded copy.
  expect(joined(app)).toContain("单进程");
  expect(app.shows("id:settings-storage-engines")).toBe(true);
});

test("TUI: 存储——1440 与 900 宽度下核心/引擎/挂载卡标题栏保持设计宽度，不逐字换行也不压住内容", async () => {
  const app = await openAt("list", 1440, 900);
  await app.waitFor("id:settings-storage-mounts-heading");
  await app.waitFor("id:settings-storage-mount-team-sqlite");

  // The desktop capture's width: every card's left rail is a real column, the
  // mounts rail has no obsolete manual refresh control.
  expectHeaderRail(app, "settings-storage-core", "settings-storage-core-health");
  expectHeaderRail(app, "settings-storage-engines");
  expectHeaderRail(app, "settings-storage-mounts");
  expect(app.shows("id:settings-storage-refresh")).toBe(false);

  // A narrower window keeps the same rail: the design is not a desktop-only
  // width. The TUI target fixes its viewport at open, so this is a second app.
  const narrow = await openAt("list", 900, 900);
  await narrow.waitFor("id:settings-storage-mounts-heading");
  await narrow.waitFor("id:settings-storage-mount-team-sqlite");
  expectHeaderRail(narrow, "settings-storage-core", "settings-storage-core-health");
  expectHeaderRail(narrow, "settings-storage-engines");
  expectHeaderRail(narrow, "settings-storage-mounts");
  expect(narrow.shows("id:settings-storage-refresh")).toBe(false);
});

test("TUI: 存储——mount 行给出脱敏位置、使用方与健康；未检查的 mount 自动测试一次", async () => {
  const app = await openSection("list");
  await app.waitFor("id:settings-storage-mount-local");
  await app.waitFor("id:settings-storage-mount-team-sqlite");
  await app.waitFor("id:settings-storage-mount-archive");

  // A SQLite mount shows its redacted control path, never a secret.
  const text = joined(app);
  expect(text).toContain("/var/lib/keel/team-sqlite.db");
  expect(text).not.toContain("dsn_env");
  // Who uses the mount is the API's `boundScopes`, one badge each.
  expect(app.shows("id:mount-scope-team-sqlite-board")).toBe(true);
  expect(app.shows("id:mount-scope-team-sqlite-superagent")).toBe(true);
  // The unbound archive mount says so, and is degraded rather than blocking.
  expect(app.shows("id:mount-health-archive")).toBe(true);
  expect(text).toContain("未绑定");
  // Health is readable as a word (colour is not the only channel).
  expect(app.shows("id:mount-health-local")).toBe(true);
  expect(app.shows("id:mount-health-team-sqlite")).toBe(true);
});

test("TUI: 存储——每个 mount 的「测试连接」失败只落在该行，页面其余部分照常", async () => {
  const app = await openSection("probe-fail");
  await app.waitFor("id:settings-storage-mount-archive");
  // The probe answered 503 with a readable reason.
  await app.waitFor("id:mount-probe-error-archive", { timeout: 10_000 });
  expect(joined(app)).toContain("database file is not writable");
  // The other mounts still render and the binding matrix is untouched.
  expect(app.shows("id:settings-storage-mount-local")).toBe(true);
  expect(app.shows("id:settings-storage-bindings")).toBe(true);
  // The page's own error face is not raised by a row's probe.
  expect(app.shows("id:settings-storage-error")).toBe(false);
});

test("TUI: 存储——绑定矩阵 core 锁定，board/superagent 可选择并保存（confirm → restart 横幅）", async () => {
  const app = await openSection("list");
  await app.waitFor("id:settings-storage-binding-core");

  // core has no Select: it is a locked badge with the reason.
  expect(app.shows("id:settings-storage-binding-core-select")).toBe(false);
  expect(joined(app)).toContain("固定为 storage.core_mount");
  // The writable scopes do have one.
  expect(app.shows("id:settings-storage-binding-board-select")).toBe(true);
  expect(app.shows("id:settings-storage-binding-superagent-select")).toBe(true);

  // Choose a different target for board, then save: the confirm dialog names the
  // exact change before anything is written. The option rows carry their mount
  // facts, so the press names the row as the popup shows it.
  await app.press("id:settings-storage-binding-board-select");
  await app.press("text:local（core）");
  await app.press("id:settings-storage-save");
  await app.waitFor("id:settings-storage-save-confirm");
  expect(joined(app)).toContain("board：team-sqlite → local");
  // The confirm explains that data is not moved.
  expect(joined(app)).toContain("不会搬运数据");
  await app.press("id:settings-storage-save-confirm-confirm");

  // The write committed: the restart banner is the success face.
  await app.waitFor("id:settings-storage-restart", { timeout: 10_000 });
  expect(joined(app)).toContain("重启后生效");
});

test("TUI: 存储——409 说明被其他客户端更新，并重新加载赢家矩阵", async () => {
  const app = await openSection("conflict");
  await app.waitFor("id:settings-storage-binding-board");

  await app.press("id:settings-storage-binding-board-select");
  await app.press("text:archive（不可用）");
  await app.press("id:settings-storage-save");
  await app.waitFor("id:settings-storage-save-confirm");
  await app.press("id:settings-storage-save-confirm-confirm");

  await app.waitFor("id:settings-storage-save-error", { timeout: 10_000 });
  expect(joined(app)).toContain("绑定已被其他客户端更新");
  // The re-read landed the winner: board is back on local.
  await app.waitFor("id:settings-storage-binding-board-select");
  expect(joined(app)).toContain("local");
  // The banner belongs to a committed write only; the refusal must not raise it.
  expect(app.shows("id:settings-storage-restart")).toBe(false);
});

test("TUI: 存储——400（未知 mount）保留服务端的拒绝原句", async () => {
  const app = await openSection("refused");
  await app.waitFor("id:settings-storage-binding-board-select");

  await app.press("id:settings-storage-binding-board-select");
  await app.press("text:archive（不可用）");
  await app.press("id:settings-storage-save");
  await app.waitFor("id:settings-storage-save-confirm");
  await app.press("id:settings-storage-save-confirm-confirm");

  await app.waitFor("id:settings-storage-save-error", { timeout: 10_000 });
  expect(joined(app)).toContain("ghost-sqlite");
});

test("TUI: 存储——403 是设计好的只读态，写入控件禁用并说明原因", async () => {
  const app = await openSection("permission");
  await app.waitFor("id:settings-storage-read-only");

  const text = joined(app);
  expect(text).toContain("只读");
  expect(text).toContain("超级管理员");
  // No write controls are offered.
  expect(app.shows("id:settings-storage-bindings")).toBe(false);
  expect(app.shows("id:settings-storage-save")).toBe(false);
});

test("TUI: 存储——权限与可写判定：写控件只在 read-write 出现（403 与关闭的能力位都只读）", async () => {
  // The deployment-wide capability snapshot is process-global, so the
  // capability-off face is decided by this pure function (and covered here)
  // instead of a harness scenario that would poison parallel tests.
  const { storageAccess, storageIsWritable } = await import("../data/storage-admin");
  expect(storageAccess(true, false, true)).toBe("read-write");
  expect(storageIsWritable("read-write")).toBe(true);
  // The read's own 403 wins over the deployment-wide bit.
  expect(storageAccess(true, true, true)).toBe("read-only-permission");
  // A deployment that reports no bit is read-only even when the read answered.
  expect(storageAccess(true, false, false)).toBe("read-only-capability");
  expect(storageAccess(false, false, true)).toBe("unavailable");
  for (const state of ["read-only-permission", "read-only-capability", "unavailable"] as const) {
    expect(storageIsWritable(state)).toBe(false);
  }
});
test("TUI: 存储——新增 mount 只给 TOML 片段与复制按钮，不写配置文件", async () => {
  const app = await openSection("list");
  await app.waitFor("id:settings-storage-add-mount");

  // The sample is appendable only: no core_mount line to overwrite.
  const text = joined(app);
  expect(text).toContain("[[storage.mounts]]");
  expect(text).not.toContain('core_mount = "local"');
  expect(text).toContain("docs/STORAGE-MOUNTS.md");
  expect(app.shows("id:settings-storage-toml-body")).toBe(true);
  expect(app.shows("id:settings-storage-copy-toml")).toBe(true);
  // The engine choice builds the sample; no engine is offered that the
  // registry does not compile in (liustack/sqlite is the one compiled engine).
  await app.press("id:settings-storage-new-engine");
  expect(joined(app)).toContain("liustack/SQLite (embedded)");
  expect(joined(app)).toContain('engine = "sqlite"');
  expect(joined(app)).not.toContain("postgres");
});

test("TUI: 存储——390 窄屏徽标换行且无横向溢出", async () => {
  const app = await openAt("no-events", 390, 844);
  await app.waitFor("id:settings-storage-stream");
  expect(joined(app)).toContain("不支持实时");
  expect(app.layout("id:settings-storage")!.width).toBeLessThanOrEqual(390);
  const intro = app.layout("id:settings-storage-intro")!;
  const heading = app.layout("id:settings-storage-intro-heading")!;
  const badge = app.layout("id:settings-storage-stream")!;
  expect(intro.height).toBeLessThan(300);
  // The title/description column keeps the real rail (the design measures
  // ~340px at 390); the pre-fix squeezed column (~178px) is the regression
  // this pins, so a weak >=120 threshold is not enough.
  expect(heading.width).toBeGreaterThanOrEqual(300);
  // The long badge is an action of its own row: it starts at or below the
  // heading column's bottom edge instead of sharing the title's line.
  expect(badge.y).toBeGreaterThanOrEqual(heading.y + heading.height);
});

test("TUI: 存储——storage.events 不支持时标注不支持实时与兜底读取", async () => {
  const app = await openSection("no-events");
  await app.waitFor("id:settings-storage-stream");
  expect(joined(app)).toContain("不支持实时");
  expect(joined(app)).toContain("兜底读取");
});

test("TUI: 存储——storage.events 两半都为真时 stream 显示实时（no-events 的正向对照）", async () => {
  const app = await openSection("events-live");
  await app.waitFor("id:settings-storage-stream");
  // Both halves of the AND gate are true here (client + deployment), so the
  // badge proves the no-events case was not vacuous on the client half.
  expect(app.texts()).toContain("实时");
  expect(joined(app)).not.toContain("不支持实时");
});

test("TUI: 存储——空态「重新读取」真的重读并渲染服务端返回的 mount", async () => {
  const app = await openSection("empty");
  await app.waitFor("id:settings-storage-mounts-empty");
  // The recovery data exists now, but only the button may perform the read.
  await app.host.send("storage-harness:serve-mounts");
  await app.wait(120);
  expect(app.shows("id:settings-storage-mounts-empty")).toBe(true);
  await app.press("id:settings-storage-mounts-reload");
  // The fallback poll is 10s: a row inside 3s proves the press read, not the
  // schedule.
  await app.waitFor("id:settings-storage-mount-local", { timeout: 3_000 });
  expect(app.shows("id:settings-storage-mounts-empty")).toBe(false);
});

test("TUI: 存储——空态、加载态与失败态都有人话与重试", async () => {
  const loading = await openSection("loading");
  await loading.waitFor("id:settings-storage-loading");

  const empty = await openSection("empty");
  await empty.waitFor("id:settings-storage-mounts-empty");
  expect(joined(empty)).toContain("core mount 由 storage.core_mount 固定");

  const broken = await openSection("error");
  await broken.waitFor("id:settings-storage-error");
  expect(joined(broken)).toContain("存储拓扑读取失败");
  // A 500 is a transport flake: the error face offers a retry.
  expect(broken.shows("id:settings-storage-retry")).toBe(true);
});
