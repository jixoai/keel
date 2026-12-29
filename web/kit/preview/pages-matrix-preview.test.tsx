// Smoke matrix (#717): every new page/composite wrapper mounts its declared
// default/primary state through the real preview host and names the production
// screen it mounted. A wrapper that throws, resolves no renderer, or renders
// an unsupported face for a declared default fails here.
import { expect, open, test } from "nsh/test";

const HOST = "../../preview-app.tsx";
const page = (previewEntry: string, previewState = "default", previewVariant?: string) =>
  open(HOST, {
    width: 1280,
    height: 1000,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { previewEntry, previewState, ...(previewVariant ? { previewVariant } : {}) } },
  });

const CASES: Array<[string, string, string]> = [
  ["SettingsFrame", "default", "home"],
  ["GonePage", "default", "superagent"],
  ["IdentityChapter", "default", "accounts"],
  ["RecordsChapter", "default", "ledger"],
  ["BooksChapterRoute", "default", "identity"],
  ["EmployeeDetailPanel", "default", "identity"],
  ["TeamRunPage", "default", "run"],
  ["SessionStatusPane", "default", "ready"],
  ["SystemBarOverlays", "default", "closed"],
  ["SessionModelPicker", "default", "open"],
  ["ShareDialog", "default", "session"],
  ["FreezeDialog", "default", "freeze"],
  ["DeleteDialog", "default", "delete"],
  ["SandboxesSection", "default", "tree"],
  ["ChatViewEmbed", "default", "default"],
];

test("page matrix: every new page/composite wrapper mounts its real screen at the default state", async () => {
  const failures: string[] = [];
  for (const [entry, state, variant] of CASES) {
    const app = await page(entry, state, variant);
    await app.waitFor("id:preview-page-host", { timeout: 20_000 }).catch(() => {});
    const texts = app.texts().join("\n");
    const host = app.shows("id:preview-page-host");
    const unsupported = app.shows("id:preview-page-unsupported");
    const missing = app.shows("id:preview-page-missing");
    if (!host || unsupported || missing) failures.push(`${entry}: host=${host} unsupported=${unsupported} missing=${missing} texts=${texts.slice(0, 160).replace(/\n/g, "|")}`);
  }
  expect(failures.join("\n")).toBe("");
}, 180_000);

test("page matrix: state faces mount their real screen (loading/empty/error/disabled/denied) for the representative wrappers", async () => {
  const cases: Array<[string, string[]]> = [
    ["GonePage", ["default"]],
    ["IdentityChapter", ["loading", "empty", "error", "permission-denied"]],
    ["RecordsChapter", ["loading", "empty", "error", "permission-denied", "disabled"]],
    ["TeamRunPage", ["loading", "empty", "error", "permission-denied"]],
    ["SessionStatusPane", ["loading", "empty", "error"]],
    ["CommandPalette", ["loading", "empty", "error", "disabled"]],
    ["SessionModelPicker", ["loading", "empty", "error", "disabled"]],
    ["ShareDialog", ["loading", "empty", "error", "permission-denied"]],
    ["SandboxesSection", ["loading", "empty", "error", "permission-denied"]],
    ["ChatViewEmbed", ["loading", "empty", "error", "disabled"]],
    ["WorkspacePage", ["loading", "empty", "error", "permission-denied"]],
  ];
  const failures: string[] = [];
  for (const [entry, states] of cases) {
    for (const state of states) {
      const app = await page(entry, state);
      await app.waitFor("id:preview-page-host", { timeout: 20_000 }).catch(() => {});
      const host = app.shows("id:preview-page-host");
      const unsupported = app.shows("id:preview-page-unsupported");
      if (!host || unsupported) failures.push(`${entry}.${state}: host=${host} unsupported=${unsupported} texts=${app.texts().join("|").slice(0, 140)}`);
    }
  }
  expect(failures.join("\n")).toBe("");
}, 240_000);
