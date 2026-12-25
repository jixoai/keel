// Issue #368 (finding 2): the checkpoint page-level permission gate is a real
// gate, not a face painted over a read that already went out.
//
// PR #363's review found that `settings-nav.ts`'s `permission: "session.read"`
// was only proven by the section's own face, never by the page-level
// `SettingsSectionGate` (`settings-checkpoints.tsx:345` held the fetch
// precondition). These cases assert the gate's own contract on the real
// `SettingsScreen` at `/settings/checkpoints`:
//   · a missing `session.read` shows the gate's permission face, leaves the
//     section body unmounted and sends no checkpoint read;
//   · a pending answer shows the gate's loading face and sends no read;
//   · a held key mounts the section and does send its read (the control that
//     keeps the two above from passing vacuously).
//
// The harness reports the transport's paths as a rendered line, so the
// assertion is about requests the app actually made.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const HARNESS = "./settings-page-gate.harness.tsx";

const openGate = (scenario: string) => {
  setLocale("zh-CN");
  return open(HARNESS, {
    width: 1280,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};

/** The `METHOD path` entries this launch's transport was asked for. */
const sentOf = (app: { texts(): string[] }): string[] => {
  const line = app.texts().find((text) => text.startsWith("gate-requests="));
  if (!line) throw new Error("harness gate requests are not on screen");
  return JSON.parse(line.slice("gate-requests=".length)) as string[];
};

const policyReads = (app: { texts(): string[] }): string[] =>
  sentOf(app).filter((entry) => entry.includes("/checkpoint-policy"));

test("TUI: 检查点——缺 session.read 时页面级 gate 显示权限面、正文不挂载、不发请求", async () => {
  const app = await openGate("denied");
  await app.waitFor("id:settings-section-permission", { timeout: 10_000 });

  // The page-level face names the missing key ...
  const text = app.texts().join("\n");
  expect(text).toContain("没有权限访问这个页面");
  expect(text).toContain("session.read");
  // ... and the section's body (its own permission face included) is not
  // mounted behind it: the gate does not render children at all.
  expect(app.shows("id:settings-checkpoint-section")).toBe(false);
  expect(app.shows("id:settings-checkpoint-permission")).toBe(false);
  expect(app.shows("id:settings-section-loading")).toBe(false);
  // No read went out for this page: the checkpoint-policy read is the one the
  // section's own branch starts, and it is absent. (The boot probe's own
  // `/v1/sessions` read in the log belongs to the store's sign-in, not to the
  // settings page's section branch; it happens on every launch.)
  expect(policyReads(app).length).toBe(0);
  expect(sentOf(app).some((entry) => entry.endsWith("/v1/sessions"))).toBe(true);
}, 30_000);

test("TUI: 检查点——权限答案未落时页面级 gate 是加载面，不发请求", async () => {
  const app = await openGate("pending");
  await app.waitFor("id:settings-section-loading", { timeout: 10_000 });
  expect(app.shows("id:settings-checkpoint-section")).toBe(false);
  // The page waits for the answer instead of requesting on an unknown key set.
  expect(policyReads(app).length).toBe(0);
}, 30_000);

test("TUI: 检查点——持有 session.read 时正文挂载并发出策略读取（对照）", async () => {
  const app = await openGate("allowed");
  await app.waitFor("id:settings-checkpoint-section", { timeout: 10_000 });
  await app.waitUntil(() => policyReads(app).length > 0, { timeout: 10_000 });
  expect(app.shows("id:settings-section-permission")).toBe(false);
  expect(policyReads(app).length).toBeGreaterThan(0);
  expect(policyReads(app)[0]).toContain("/v1/sessions/s-policy/checkpoint-policy");
}, 30_000);
