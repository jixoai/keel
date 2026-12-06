// Settings › Storage five-state capture — script-driven evidence.
//
// NOT a discovered test (its name ends .template.tsx). scripts/keel-storage-e2e/
// states.mjs copies it to `web/storage-states-capture.test.tsx`, replaces
// __REPORT_DIR__, and runs `nsh test --target web` once.
//
// The harness mounts the real `StorageSection` against the real `KeelHttp`,
// the real store state machine and an in-memory transport that answers the
// documented statuses, so the section's own state handling is what renders.
// That makes these shots valid for STATE VISUALS; the success face in the
// report is the real deployment flow, never this fixture.
import { open, test } from "nsh/test";

const OUT = "__REPORT_DIR__";

const view = (scenario: string) =>
  open("./src/screens/settings-storage.harness.tsx", { width: 1440, height: 900, host: { params: { scenario } } });

const shot = async (app: { screenshot: (path?: string | null) => Promise<Uint8Array> }, name: string) => {
  await app.screenshot(`${OUT}/${name}.png`);
};

test("storage states: loading, empty, error, permission, not wired, probe failure", async () => {
  // 1. loading — the reads never settle: the skeleton is the only face.
  const loading = await view("loading");
  await loading.waitFor("id:settings-storage-loading", { timeout: 20_000 });
  if (loading.shows("id:settings-storage-body")) throw new Error("loading scenario showed the body");
  await shot(loading, "01-loading");

  // 2. empty — no mounts reported: the empty card names why that cannot happen
  // in a healthy deployment and offers a re-read.
  const empty = await view("empty");
  await empty.waitFor("id:settings-storage-mounts-empty", { timeout: 20_000 });
  if (empty.shows("id:settings-storage-core")) throw new Error("empty scenario drew a core card");
  await shot(empty, "02-empty");

  // 3. error — a 500 read with a retry, not a blank page.
  const broken = await view("error");
  await broken.waitFor("id:settings-storage-error", { timeout: 20_000 });
  if (!broken.shows("id:settings-storage-retry")) throw new Error("error face lost its retry");
  await shot(broken, "03-error");

  // 4. permission — the designed read-only face for a non-super-admin caller.
  const denied = await view("permission");
  await denied.waitFor("id:settings-storage-read-only", { timeout: 20_000 });
  if (denied.shows("id:settings-storage-save")) throw new Error("permission face offered the save control");
  await shot(denied, "04-permission");

  // 5. not wired — a deployment with no storage seam answers 503.
  const notwired = await view("notwired");
  await notwired.waitFor("id:settings-storage-error", { timeout: 20_000 });
  await shot(notwired, "05-not-wired");

  // 6. probe failure — one row fails its read-only check; the page stays up.
  const probeFail = await view("probe-fail");
  await probeFail.waitFor("id:mount-probe-error-archive", { timeout: 20_000 });
  if (!probeFail.shows("id:settings-storage-bindings")) throw new Error("probe failure took the matrix down");
  await shot(probeFail, "06-probe-fail");
}, 180_000);
