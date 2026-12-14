// TUI gate for the storage page's realtime tail (change keel-storage-mounts,
// SSE): the section prefers the stream while visible, renders the snapshot it
// opens on, and falls back to the poll when the deployment refuses or does not
// serve it.
//
// The wire-level frame/reconnect cases live in `data/storage-events.test.ts`;
// these cases are the section's own state (the badge, the snapshot render and
// the fallback), which needs a mounted page.
import { expect, open, test } from "nsh/test";

const HARNESS = "./settings-storage-live.harness.tsx";

const openSection = (scenario: string) => open(HARNESS, { host: { params: { scenario } } });

const joined = (app: { texts(): string[] }): string => app.texts().join("\n");

test("TUI: 存储实时——stream 打开后徽标显示「实时」，快照直接填充页面", async () => {
  const app = await openSection("live");
  await app.waitFor("id:settings-storage");

  // The snapshot (no second GET for the projections) rendered the topology.
  await app.waitFor("id:settings-storage-mount-team-pg");
  expect(joined(app)).toContain("team-pg");
  expect(joined(app)).toContain("schema keel (dsn_env KEEL_TEAM_DSN)");
  expect(app.shows("id:settings-storage-core-name")).toBe(true);
  // The badge says the page is being pushed to, not polled.
  await app.waitFor("id:settings-storage-stream");
  expect(joined(app)).toContain("实时");
});

test("TUI: 存储实时——stream 不可用时页面标注不支持实时", async () => {
  const app = await openSection("unsupported");
  await app.waitFor("id:settings-storage");
  await app.waitFor("id:settings-storage-stream");
  // The deployments' refusal is a fallback, not an error face: the reads still
  // landed and the badge explains the fallback rather than calling it polling.
  expect(joined(app)).toContain("不支持实时");
  expect(app.shows("id:settings-storage-error")).toBe(false);
  expect(app.shows("id:settings-storage-mount-team-pg")).toBe(true);
});

test("TUI: 存储实时——403 同样使用兜底读取，不伪装成实时", async () => {
  const app = await openSection("denied");
  await app.waitFor("id:settings-storage-stream");
  expect(joined(app)).toContain("兜底读取");
  // A 403 on the *tail* is not the page's permission face: the reads answered.
  expect(app.shows("id:settings-storage-read-only")).toBe(false);
});
