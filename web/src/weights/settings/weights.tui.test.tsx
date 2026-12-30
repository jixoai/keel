// TUI gate for the settings Weights (issue #717, change keel-ui-composition).
//
// Each case mounts a production Weight in the states declared by its machine
// (see weights.harness.tsx) and asserts the state markers render with the real
// section. The negative control proves the assertions can fail.
import { expect, open, test } from "nsh/test";
import { domainWeights } from "./manifest";

const openWeight = (weight: string, states: string[], width?: number) =>
  open("./weights.harness.tsx", {
    ...(width ? { width } : {}),
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, weight, states: states.join(",") } },
  });

test("TUI: negative control — a missing selector makes the case fail", async () => {
  const app = await openWeight("section-gate", ["ready"]);
  await app.waitFor("id:weight-settings-harness");
  expect(app.shows("id:does-not-exist")).toBe(false);
  let threw = false;
  try {
    await app.waitFor("id:does-not-exist", { timeout: 200 });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
}, 60_000);

test("TUI: SettingsGateWeight — permission/loading hide the body; ready mounts it", async () => {
  const permission = await openWeight("section-gate", ["permission"]);
  await permission.waitFor("id:weight-settings-gate-state-permission");
  expect(permission.shows("id:weight-settings-gate-body")).toBe(false);
  const loading = await openWeight("section-gate", ["loading"]);
  await loading.waitFor("id:weight-settings-gate-state-loading");
  expect(loading.shows("id:weight-settings-gate-body")).toBe(false);
  const ready = await openWeight("section-gate", ["ready"]);
  await ready.waitFor("id:weight-settings-gate-state-ready");
  expect(ready.shows("id:weight-settings-gate-body")).toBe(true);
});

test("TUI: negative control — a state marker absent for a wrong state fails", async () => {
  const app = await openWeight("section-gate", ["ready"]);
  await app.waitFor("id:weight-settings-gate-state-ready");
  let threw = false;
  try {
    await app.waitFor("id:weight-settings-gate-state-permission", { timeout: 200 });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});

// Shared helper machines (sheet/fold/toggle/action/notice, pane/tab/step
// selections, nav expanded): they drive production store controllers for the
// settings components and have no standalone preview component in the harness.
// Every component Weight (the 18 production Weights) is covered below.
const HELPER_WEIGHTS = new Set([
  "sheet",
  "fold",
  "toggle",
  "action",
  "notice",
  "skills-pane",
  "devices-tab",
  "provider-add-step",
  "nav-expanded",
]);

test("TUI: every declared settings Weight state renders its state marker from the fixture", async () => {
  for (const meta of domainWeights) {
    const weight = meta.id.replace(/^settings\./, "");
    if (HELPER_WEIGHTS.has(weight)) continue;
    const states = Object.keys(meta.states);
    const app = await openWeight(weight, states);
    await app.waitFor("id:weight-settings-harness", { timeout: 15_000 });
    for (const state of states) {
      const marker = weight === "section-gate"
        ? `id:weight-settings-gate-state-${state}`
        : weight === "frame"
          ? `id:weight-settings-frame-state-${state}`
          : `id:weight-settings-${weight}-state-${state}`;
      await app.waitFor(marker, { timeout: 10_000 });
    }
  }
}, 300_000);

test("TUI: helper machines are not mistaken for component Weights", () => {
  const componentIds = domainWeights
    .map((meta) => meta.id.replace(/^settings\./, ""))
    .filter((weight) => !HELPER_WEIGHTS.has(weight));
  expect(componentIds.length).toBe(18);
});

test("TUI: SettingsSecretsWeight — delete goes through the machine delete/confirm event and the port", async () => {
  // The real production section path (settings-secrets harness): pressing a
  // row's delete opens the question via delete/request, confirming dispatches
  // delete/confirm, and the port's delete-secret effect calls the store. The
  // component itself never calls store.deleteSecret.
  const app = await open("../../screens/settings-secrets.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:settings-secrets");
  expect(app.shows("id:secret-preview-s2api")).toBe(true);
  await app.press("label:删除密钥 s2api");
  await app.waitFor("id:settings-secret-delete");
  await app.press("label:确认删除密钥 s2api");
  await app.waitFor("id:secret-preview-s2api", { state: "gone", timeout: 5000 });
  expect(app.shows("id:secret-preview-s2api")).toBe(false);
}, 60_000);
