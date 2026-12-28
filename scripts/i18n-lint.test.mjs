#!/usr/bin/env node
// End-to-end tests for scripts/i18n-lint.mjs: every rule is proven to FAIL on a
// planted fixture and PASS on its clean twin, through the real CLI (spawn),
// not by calling internals. Temporary fixture trees are built under os.tmpdir
// with the `web/` layout the gate expects; the real repo tree is only read.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const gate = join(root, "scripts", "i18n-lint.mjs");

const run = (args, cwd = root) =>
  spawnSync(process.execPath, [gate, ...args], { cwd, encoding: "utf8" });

const EN = {
  "common.save": "Save",
  "common.cancel": "Cancel",
  "nav.home": "Home",
};
const ZH = {
  "common.save": "保存",
  "common.cancel": "取消",
  "nav.home": "首页",
};

/** Build a fixture repo under tmpdir with web/ + locales + optional baseline. */
function makeFixture({ en = EN, zh = ZH, files = {}, baseline, allowlist, rawEn, rawZh, extra = {} }) {
  const dir = mkdtempSync(join(tmpdir(), "i18n-lint-"));
  const web = join(dir, "web");
  mkdirSync(join(web, "locales"), { recursive: true });
  mkdirSync(join(web, "src", "screens"), { recursive: true });
  writeFileSync(join(web, "locales", "en.json"), rawEn ?? JSON.stringify(en, null, 2));
  writeFileSync(join(web, "locales", "zh-CN.json"), rawZh ?? JSON.stringify(zh, null, 2));
  for (const [rel, content] of Object.entries(files)) {
    const full = join(dir, rel);
    mkdirSync(dirname(full), { recursive: true });
    writeFileSync(full, content);
  }
  for (const [rel, content] of Object.entries(extra)) {
    const full = join(dir, rel);
    mkdirSync(dirname(full), { recursive: true });
    writeFileSync(full, content);
  }
  const args = [];
  const baselinePath = baseline !== undefined ? join(dir, "baseline.json") : join(root, "scripts", "i18n-baseline.json");
  if (baseline !== undefined) {
    writeFileSync(baselinePath, JSON.stringify(baseline, null, 2));
    args.push("--baseline", baselinePath);
  }
  const allowlistPath = allowlist !== undefined ? join(dir, "allowlist.json") : join(root, "scripts", "i18n-allowlist.json");
  if (allowlist !== undefined) {
    writeFileSync(allowlistPath, JSON.stringify(allowlist, null, 2));
    args.push("--allowlist", allowlistPath);
  }
  return { dir, web, args, baselinePath, allowlistPath };
}

const cleanup = (fixture) => rmSync(fixture.dir, { recursive: true, force: true });

const results = [];
const test = (name, fn) => {
  try {
    fn();
    results.push({ name, ok: true });
  } catch (error) {
    results.push({ name, ok: false, error });
  }
};

// ---------------------------------------------------------------------------
// 1. Self-test and real-tree gate.

test("self-test passes", () => {
  const result = run(["--self-test"]);
  assert.equal(result.status, 0, result.stdout + result.stderr);
  assert.match(result.stdout, /self-test PASS/);
});

test("real tree: gate is green against the checked-in baseline and prints stats", () => {
  const result = run(["--web", join(root, "web")]);
  assert.equal(result.status, 0, result.stdout + result.stderr);
  const en = JSON.parse(readFileSync(join(root, "web", "locales", "en.json"), "utf8"));
  const zh = JSON.parse(readFileSync(join(root, "web", "locales", "zh-CN.json"), "utf8"));
  const keys = Object.keys(en).length;
  assert.equal(Object.keys(zh).length, keys, "en.json and zh-CN.json key counts must match");
  assert.ok(result.stdout.includes(`keys ${keys} (en ${keys}, zh-CN ${keys})`), result.stdout);
  assert.match(result.stdout, /scanned \d+ files/);
  assert.match(result.stdout, /exemptions:/);
  assert.match(result.stdout, /allowlist \d+/);
  const baseline = JSON.parse(readFileSync(join(root, "scripts", "i18n-baseline.json"), "utf8"));
  assert.ok(baseline.entries.length > 0, "baseline must not be empty");
  assert.equal(baseline.maxViolations, baseline.entries.length, "maxViolations must equal entries.length");
});

// ---------------------------------------------------------------------------
// 2. Catalog parity: a key removed from one file must fail.

test("catalog parity: key only in en fails (catalog-missing-in-zh)", () => {
  const fixture = makeFixture({
    en: { ...EN, "only.en": "Only in English" },
    zh: ZH,
    files: { "web/src/screens/a.tsx": "export const A = () => null;\n" },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /catalog-missing-in-zh/);
    assert.match(result.stdout, /only\.en/);
  } finally {
    cleanup(fixture);
  }
});

test("catalog parity: key only in zh-CN fails (catalog-missing-in-en)", () => {
  const fixture = makeFixture({
    en: EN,
    zh: { ...ZH, "only.zh": "只中文" },
    files: { "web/src/screens/a.tsx": "export const A = () => null;\n" },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /catalog-missing-in-en/);
    assert.match(result.stdout, /only\.zh/);
  } finally {
    cleanup(fixture);
  }
});

test("catalog parity: duplicate key fails (JSON.parse keeps last silently)", () => {
  const fixture = makeFixture({
    rawEn: '{\n  "common.save": "Save",\n  "common.save": "Save again"\n}\n',
    rawZh: '{\n  "common.save": "保存"\n}\n',
    files: { "web/src/screens/a.tsx": "export const A = () => null;\n" },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /catalog-duplicate/);
    assert.match(result.stdout, /en\.json:3/);
  } finally {
    cleanup(fixture);
  }
});

test("catalog parity: empty value fails", () => {
  const fixture = makeFixture({
    en: { ...EN, "common.empty": "" },
    zh: { ...ZH, "common.empty": "空" },
    files: { "web/src/screens/a.tsx": "export const A = () => null;\n" },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /catalog-empty/);
  } finally {
    cleanup(fixture);
  }
});

test("catalog parity: placeholder mismatch fails; identical value is a warning only", () => {
  const fixture = makeFixture({
    en: { ...EN, "count.items": "%{n} items", "brand.name": "Keel" },
    zh: { ...ZH, "count.items": "%{count} 项", "brand.name": "Keel" },
    files: { "web/src/screens/a.tsx": "export const A = () => null;\n" },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /catalog-placeholder/);
    assert.match(result.stdout, /\[catalog-identical\].*brand\.name/);
  } finally {
    cleanup(fixture);
  }
});

// ---------------------------------------------------------------------------
// 3. t() keys.

test("t() key missing from catalogs fails with file:line:col and key", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `import { t } from "nsh/i18n";
export const A = () => (
  <View>
    <Text>{t("common.missing")}</Text>
  </View>
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /a\.tsx:4:\d+ \[unknown-key\].*common\.missing/);
  } finally {
    cleanup(fixture);
  }
});

test("t() literal key present in both catalogs passes; dynamic calls are counted", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `import { t } from "nsh/i18n";
export const A = (key: string) => (
  <View>
    <Text>{t("common.save")}</Text>
    <Text>{t(key)}</Text>
  </View>
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 0, result.stdout + result.stderr);
    assert.match(result.stdout, /dynamic t\(\) skipped 1/);
    assert.match(result.stdout, /dynamic-key skipped .*a\.tsx:5/);
  } finally {
    cleanup(fixture);
  }
});

test("tCount() checks both literal keys", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `import { t } from "nsh/i18n";
export const A = () => <Text>{tCount("common.save", "common.missingOne", 2)}</Text>;
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /unknown-key.*common\.missingOne/);
  } finally {
    cleanup(fixture);
  }
});

test("key-field literal missing from catalogs fails (labelKey: ...)", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.ts": `export const nav = [{ id: "x", labelKey: "nav.ghost" }];\n`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /key-field-unknown.*nav\.ghost/);
  } finally {
    cleanup(fixture);
  }
});

// ---------------------------------------------------------------------------
// 4. Hardcoded Chinese: must fail on each text position.

test("hardcoded Chinese JSX text fails", () => {
  const fixture = makeFixture({
    files: { "web/src/screens/a.tsx": "export const A = () => <Text>保存更改</Text>;\n" },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /a\.tsx:1:\d+ \[hardcoded-zh\].*保存更改/);
  } finally {
    cleanup(fixture);
  }
});

test("hardcoded Chinese in JSX props fails (label/title/description/placeholder/accessibilityLabel)", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `export const A = () => (
  <View>
    <Button label="保存" />
    <Empty title="没有数据" description="稍后再试" accessibilityLabel="空态" />
    <Input placeholder="请输入名称" />
  </View>
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    for (const text of ["保存", "没有数据", "稍后再试", "空态", "请输入名称"]) {
      assert.match(result.stdout, new RegExp(`\\[hardcoded-zh\\].*${text}`), `missing finding for ${text}`);
    }
  } finally {
    cleanup(fixture);
  }
});

test("hardcoded Chinese passed to a helper that renders text fails (store.flash / returned label)", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.ts": `export const save = () => {
  store.flash({ tone: "warn", text: "保存失败" });
};
export const statusLabel = (ok: boolean) => (ok ? "成功" : "失败");
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /\[hardcoded-zh\].*保存失败/);
    assert.match(result.stdout, /\[hardcoded-zh\].*成功/);
    assert.match(result.stdout, /\[hardcoded-zh\].*失败/);
  } finally {
    cleanup(fixture);
  }
});

test("hardcoded Chinese in a template literal fails (rendered inside a function)", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.ts": "export const leader = (name: string) => `队长：${name}`;\n",
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /\[hardcoded-zh\].*队长/);
  } finally {
    cleanup(fixture);
  }
});

test("clean fixture: t() and structural identifiers are silent", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `import { t } from "nsh/i18n";
export const A = (on: boolean) => (
  <View testID="a-node" style={{ flexDirection: "row", color: "red" }}>
    <Text>{t("common.save")}</Text>
    <Button label={t("common.cancel")} accessibilityLabel={t("common.cancel")} />
    <Text>{"https://example.com/x"}</Text>
    <Text>{"openai-chat-completions"}</Text>
  </View>
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 0, result.stdout + result.stderr);
  } finally {
    cleanup(fixture);
  }
});

// ---------------------------------------------------------------------------
// 5. Hardcoded English: must fail on a hardcoded English sentence.

test("hardcoded English sentence in JSX text fails", () => {
  const fixture = makeFixture({
    files: { "web/src/screens/a.tsx": "export const A = () => <Text>Save changes now.</Text>;\n" },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /\[hardcoded-en\].*Save changes now/);
  } finally {
    cleanup(fixture);
  }
});

test("hardcoded English in a text prop fails", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `export const A = (open: boolean) => (
  <View>
    <Button label="Save changes" />
    <Empty title="No items yet" description="Create one to get started." accessibilityLabel="Empty list" />
    <Input placeholder="Type a name" />
  </View>
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    for (const text of ["Save changes", "No items yet", "Create one to get started", "Empty list", "Type a name"]) {
      assert.match(result.stdout, new RegExp(`\\[hardcoded-en\\].*${text}`), `missing English finding for ${text}`);
    }
  } finally {
    cleanup(fixture);
  }
});

test("hardcoded English in a ternary inside a text prop fails", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `export const A = (on: boolean) => (
  <Empty title={on ? "Loading items" : "Nothing to show"} />
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /\[hardcoded-en\].*Loading items/);
    assert.match(result.stdout, /\[hardcoded-en\].*Nothing to show/);
  } finally {
    cleanup(fixture);
  }
});

test("structural English (testID, styles, keys, URLs, identifiers) does not fail", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `import { t } from "nsh/i18n";
const CARD_STATUS_LABEL = { open: "OPEN", done: "DONE" };
export const A = (name: string, id: string) => (
  <View testID="save-changes-panel" style={{ backgroundColor: "red", borderRadius: "50%" }}>
    <Text testID="user-name">{t("common.save")}</Text>
    <Button label={t("nav.home")} accessibilityLabel={t("nav.home")} testID="save-changes-button" />
    <Text>{"application/json"}</Text>
    <Text>{"slack"}</Text>
    <Text>{"https://example.com/save-changes"}</Text>
    <Text>{"%{count} items"}</Text>
  </View>
);
export const F = () => fetch("/v1/sessions", { headers: { "content-type": "application/json" } });
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 0, result.stdout + result.stderr);
  } finally {
    cleanup(fixture);
  }
});

// ---------------------------------------------------------------------------
// 6. Exemptions: inline marker, reasonless marker, allowlist.

test("inline ignore with a reason exempts the line and is counted", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `export const A = () => (
  <View>
    {/* i18n-lint-ignore product name stays verbatim */}
    <Text>Keel</Text>
    <Text>Another name</Text>
  </View>
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.doesNotMatch(result.stdout, /\[hardcoded-en\].*Keel/);
    assert.match(result.stdout, /\[hardcoded-en\].*Another name/);
    assert.match(result.stdout, /inline .* reason: product name stays verbatim|inline .*product name stays verbatim/);
    assert.match(result.stdout, /inline 1/);
  } finally {
    cleanup(fixture);
  }
});

test("inline marker without a reason is its own failure", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `export const A = () => (
  <View>
    {/* i18n-lint-ignore */}
    <Text>Keel</Text>
  </View>
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /exemption-without-reason/);
    assert.match(result.stdout, /\[hardcoded-en\].*Keel/);
  } finally {
    cleanup(fixture);
  }
});

test("allowlist entry with reason exempts; entry without reason fails the gate", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.tsx": `export const A = () => (
  <View>
    <Text>Keel</Text>
  </View>
);
`,
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [{ file: "web/src/screens/a.tsx", rule: "hardcoded-en", match: "^Keel$", reason: "brand name" }],
  });
  try {
    const ok = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(ok.status, 0, ok.stdout + ok.stderr);
    assert.match(ok.stdout, /allowlist \[hardcoded-en\] 1 match.*brand name/);
    assert.match(ok.stdout, /allowlist 1/);

    writeFileSync(fixture.allowlistPath, JSON.stringify([{ file: "web/src/screens/a.tsx", rule: "hardcoded-en", match: "^Keel$" }]));
    const bad = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(bad.status, 1, bad.stdout + bad.stderr);
    assert.match(bad.stdout, /allowlist-entry-without-reason/);
    assert.match(bad.stdout, /\[hardcoded-en\].*Keel/);
  } finally {
    cleanup(fixture);
  }
});

// ---------------------------------------------------------------------------
// 7. Ratchet: baseline keeps existing entries passing; a NEW finding fails;
//    --max-violations cannot be raised; it can tighten.

test("ratchet: baselined finding passes, new finding fails, moved line still passes", () => {
  const source = 'export const A = () => <Text>Save changes now.</Text>;\n';
  const fixture = makeFixture({
    files: { "web/src/screens/a.tsx": source },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    // Generate the baseline with the update flag.
    const updated = run(["--web", fixture.web, "--update-baseline", ...fixture.args]);
    assert.equal(updated.status, 0, updated.stdout + updated.stderr);
    const baseline = JSON.parse(readFileSync(fixture.baselinePath, "utf8"));
    assert.equal(baseline.maxViolations, 1);
    assert.equal(baseline.entries.length, 1);
    const clean = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(clean.status, 0, clean.stdout + clean.stderr);

    // Same literal moved to another line: same fingerprint, still passes.
    writeFileSync(join(fixture.web, "src/screens/a.tsx"), `\n\n${source}`);
    const moved = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(moved.status, 0, moved.stdout + moved.stderr);

    // A new literal is fresh and fails.
    writeFileSync(join(fixture.web, "src/screens/a.tsx"), `${source}export const B = () => <Text>Another sentence.</Text>;\n`);
    const fresh = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(fresh.status, 1, fresh.stdout + fresh.stderr);
    assert.match(fresh.stdout, /\[hardcoded-en\].*Another sentence/);
    assert.match(fresh.stdout, /fresh 1/);
  } finally {
    cleanup(fixture);
  }
});

test("--max-violations cannot be raised above the checked-in baseline (exit 2)", () => {
  const fixture = makeFixture({
    files: { "web/src/screens/a.tsx": 'export const A = () => <Text>Save changes now.</Text>;\n' },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    run(["--web", fixture.web, "--update-baseline", ...fixture.args]);
    const raised = run(["--web", fixture.web, "--max-violations", "2", ...fixture.args]);
    assert.equal(raised.status, 2, raised.stdout + raised.stderr);
    assert.match(raised.stderr, /refusing to raise the ratchet/);
    const equal = run(["--web", fixture.web, "--max-violations", "1", ...fixture.args]);
    assert.equal(equal.status, 0, equal.stdout + equal.stderr);
    // Tightening below the current count also fails (1 violation > 0 allowed).
    const tightened = run(["--web", fixture.web, "--max-violations", "0", ...fixture.args]);
    assert.equal(tightened.status, 1, tightened.stdout + tightened.stderr);
    assert.match(tightened.stderr, /exceed --max-violations 0/);
  } finally {
    cleanup(fixture);
  }
});

test("hand-edited maxViolations that disagrees with entries fails closed", () => {
  const fixture = makeFixture({
    files: { "web/src/screens/a.tsx": 'export const A = () => <Text>Save changes now.</Text>;\n' },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    run(["--web", fixture.web, "--update-baseline", ...fixture.args]);
    const baseline = JSON.parse(readFileSync(fixture.baselinePath, "utf8"));
    baseline.maxViolations = 5;
    writeFileSync(fixture.baselinePath, JSON.stringify(baseline, null, 2));
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 2, result.stdout + result.stderr);
    assert.match(result.stderr, /maxViolations \(5\) does not match its 1 entries/);
  } finally {
    cleanup(fixture);
  }
});

test("catalog parity findings are never baselined: removing a key fails even with a baseline", () => {
  const fixture = makeFixture({
    en: { ...EN, "only.en": "Only here" },
    zh: ZH,
    files: { "web/src/screens/a.tsx": "export const A = () => null;\n" },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const updated = run(["--web", fixture.web, "--update-baseline", ...fixture.args]);
    assert.equal(updated.status, 1, updated.stdout + updated.stderr);
    assert.match(updated.stdout, /catalog-missing-in-zh/);
    const baseline = JSON.parse(readFileSync(fixture.baselinePath, "utf8"));
    assert.equal(baseline.entries.length, 0);
  } finally {
    cleanup(fixture);
  }
});

// ---------------------------------------------------------------------------
// 8. Scan surface: kit/test helpers and tests are excluded.

test("product surface excludes tests, harnesses, fixtures and the kitchen-sink test helpers", () => {
  const fixture = makeFixture({
    files: {
      "web/src/screens/a.test.tsx": 'export const T = () => <Text>测试文本</Text>;\n',
      "web/src/screens/a.harness.tsx": 'export const H = () => <Text>测试文本</Text>;\n',
      "web/src/screens/shell-test-helpers.ts": 'export const label = "测试文本";\n',
      "web/src/ui/kit/test/helper.ts": 'export const label = "测试文本";\n',
      "web/src/open-intelligent/ui/upstream.tsx": "export const U = () => <Text>Upstream copy here.</Text>;\n",
    },
    baseline: { maxViolations: 0, entries: [] },
    allowlist: [],
  });
  try {
    const result = run(["--web", fixture.web, ...fixture.args]);
    assert.equal(result.status, 0, result.stdout + result.stderr);
    assert.match(result.stdout, /scanned 0 files/);
  } finally {
    cleanup(fixture);
  }
});

// ---------------------------------------------------------------------------
// 9. JSON output is machine-readable and deterministic.

test("--json output parses and carries counts/fresh/exemptions", () => {
  const a = run(["--web", join(root, "web"), "--json"]);
  const b = run(["--web", join(root, "web"), "--json"]);
  assert.equal(a.status, 0, a.stderr);
  const parsed = JSON.parse(a.stdout);
  assert.equal(parsed.fresh, 0);
  assert.equal(parsed.structural, 0);
  assert.equal(parsed.baseline, parsed.total);
  assert.equal(parsed.exemptions.dynamicSkipped, parsed.dynamicCalls.length);
  assert.ok(parsed.exemptions.allowlist > 0);
  assert.ok(parsed.warnings > 0);
  // Deterministic across runs (no timestamps or line noise).
  assert.equal(a.stdout, b.stdout);
});

let failed = 0;
for (const result of results) {
  if (result.ok) {
    console.log(`✔ ${result.name}`);
  } else {
    failed += 1;
    console.error(`✘ ${result.name}`);
    console.error(`  ${result.error.message.split("\n").join("\n  ")}`);
  }
}
console.log(`\ni18n-lint test: ${results.length - failed} passed, ${failed} failed`);
process.exitCode = failed ? 1 : 0;
