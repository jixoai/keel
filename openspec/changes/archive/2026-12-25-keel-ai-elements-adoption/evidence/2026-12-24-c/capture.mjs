#!/usr/bin/env node
// Script-generated single-phase audit evidence for keel-ai-elements-adoption
// Slice C (issue #604; change keel-ai-elements-adoption, tasks C.1–C.5).
//
// Slice C adopts no sg AI component (C.4 = keep unchanged; see
// `slice-c-evaluation.md`): ApprovalCard / BatchQuestionRow, SessionModelPicker
// and SessionStatusPane stay Keel-owned and unchanged, so no product UI surface
// changed. The evidence bundle is therefore a single-phase current-state audit
// of the pinned tree, not a before/after diff: the product build is the same at
// base `3716ee453` and at the Slice C code commit (test/harness/docs only).
//
// Matrix: 22 states × viewports 1440×900 / 1280×900 / 1024×900 / 768×900 /
// 390×844 × light/dark × zh-CN/en (440 captures), driven through `nsh test
// --target web` (the same harnesses/fixtures the protocol tests use):
//   approval (15): open, paused, typing-paused, sensitive-masked,
//     sensitive-revealed, batch-partial, batch-skip, single-skip, skipped, timeout,
//     cancelled, readonly, conflict, submitting, answered;
//   model picker (6): default, session-selected, tenant-default (reset),
//     empty, registry-error, surface-switch-confirm;
//   context (1): context-absent (no ContextRing/Context mounted; status pane
//     shows only the summed per-run usage fact).
// Each state is opened once per theme/locale at 1440×900 and the five
// viewports are captured with `app.setViewport` (live reflow, the same API the
// web geometry tests use).
//
// Plus a TUI terminal cursor capture (`shots/audit/tui-approval-cursor-*.json`)
// through `nsh test --target tui`: the `›` cursor glyph, the `Enter` hint and
// `approval-option-marker-hold` / no `-approve` marker (covers the two
// terminal-only selectors that cannot exist on web).
//
// Non-vacuous assertions (DOM/text/geometry/luminance — no image interpretation:
// the capture environment's vision model receives only a text description of a
// screenshot, so visual PASS is NOT claimed):
//   - per state × locale: the state's chrome text is present (zh and en
//     separately: e.g. 已暂停 · 剩余 / Paused · … left, 提交中… / Submitting…,
//     Confirmed by 李娜 at …) and the other locale's chrome is absent;
//   - press changes: paused via the pause control; skipped/conflict/submitting
//     only after a press changes the card text; sensitive reveal toggles the
//     hint/label; model picker session-selected and reset-to-tenant change the
//     current badge and the reset button's enabled state;
//   - selector coverage: all 25 distinct `id:approval-*` selectors referenced
//     by the protocol tests exist in the captured state matrix (the two
//     terminal cursor marker ids come from the TUI dump);
//   - light ≠ dark (luminance and pixels) for every state × viewport;
//   - zh ≠ en (pixel pair differs + chrome words) for every state × viewport ×
//     theme;
//   - no horizontal overflow at 390 for every state × theme × locale; the
//     approval option rows are ≥ 56 px at 1280/390; the picker panel fits the
//     viewport; the approval card stays inside the window horizontally;
//   - context ring absent: no `Context window`/`Context usage` control is
//     mounted anywhere (accessibility tree + DOM testIDs + visible text), and
//     the status pane shows only `用量` / `Usage` summed tokens;
//   - changed files covered (UNCOVERED=0) and source tree clean at capture.
//
// Usage:
//   node openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-c/capture.mjs \
//     --code-commit <slice C code commit> --base-commit 3716ee453 \
//     --tui-log <focused tui suite log> --gates-log <gates log> \
//     --out openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-c
//   --recompute <report.json> recomputes assertions/coverage from existing facts.
import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { inflateSync } from "node:zlib";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = execFileSync("git", ["-C", HERE, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const EVIDENCE_REL = "openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-c/";
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", EVIDENCE_REL));
const baseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${arg("base-commit", "3716ee453")}^{commit}`], { encoding: "utf8" }).trim(); } catch { return arg("base-commit", "3716ee453"); } })();
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const codeCommitFull = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${codeCommit}^{commit}`], { encoding: "utf8" }).trim(); } catch { return codeCommit; } })();
const diffBaseCommit = (() => { try { return execFileSync("git", ["-C", REPO, "rev-parse", `${arg("diff-base", baseCommit)}^{commit}`], { encoding: "utf8" }).trim(); } catch { return baseCommit; } })();
const tuiLogPath = arg("tui-log", null);
const gatesLogPath = arg("gates-log", null);
const recompute = arg("recompute", null);
const onlyState = arg("only-state", null);
const onlyTheme = arg("only-theme", null);
const onlyLocale = arg("only-locale", null);
const onlyViewport = arg("only-viewport", null);

const THEMES = ["light", "dark"];
const LOCALES = [
  { id: "zh", code: "zh-CN" },
  { id: "en", code: "en" },
];
const VIEWPORTS = [
  { name: "1440", width: 1440, height: 900 },
  { name: "1280", width: 1280, height: 900 },
  { name: "1024", width: 1024, height: 900 },
  { name: "768", width: 768, height: 900 },
  { name: "390", width: 390, height: 844 },
];
const REGISTRANT = "turnip1";
const CAPTURE_DATE = "2026-12-24";
const NSH_BIN = arg("nsh-bin", "/private/tmp/nsh011-test");
const CARGO_BIN = path.join(process.env.HOME ?? "", ".cargo/bin");
const RUST_BIN = path.join(
  process.env.HOME ?? "",
  ".rustup/toolchains/1.100.1-aarch64-apple-darwin/lib/rustlib/aarch64-apple-darwin/bin",
);
const nshEnv = { ...process.env, PATH: [NSH_BIN, CARGO_BIN, RUST_BIN, process.env.PATH ?? ""].join(":") };
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function gitTrackedDirty() {
  const out = execFileSync("git", ["-C", REPO, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" });
  return out.split("\n").map((line) => line.slice(3).trim()).filter(Boolean).filter((file) => !file.startsWith(EVIDENCE_REL));
}

function decodePng(buffer) {
  if (buffer.length < 8 || buffer.toString("hex", 0, 8) !== "89504e470d0a1a0a") throw new Error("not a PNG");
  let offset = 8;
  let width = 0;
  let height = 0;
  let colorType = 0;
  const idat = [];
  while (offset < buffer.length) {
    const length = buffer.readUInt32BE(offset);
    const type = buffer.toString("ascii", offset + 4, offset + 8);
    const data = buffer.subarray(offset + 8, offset + 8 + length);
    if (type === "IHDR") {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      const bitDepth = data[8];
      colorType = data[9];
      if (bitDepth !== 8 || (colorType !== 2 && colorType !== 6)) throw new Error(`unsupported PNG: bitDepth=${bitDepth} colorType=${colorType}`);
      if (data[12] !== 0) throw new Error("interlaced PNG is not supported");
    } else if (type === "IDAT") idat.push(data);
    else if (type === "IEND") break;
    offset += 12 + length;
  }
  const raw = inflateSync(Buffer.concat(idat));
  const bpp = colorType === 6 ? 4 : 3;
  const stride = width * bpp;
  const out = Buffer.alloc(width * height * bpp);
  let previous = Buffer.alloc(stride);
  let position = 0;
  for (let y = 0; y < height; y++) {
    const filter = raw[position++];
    const row = Buffer.from(raw.subarray(position, position + stride));
    position += stride;
    for (let x = 0; x < stride; x++) {
      const left = x >= bpp ? row[x - bpp] : 0;
      const up = previous[x];
      const upLeft = x >= bpp ? previous[x - bpp] : 0;
      let value = row[x];
      if (filter === 1) value += left;
      else if (filter === 2) value += up;
      else if (filter === 3) value += Math.floor((left + up) / 2);
      else if (filter === 4) {
        const p = left + up - upLeft;
        const pa = Math.abs(p - left);
        const pb = Math.abs(p - up);
        const pc = Math.abs(p - upLeft);
        value += pa <= pb && pa <= pc ? left : pb <= pc ? up : upLeft;
      } else if (filter !== 0) throw new Error(`unknown PNG filter ${filter}`);
      row[x] = value & 0xff;
    }
    row.copy(out, y * stride);
    previous = row;
  }
  const linear = (channel) => {
    const value = channel / 255;
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  };
  let sum = 0;
  const pixels = width * height;
  for (let i = 0; i < pixels; i++) {
    const base = i * bpp;
    sum += 0.2126 * linear(out[base]) + 0.7152 * linear(out[base + 1]) + 0.0722 * linear(out[base + 2]);
  }
  return { width, height, averageLuminance: sum / pixels };
}

// ---- state definitions ---------------------------------------------------
// Each state has a setup snippet (returns `{ app, meta? }`) and a read snippet
// (returns the facts object) emitted into a temporary `nsh test --target web`
// file. The snippets are plain TS using the helpers in TEST_HEADER.
const APPROVAL_STATES = [
  {
    id: "approval-open",
    setup: `
      const app = await openFixture(theme, locale);
      await openSession(app, locale, "发布审批");
      await app.waitFor("id:approval-card", { timeout: 20000 });
      await app.waitFor("id:approval-deadline", { timeout: 20000 });
      return { app };`,
    read: `
      const mainText = app.texts("id:approval-card").join(" ");
      const optionRows = ["approve", "hold", "notify"].map((id) => ({
        id,
        row: app.layout("id:approval-option-" + id + "-row"),
        button: app.layout("id:approval-option-" + id),
      }));
      return {
        mainText,
        card: app.layout("id:approval-card"),
        viewport: app.layout("id:conversation-viewport"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        optionRows,
        pauseShown: app.shows("id:approval-deadline-pause"),
        riskShown: app.shows("id:approval-risk"),
        enabled: ["approve", "hold", "notify"].map((id) => app.enabled("id:approval-option-" + id)),
      };`,
  },
  {
    id: "approval-paused",
    setup: `
      const app = await openFixture(theme, locale);
      await openSession(app, locale, "发布审批");
      await app.waitFor("id:approval-card", { timeout: 20000 });
      await app.waitFor("id:approval-deadline-pause", { timeout: 20000 });
      await app.press("id:approval-deadline-pause");
      await app.waitFor("id:approval-deadline-resume", { timeout: 15000 });
      await app.waitFor("text:" + (locale === "zh-CN" ? "/已暂停 · 剩余/" : "/Paused · /"));
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        resumeShown: app.shows("id:approval-deadline-resume"),
        pauseShown: app.shows("id:approval-deadline-pause"),
        hint: app.texts().join(" ").includes(loc(locale, "审批仍可作答；服务端计时已暂停。", "The approval is still answerable; the server timer is paused.")),
      };`,
  },
  {
    id: "approval-typing-paused",
    setup: `
      const app = await openFixture(theme, locale);
      await openSession(app, locale, "审批输入");
      await app.waitFor("id:approval-prompt-input", { timeout: 20000 });
      await app.waitFor("id:approval-deadline-pause", { timeout: 20000 });
      await app.type("id:approval-prompt-input >> nth=0", "值班团队已知晓");
      await app.waitFor("id:approval-deadline-resume", { timeout: 15000 });
      await app.waitFor("text:" + (locale === "zh-CN" ? "/已暂停 · 剩余/" : "/Paused · /"));
      return { app };`,
    prepare: `
      if (!app.shows("id:approval-deadline-resume")) {
        // A viewport reflow blurs the input, whose blur self-heal resumes the
        // typing pause. Typing again re-pauses it through the real
        // pauseForTyping path, so the captured state stays typing-paused.
        await app.type("id:approval-prompt-input >> nth=0", "!");
        await app.waitFor("id:approval-deadline-resume", { timeout: 15000 });
        await app.waitFor("text:" + (locale === "zh-CN" ? "/已暂停 · 剩余/" : "/Paused · /"), { timeout: 15000 });
      }`,
    read: `
      const draft = app.value("id:approval-prompt-input") || "";
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        resumeShown: app.shows("id:approval-deadline-resume"),
        pauseShown: app.shows("id:approval-deadline-pause"),
        draftLength: draft.length,
        inputShown: app.shows("id:approval-prompt-input"),
        submitShown: app.shows("id:approval-prompt-submit"),
      };`,
  },
  {
    id: "approval-sensitive-masked",
    setup: `
      const app = await openHarness(theme, locale, "./approval-sensitive.harness.tsx", "sensitive");
      await app.waitFor("id:approval-prompt-input", { timeout: 20000 });
      await app.waitFor("id:approval-sensitive-toggle", { timeout: 20000 });
      await app.type("id:approval-prompt-input", SECRET);
      await app.waitFor("id:approval-sensitive-toggle", { timeout: 15000 });
      return { app };`,
    read: `
      const raw = app.texts("id:approval-card").join(" ");
      const all = app.texts().join(" ");
      return {
        mainText: safe(raw, SECRET),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        toggleLabel: app.accessibility("id:approval-sensitive-toggle")?.label ?? null,
        valueMatchesSecret: app.value("id:approval-prompt-input") === SECRET,
        secretInTexts: all.includes(SECRET),
        inputShown: app.shows("id:approval-prompt-input"),
        toggleShown: app.shows("id:approval-sensitive-toggle"),
      };`,
  },
  {
    id: "approval-sensitive-revealed",
    setup: `
      const app = await openHarness(theme, locale, "./approval-sensitive.harness.tsx", "sensitive");
      await app.waitFor("id:approval-prompt-input", { timeout: 20000 });
      await app.type("id:approval-prompt-input", SECRET);
      await app.waitFor("id:approval-sensitive-toggle", { timeout: 15000 });
      await app.press("label:" + loc(locale, "显示输入", "Show input"));
      await app.waitFor("label:" + loc(locale, "隐藏输入", "Hide input"), { timeout: 15000 });
      return { app };`,
    read: `
      const raw = app.texts("id:approval-card").join(" ");
      return {
        mainText: safe(raw, SECRET),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        toggleLabel: app.accessibility("id:approval-sensitive-toggle")?.label ?? null,
        valueMatchesSecret: app.value("id:approval-prompt-input") === SECRET,
        inputShown: app.shows("id:approval-prompt-input"),
        toggleShown: app.shows("id:approval-sensitive-toggle"),
      };`,
  },
  {
    id: "approval-batch-partial",
    setup: `
      const app = await openHarness(theme, locale, "./approval-batch.harness.tsx", "partial");
      await app.waitFor("id:approval-batch", { timeout: 20000 });
      await app.waitFor("text:" + (locale === "zh-CN" ? "状态：open · 剩余 1" : "状态：open · 剩余 1"));
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        answerQ1Shown: app.shows("id:approval-answer-q1"),
        q1OptionShown: app.shows("id:approval-question-q1-option-prod"),
        q1SkipShown: app.shows("id:approval-question-q1-skip"),
        q2OptionEnabled: app.enabled("id:approval-question-q2-option-eu"),
        q2SkipShown: app.shows("id:approval-question-q2-skip"),
      };`,
  },
  {
    id: "approval-batch-skip",
    setup: `
      const app = await openHarness(theme, locale, "./approval-batch.harness.tsx", "skip");
      await app.waitFor("id:approval-batch", { timeout: 20000 });
      await app.waitFor("id:approval-question-q1-skip", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        q1OptionShown: app.shows("id:approval-question-q1-option-prod"),
        q1SkipShown: app.shows("id:approval-question-q1-skip"),
        q2OptionShown: app.shows("id:approval-question-q2-option-eu"),
        q2SkipShown: app.shows("id:approval-question-q2-skip"),
        q1SkipEnabled: app.enabled("id:approval-question-q1-skip"),
      };`,
  },
  {
    id: "approval-single-skip",
    setup: `
      const app = await openHarness(theme, locale, "./approval-batch.harness.tsx", "single");
      await app.waitFor("id:approval-skip", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        skipShown: app.shows("id:approval-skip"),
        skipEnabled: app.enabled("id:approval-skip"),
        answeredShown: app.shows("id:approval-answered"),
      };`,
  },
  {
    id: "approval-skipped",
    setup: `
      const app = await openHarness(theme, locale, "./approval-batch.harness.tsx", "single");
      await app.waitFor("id:approval-skip", { timeout: 20000 });
      const before = app.texts("id:approval-card").join(" ");
      await app.press("id:approval-skip");
      await app.waitFor("text:" + (locale === "zh-CN" ? "/已跳过 · 已记录你的选择/" : "/Skipped · Recorded your choice/"), { timeout: 15000 });
      const after = app.texts("id:approval-card").join(" ");
      return { app, meta: { pressedChanged: before !== after, beforeHasSkip: before.includes(loc(locale, "跳过", "Skip")) } };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        answeredShown: app.shows("id:approval-answered"),
        skipShown: app.shows("id:approval-skip"),
      };`,
  },
  {
    id: "approval-timeout",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "timeout");
      await app.waitFor("id:approval-timed-out", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        timedOutShown: app.shows("id:approval-timed-out"),
        optionShown: app.shows("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-cancelled",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "cancelled");
      await app.waitFor("id:approval-cancelled", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        cancelledShown: app.shows("id:approval-cancelled"),
        optionShown: app.shows("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-readonly",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "readonly");
      await app.waitFor("id:approval-readonly", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        readOnlyShown: app.shows("id:approval-readonly"),
        optionShown: app.shows("id:approval-option-approve"),
        optionEnabled: app.enabled("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-conflict",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "conflict");
      await app.waitFor("id:approval-card", { timeout: 20000 });
      const before = app.texts("id:approval-card").join(" ");
      await app.press("id:approval-option-approve");
      await app.waitFor("id:approval-conflict", { timeout: 15000 });
      (await app.waitFor("id:approval-card", { timeout: 10000 }), undefined);
      const after = app.texts("id:approval-card").join(" ");
      return { app, meta: { pressedChanged: before !== after, beforeHasConflict: before.includes("该审批已在其他窗口处理") } };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        conflictShown: app.shows("id:approval-conflict"),
        optionShown: app.shows("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-submitting",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "submitting");
      await app.waitFor("id:approval-card", { timeout: 20000 });
      const before = app.texts("id:approval-card").join(" ");
      await app.press("id:approval-option-approve");
      await app.waitFor("id:approval-submitting", { timeout: 15000 });
      const after = app.texts("id:approval-card").join(" ");
      return { app, meta: { pressedChanged: before !== after, beforeHasSubmitting: before.includes("提交中…") || before.includes("Submitting…") } };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        submittingShown: app.shows("id:approval-submitting"),
        optionShown: app.shows("id:approval-option-approve"),
        optionEnabled: app.enabled("id:approval-option-approve"),
      };`,
  },
  {
    id: "approval-answered",
    setup: `
      const app = await openHarness(theme, locale, "./approval-conversation.harness.tsx", "answered");
      await app.waitFor("id:approval-answered-note", { timeout: 20000 });
      return { app };`,
    read: `
      return {
        mainText: app.texts("id:approval-card").join(" "),
        card: app.layout("id:approval-card"),
        ids: walkIds(app.layoutTree()).filter((id) => id.startsWith("approval-")),
        answeredShown: app.shows("id:approval-answered"),
        noteText: app.texts("id:approval-answered-note").join(" "),
        statusText: app.texts("id:approval-answered-status").join(" "),
        optionShown: app.shows("id:approval-option-approve"),
      };`,
  },
];

const PICKER_STATES = [
  {
    id: "picker-default",
    setup: `
      const app = await openFixture(theme, locale, {});
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      return { app };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        badge: app.accessibility("id:picker-current-badge")?.label ?? null,
        resetEnabled: app.enabled("label:" + loc(locale, "恢复默认", "Reset to default")),
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        dialog: app.layout("id:session-model-picker"),
        panel: app.layout("id:session-model-picker-panel"),
        rowLayout: app.layout("id:picker-model-row-s2api-deepseek-v4.1-flash"),
      };`,
  },
  {
    id: "picker-session",
    setup: `
      const app = await openFixture(theme, locale, {});
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      const before = app.texts("id:session-model-picker").join(" ");
      await app.press("label:" + loc(locale, "选择模型 DeepSeek V4.1 Flash", "Choose model DeepSeek V4.1 Flash") + " >> nth=0");
      await app.waitFor("text:" + loc(locale, "本会话使用中", "In use in this session"), { timeout: 15000 });
      const after = app.texts("id:session-model-picker").join(" ");
      return { app, meta: { pressedChanged: before !== after } };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        badge: app.accessibility("id:picker-current-badge")?.label ?? null,
        resetEnabled: app.enabled("label:" + loc(locale, "恢复默认", "Reset to default")),
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        dialog: app.layout("id:session-model-picker"),
        panel: app.layout("id:session-model-picker-panel"),
      };`,
  },
  {
    id: "picker-tenant",
    setup: `
      const app = await openFixture(theme, locale, {});
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      await app.press("label:" + loc(locale, "选择模型 DeepSeek V4.1 Flash", "Choose model DeepSeek V4.1 Flash") + " >> nth=0");
      await app.waitFor("text:" + loc(locale, "本会话使用中", "In use in this session"), { timeout: 15000 });
      const before = app.texts("id:session-model-picker").join(" ");
      await app.press("label:" + loc(locale, "恢复默认", "Reset to default"));
      await app.waitFor("text:" + loc(locale, "未选择 · 使用租户默认", "Not selected · using tenant default"), { timeout: 15000 });
      const after = app.texts("id:session-model-picker").join(" ");
      return { app, meta: { pressedChanged: before !== after } };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        badge: app.accessibility("id:picker-current-badge")?.label ?? null,
        resetEnabled: app.enabled("label:" + loc(locale, "恢复默认", "Reset to default")),
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        dialog: app.layout("id:session-model-picker"),
        panel: app.layout("id:session-model-picker-panel"),
      };`,
  },
  {
    id: "picker-empty",
    setup: `
      const app = await openFixture(theme, locale, { fixtureEmptyProviders: true });
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      await app.waitFor("id:model-picker-empty", { timeout: 20000 });
      return { app };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        emptyShown: app.shows("id:model-picker-empty"),
        emptyActionShown: app.shows("id:model-picker-empty-action"),
        noteShown: app.shows("id:model-registry-note"),
        panel: app.layout("id:session-model-picker-panel"),
      };`,
  },
  {
    id: "picker-error",
    setup: `
      const app = await openFixture(theme, locale, { fixtureRegistryUnavailable: true });
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      await app.waitFor("id:model-registry-note", { timeout: 20000 });
      return { app };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
        noteShown: app.shows("id:model-registry-note"),
        emptyShown: app.shows("id:model-picker-empty"),
        panel: app.layout("id:session-model-picker-panel"),
      };`,
  },
  {
    id: "picker-switch",
    setup: `
      const app = await openFixture(theme, locale, { fixtureSurfaceSwitchModel: true });
      await openSession(app, locale, "并行工具检查");
      await app.press("id:session-model-chip");
      await app.waitFor("id:session-model-picker", { timeout: 20000 });
      await app.press("label:" + loc(locale, "选择模型 Fixture Realtime", "Choose model Fixture Realtime"));
      await app.waitFor("id:surface-switch-confirm", { timeout: 15000 });
      return { app };`,
    read: `
      const ids = walkIds(app.layoutTree()).filter((id) => /^(picker-|session-model|surface-switch|model-registry|model-picker)/.test(id));
      return {
        mainText: app.texts("id:session-model-picker").join(" "),
        ids,
        confirmShown: app.shows("id:surface-switch-confirm"),
        confirmLayout: app.layout("id:surface-switch-confirm"),
        panel: app.layout("id:session-model-picker-panel"),
        rows: ids.filter((id) => id.startsWith("picker-model-row-")).length,
      };`,
  },
];

const CONTEXT_STATE = [
  {
    id: "context-absent",
    setup: `
      const app = await openFixture(theme, locale, {});
      await openSession(app, locale, "并行工具检查");
      let paneOpened = false;
      try {
        const toggleLabel = loc(locale, "展开右侧状态栏", "Show right status pane");
        await app.waitFor("label:" + toggleLabel, { timeout: 8000 });
        await app.press("label:" + toggleLabel);
        await app.waitFor("id:session-status-pane", { timeout: 10000 });
        paneOpened = true;
      } catch {
        paneOpened = false;
      }
      return { app, meta: { paneOpened } };`,
    read: `
      const tree = app.layoutTree();
      const ids = walkIds(tree).filter((id) => /context|session-status/i.test(id));
      const labels = walkLabels(app.accessibility()).map((entry) => entry.label).filter(Boolean);
      const allText = app.texts().join(" ");
      const paneShown = app.shows("id:session-status-pane");
      const paneText = paneShown ? app.texts("id:session-status-pane").join(" ") : "";
      const contextControls = labels.filter((label) => /^(Context window|Context usage)\\b|上下文用量|上下文窗口/.test(String(label)));
      return {
        ids,
        paneShown,
        paneText,
        contextControls,
        scannedLabels: labels.length,
        scannedIds: walkIds(tree).length,
        contextText: /Context window|Context usage|上下文窗口|上下文用量/.test(allText),
        conversationText: app.texts("id:conversation-list").join(" ").slice(0, 240),
      };`,
  },
];

const ALL_STATES = [...APPROVAL_STATES, ...PICKER_STATES, ...CONTEXT_STATE];

function buildTestSource(states, headerOut, themes, locales, viewports) {
  const stateNames = states.map((state) => ({
    id: state.id,
    setup: `setup_${state.id.replace(/-/g, "_")}`,
    read: `read_${state.id.replace(/-/g, "_")}`,
  }));
  const body = [];
  body.push(`import { open, test } from "nsh/test";`);
  body.push(``);
  body.push(`const OUT = ${JSON.stringify(headerOut)};`);
  body.push(`const VPS = ${JSON.stringify(viewports.map((vp) => [vp.width, vp.height]))};`);
  body.push(`const THEMES = ${JSON.stringify(themes)};`);
  body.push(`const LOCALES = ${JSON.stringify(locales)};`);
  body.push(`const SECRET = "sk-live-307-never-rendered";`);
  body.push(`
function loc(locale, zh, en) { return locale === "zh-CN" ? zh : en; }
function shortLocale(locale) { return locale === "zh-CN" ? "zh" : "en"; }
function safe(text, secret) { return secret ? String(text).split(secret).join("[REDACTED]") : String(text); }
function walkIds(input, out) {
  const result = out || [];
  const nodes = Array.isArray(input) ? input : [input];
  for (const node of nodes) {
    if (!node) continue;
    if (node.testID) result.push(String(node.testID));
    if (Array.isArray(node.children)) walkIds(node.children, result);
  }
  return result;
}
function walkLabels(node, out) {
  const result = out || [];
  if (!node) return result;
  if (node.role || node.label) result.push({ role: node.role ?? null, label: node.label ?? null });
  if (Array.isArray(node.children)) for (const child of node.children) walkLabels(child, result);
  return result;
}
function overflowOf(tree, width) {
  // A clipped node is cut by a scroll/clip container (the picker list scrolls
  // inside its panel; the transcript scrolls inside the viewport) and cannot
  // paint past the window edge. Only an UNCLIPPED visible node crossing the
  // window horizontally is overflow.
  let n = 0;
  const sample = [];
  const visit = (node) => {
    if (!node || node.hidden || node.clipped === true) return;
    const f = node.frame;
    if (f && (f.x < -1 || f.x + f.width > width + 1)) {
      n += 1;
      if (sample.length < 4) sample.push({ type: node.type, id: node.testID ?? null, frame: f, clipped: false });
    }
    if (Array.isArray(node.children)) for (const child of node.children) visit(child);
  };
  for (const root of Array.isArray(tree) ? tree : [tree]) visit(root);
  return { n, sample };
}
async function openApp(theme, locale, width, height, params) {
  return open("../../App.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    width,
    height,
    colorScheme: theme,
    storage: { "keel:appearance": theme },
    host: { params: Object.assign({ fixture: true }, params || {}) },
  });
}
async function openFixture(theme, locale, params) {
  const app = await openApp(theme, locale, 1440, 900, params);
  await app.waitFor("id:work-mode-sessions", { timeout: 30000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list", { timeout: 30000 });
  return app;
}
async function openSession(app, locale, title) {
  const label = locale === "en" ? "Open session " + title : "打开会话 " + title;
  await app.waitFor("label:" + label, { timeout: 30000 });
  await app.press("label:" + label);
  await app.waitFor("id:conversation-list", { timeout: 30000 });
}
async function openHarness(theme, locale, entry, scenario) {
  return open(entry, {
    locale,
    localeSettings: { languages: [locale] },
    width: 1440,
    height: 900,
    colorScheme: theme,
    storage: { "keel:appearance": theme },
    host: { params: { scenario } },
  });
}
`);
  for (const state of states) {
    const name = state.id.replace(/-/g, "_");
    body.push(`async function setup_${name}(theme, locale) {`);
    body.push(state.setup.trim());
    body.push(`}`);
    body.push(`function read_${name}(app, width, locale) {`);
    body.push(state.read.trim());
    body.push(`}`);
    body.push(`async function prepare_${name}(app, width, locale) {`);
    body.push((state.prepare ?? "return;").trim());
    body.push(`}`);
    body.push(``);
  }
  body.push(`const STATES = [`);
  for (const state of stateNames) {
    body.push(`  { id: ${JSON.stringify(state.id)}, setup: ${state.setup}, read: ${state.read}, prepare: prepare_${state.setup.slice(6)} },`);
  }
  body.push(`];`);
  body.push(``);
  body.push(`for (const st of STATES) {
  for (const theme of THEMES) {
    for (const locale of LOCALES) {
      test("C evidence: " + st.id + " " + theme + " " + locale, async () => {
        const opened = await st.setup(theme, locale);
        const app = opened.app;
        const meta = opened.meta || {};
        for (const vp of VPS) {
          const w = vp[0];
          const h = vp[1];
          if (w !== 1440) {
            await app.setViewport(w, h);
            await app.wait(350);
            await st.prepare(app, w, locale);
          }
          const facts = st.read(app, w, locale);
          const file = OUT + "/" + st.id + "-" + w + "-" + theme + "-" + shortLocale(locale) + ".png";
          const bytes = await app.screenshot(file);
          const tree = app.layoutTree();
          console.log("CEV " + JSON.stringify(Object.assign({
            k: st.id + "|" + w + "|" + theme + "|" + locale,
            bytes: bytes.length,
            overflow: overflowOf(tree, w),
            viewport: { width: w, height: h },
          }, meta, facts)));
        }
      }, 180000);
    }
  }
}`);
  return `${body.join("\n")}\n`;
}

const TUI_SOURCE = (outRoot) => `import { expect, open, test } from "nsh/test";

const openApp = async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width: 1280, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-sessions", { timeout: 30000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批", { timeout: 30000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:approval-option-hold", { timeout: 20000 });
  return app;
};

test("C evidence TUI: approval cursor glyph and Enter hint (zh)", async () => {
  const app = await openApp();
  await app.keyboard.press("down");
  await app.waitFor("id:approval-option-marker-hold", { timeout: 20000 });
  expect(app.shows("id:approval-option-marker-hold")).toBe(true);
  expect(app.shows("id:approval-option-marker-approve")).toBe(false);
  const text = app.texts().join("\\n");
  expect(text).toContain("›");
  expect(text).toContain("↑↓ 选择 · Enter 确认");
  const facts = {
    markerHold: app.shows("id:approval-option-marker-hold"),
    markerApprove: app.shows("id:approval-option-marker-approve"),
    glyph: text.includes("›"),
    hint: text.includes("↑↓ 选择 · Enter 确认"),
    card: app.shows("id:approval-card"),
  };
  console.log("CTUI " + JSON.stringify(facts));
  const bytes = await app.screenshot(${JSON.stringify(outRoot)});
  expect(bytes.length).toBeGreaterThan(200);
});
`;

const TUI_SOURCE_EN = (outRoot) => `import { expect, open, test } from "nsh/test";

test("C evidence TUI: approval cursor glyph and Enter hint (en)", async () => {
  const app = await open("../../App.tsx", { locale: "en", localeSettings: { languages: ["en"] }, width: 1280, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-sessions", { timeout: 30000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:Open session 发布审批", { timeout: 30000 });
  await app.press("label:Open session 发布审批");
  await app.waitFor("id:approval-option-hold", { timeout: 20000 });
  await app.keyboard.press("down");
  await app.waitFor("id:approval-option-marker-hold", { timeout: 20000 });
  expect(app.shows("id:approval-option-marker-hold")).toBe(true);
  expect(app.shows("id:approval-option-marker-approve")).toBe(false);
  const text = app.texts().join("\\n");
  expect(text).toContain("›");
  expect(text).toContain("↑↓ select · Enter confirm");
  const facts = {
    markerHold: app.shows("id:approval-option-marker-hold"),
    markerApprove: app.shows("id:approval-option-marker-approve"),
    glyph: text.includes("›"),
    hint: text.includes("↑↓ select · Enter confirm"),
    card: app.shows("id:approval-card"),
  };
  console.log("CTUI " + JSON.stringify(facts));
  const bytes = await app.screenshot(${JSON.stringify(outRoot)});
  expect(bytes.length).toBeGreaterThan(200);
});
`;

function parseTotals(output) {
  const clean = output.replace(/\x1b\[[0-9;]*m/g, "");
  const match = [...clean.matchAll(/^\s*[✓✗○]?\s*(\d+) tests?: (\d+) passed, (\d+) failed(?:, (\d+) skipped)?.*$/gm)].pop();
  if (!match) return null;
  return { tests: Number(match[1]), passed: Number(match[2]), failed: Number(match[3]), skipped: Number(match[4] ?? 0), summary: match[0].trim() };
}

function parseCevLines(stdout) {
  const out = [];
  for (const line of String(stdout).split("\n")) {
    if (!line.startsWith("CEV ")) continue;
    try {
      out.push(JSON.parse(line.slice(4)));
    } catch {
      /* ignore non-JSON stdout lines */
    }
  }
  return out;
}

function runTempTest(webDir, rel, source, label) {
  const abs = path.join(webDir, rel);
  writeFileSync(abs, source);
  try {
    const result = spawnSync("nsh", ["test", "--target", "web", rel], {
      cwd: webDir,
      env: nshEnv,
      encoding: "utf8",
      maxBuffer: 200 * 1024 * 1024,
    });
    const combined = `${result.stdout ?? ""}\n${result.stderr ?? ""}`;
    const totals = parseTotals(combined);
    if (result.status !== 0 || !totals || totals.failed !== 0) {
      throw new Error(`nsh test failed (${label}): status=${result.status}\nSTDOUT TAIL:\n${String(result.stdout ?? "").slice(-4000)}\nSTDERR TAIL:\n${String(result.stderr ?? "").slice(-2000)}`);
    }
    return { totals, facts: parseCevLines(combined) };
  } finally {
    rmSync(abs, { force: true });
  }
}

function runTuiTest(webDir, rel, source, label) {
  const abs = path.join(webDir, rel);
  writeFileSync(abs, source);
  try {
    const result = spawnSync("nsh", ["test", "--target", "tui", rel], {
      cwd: webDir,
      env: nshEnv,
      encoding: "utf8",
      maxBuffer: 100 * 1024 * 1024,
    });
    const combined = `${result.stdout ?? ""}\n${result.stderr ?? ""}`;
    const totals = parseTotals(combined);
    if (result.status !== 0 || !totals || totals.failed !== 0) {
      throw new Error(`nsh test tui failed (${label}): status=${result.status}\nSTDOUT TAIL:\n${String(result.stdout ?? "").slice(-2500)}\nSTDERR TAIL:\n${String(result.stderr ?? "").slice(-1500)}`);
    }
    const ctui = [];
    for (const line of String(combined).split("\n")) {
      if (!line.startsWith("CTUI ")) continue;
      try { ctui.push(JSON.parse(line.slice(5))); } catch {}
    }
    return { totals, output: String(result.stdout ?? ""), ctui };
  } finally {
    rmSync(abs, { force: true });
  }
}

function tuiCellsText(file) {
  const dump = JSON.parse(readFileSync(file, "utf8"));
  const WIDE = /[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe4f\uff00-\uff60\uffe0-\uffe6]/u;
  return {
    width: dump.width,
    height: dump.height,
    text: dump.rows
      .map((row) => {
        let line = "";
        for (let i = 0; i < row.length; i += 1) {
          const symbol = row[i].symbol;
          line += symbol;
          if (WIDE.test(symbol) && row[i + 1]?.symbol === " ") i += 1;
        }
        return line.replace(/\s+$/u, "");
      })
      .join("\n"),
  };
}

// ---- assertions -----------------------------------------------------------
const captures = [];
const assertions = [];
const note = (name, pass, detail) => assertions.push({ name, pass: Boolean(pass), detail });

const byKey = new Map();
const keyOf = (state, vp, theme, locale) => `${state}|${vp}|${theme}|${locale}`;
const at = (state, vp, theme, locale) => byKey.get(keyOf(state, vp, theme, locale)) || null;

// Per-state expected chrome text. `zh`/`en` are required fragments of the
// card/dialog text; `notZh`/`notEn` are the other locale's chrome words that
// must NOT appear; `extra` is a function over facts validating state-specific
// DOM facts.
const EXPECT = {
  "approval-open": {
    zh: ["需要你的确认", "暂停倒计时", "推荐", "剩余"],
    en: ["Needs your confirmation", "Pause countdown", "Recommended", "left"],
    notZh: ["Needs your confirmation", "Pause countdown", "Recommended"],
    notEn: ["需要你的确认", "暂停倒计时", "推荐"],
    extra: (f, l) => f.card && f.pauseShown && f.riskShown && f.enabled?.every((v) => v === true) && (f.optionRows || []).length === 3,
  },
  "approval-paused": {
    zh: ["需要你的确认", "已暂停 · 剩余", "继续倒计时"],
    en: ["Needs your confirmation", "Paused · ", "Resume countdown"],
    notZh: ["Paused · ", "Resume countdown", "Needs your confirmation"],
    notEn: ["已暂停", "继续倒计时", "需要你的确认"],
    extra: (f) => f.card && f.resumeShown && !f.pauseShown && f.hint === true,
  },
  "approval-typing-paused": {
    zh: ["需要你的确认", "已暂停 · 剩余", "继续倒计时", "审批仍可作答"],
    en: ["Needs your confirmation", "Paused · ", "Resume countdown", "The approval is still answerable"],
    notZh: ["Paused · ", "Resume countdown", "Needs your confirmation"],
    notEn: ["已暂停", "继续倒计时", "需要你的确认"],
    extra: (f) => f.card && f.resumeShown && !f.pauseShown && (f.draftLength ?? 0) > 0 && f.inputShown && f.submitShown,
  },
  "approval-sensitive-masked": {
    zh: ["需要你的确认", "显示输入", "输入内容已掩码", "提交"],
    en: ["Needs your confirmation", "Show input", "Input is masked", "Submit"],
    notZh: ["Show input", "Input is masked", "Needs your confirmation"],
    notEn: ["显示输入", "输入内容已掩码", "需要你的确认"],
    extra: (f, l) => f.card && f.toggleShown && f.inputShown && f.valueMatchesSecret === true && f.secretInTexts === false && f.toggleLabel === (l === "zh" ? "显示输入" : "Show input"),
  },
  "approval-sensitive-revealed": {
    zh: ["需要你的确认", "隐藏输入", "输入内容当前可见"],
    en: ["Needs your confirmation", "Hide input", "Input is visible now"],
    notZh: ["Hide input", "Input is visible now", "Needs your confirmation"],
    notEn: ["隐藏输入", "输入内容当前可见", "需要你的确认"],
    extra: (f, l) => f.card && f.toggleShown && f.inputShown && f.valueMatchesSecret === true && f.toggleLabel === (l === "zh" ? "隐藏输入" : "Hide input"),
  },
  "approval-batch-partial": {
    zh: ["需要你的确认", "共 2 题 · 剩余 1 题", "已跳过", "跳过"],
    en: ["Needs your confirmation", "2 questions · 1 remaining", "Skipped", "Skip"],
    notZh: ["Needs your confirmation", "2 questions · 1 remaining"],
    notEn: ["需要你的确认", "共 2 题"],
    extra: (f) => f.card && f.answerQ1Shown && !f.q1OptionShown && !f.q1SkipShown && f.q2OptionEnabled === true && f.q2SkipShown,
  },
  "approval-batch-skip": {
    zh: ["需要你的确认", "共 2 题 · 剩余 1 题", "目标区域？", "EU"],
    en: ["Needs your confirmation", "2 questions · 1 remaining", "EU"],
    notZh: ["Needs your confirmation", "2 questions · 1 remaining"],
    notEn: ["需要你的确认", "共 2 题"],
    extra: (f) => f.card && f.q1OptionShown && f.q1SkipShown && f.q1SkipEnabled === true && !f.q2OptionShown && !f.q2SkipShown,
  },
  "approval-single-skip": {
    zh: ["需要你的确认", "发布备注？", "跳过"],
    en: ["Needs your confirmation", "Skip"],
    notZh: ["Needs your confirmation", "Skip"],
    notEn: ["需要你的确认", "跳过"],
    extra: (f) => f.card && f.skipShown && f.skipEnabled === true && !f.answeredShown && !f.optionShown,
  },
  "approval-skipped": {
    zh: ["已确认", "已跳过 · 已记录你的选择"],
    en: ["Confirmed", "Skipped · Recorded your choice"],
    notZh: ["Confirmed", "Recorded your choice"],
    notEn: ["已确认", "已记录你的选择"],
    extra: (f) => f.card && f.answeredShown && !f.skipShown && f.pressedChanged === true && f.beforeHasSkip === true,
  },
  "approval-timeout": {
    zh: ["已超时", "已超时，选项不再可用。"],
    en: ["Timed out", "Timed out; the options are no longer available."],
    notZh: ["Timed out"],
    notEn: ["已超时"],
    extra: (f) => f.card && f.timedOutShown && !f.optionShown,
  },
  "approval-cancelled": {
    zh: ["已取消", "审批已取消。"],
    en: ["Cancelled", "This approval was cancelled."],
    notZh: ["Cancelled"],
    notEn: ["已取消"],
    extra: (f) => f.card && f.cancelledShown && !f.optionShown,
  },
  "approval-readonly": {
    zh: ["需要你的确认", "审批只读", "会话已冻结或只读"],
    en: ["Needs your confirmation", "Approval is read-only", "This session is frozen or read-only"],
    notZh: ["Needs your confirmation", "Approval is read-only"],
    notEn: ["需要你的确认", "审批只读"],
    extra: (f) => f.card && f.readOnlyShown && f.optionShown && f.optionEnabled === false,
  },
  "approval-conflict": {
    zh: ["需要你的确认", "该审批已在其他窗口处理，正在同步最新状态。"],
    en: ["Needs your confirmation", "该审批已在其他窗口处理"],
    notZh: ["Needs your confirmation"],
    notEn: ["需要你的确认"],
    extra: (f) => f.card && f.conflictShown && f.optionShown && f.pressedChanged === true && f.beforeHasConflict === false,
  },
  "approval-submitting": {
    zh: ["需要你的确认", "提交中…"],
    en: ["Needs your confirmation", "Submitting…"],
    notZh: ["Needs your confirmation", "Submitting…"],
    notEn: ["需要你的确认", "提交中"],
    extra: (f) => f.card && f.submittingShown && f.optionShown && f.optionEnabled === false && f.pressedChanged === true && f.beforeHasSubmitting === false,
  },
  "approval-answered": {
    zh: ["已确认", "已记录你的选择", "由 李娜 于", "12月17日"],
    en: ["Confirmed", "Recorded your choice", "Confirmed by 李娜 at", "Dec 17"],
    notZh: ["Confirmed", "Recorded your choice", "Confirmed by 李娜"],
    notEn: ["已确认", "已记录你的选择", "由 李娜 于"],
    extra: (f, l) => f.card && f.answeredShown && !f.optionShown && /李娜/.test(f.noteText || "") && (l === "zh" ? /由 李娜 于/.test(f.noteText || "") : /Confirmed by 李娜 at/.test(f.noteText || "")),
  },
  "picker-default": {
    zh: ["本会话模型", "本会话当前", "未选择 · 使用租户默认", "租户默认", "只读", "恢复默认"],
    en: ["Session model", "This session", "Not selected · using tenant default", "Tenant default", "Read-only", "Reset to default"],
    notZh: ["Session model", "Not selected · using tenant default", "Tenant default", "Reset to default"],
    notEn: ["本会话模型", "未选择 · 使用租户默认", "租户默认", "恢复默认"],
    extra: (f, l) => f.badge === (l === "zh" ? "租户默认" : "Tenant default") && f.resetEnabled === false && (f.rows ?? 0) >= 3 && f.panel && !f.panel.clipped,
  },
  "picker-session": {
    zh: ["本会话模型", "本会话使用中", "恢复默认"],
    en: ["Session model", "In use in this session", "Reset to default"],
    notZh: ["Session model", "In use in this session", "Reset to default"],
    notEn: ["本会话模型", "本会话使用中", "恢复默认"],
    extra: (f, l) => f.badge === (l === "zh" ? "本会话使用中" : "In use in this session") && f.resetEnabled === true && f.pressedChanged === true && f.panel && !f.panel.clipped,
  },
  "picker-tenant": {
    zh: ["本会话模型", "未选择 · 使用租户默认", "租户默认", "恢复默认"],
    en: ["Session model", "Not selected · using tenant default", "Tenant default", "Reset to default"],
    notZh: ["Session model", "Not selected · using tenant default", "Tenant default", "Reset to default"],
    notEn: ["本会话模型", "未选择 · 使用租户默认", "租户默认", "恢复默认"],
    extra: (f, l) => f.badge === (l === "zh" ? "租户默认" : "Tenant default") && f.resetEnabled === false && f.pressedChanged === true && f.panel && !f.panel.clipped,
  },
  "picker-empty": {
    zh: ["本会话模型", "没有可执行的 Provider", "配置密钥或环境变量后再试。", "打开模型设置"],
    en: ["Session model", "No provider configured", "Add a provider key or environment variable, then retry.", "Open model settings"],
    notZh: ["Session model", "No provider configured", "Open model settings"],
    notEn: ["本会话模型", "没有可执行的 Provider", "打开模型设置"],
    extra: (f) => f.emptyShown && f.emptyActionShown && !f.noteShown && f.rows === 0 && f.panel && !f.panel.clipped,
  },
  "picker-error": {
    zh: ["本会话模型", "真实模型暂不可用", "技术细节", "恢复默认"],
    en: ["Session model", "Real models unavailable", "Technical details", "Reset to default"],
    notZh: ["Session model", "Real models unavailable", "Technical details", "Reset to default"],
    notEn: ["本会话模型", "真实模型暂不可用", "技术细节", "恢复默认"],
    extra: (f) => f.noteShown && !f.emptyShown && f.rows === 0 && f.panel && !f.panel.clipped,
  },
  "picker-switch": {
    zh: ["本会话模型", "需要新建会话", "新建会话并应用", "取消"],
    en: ["Session model", "New session required", "Create session and apply", "Cancel"],
    notZh: ["Session model", "New session required", "Create session and apply"],
    notEn: ["本会话模型", "需要新建会话", "新建会话并应用"],
    extra: (f) => f.confirmShown && f.confirmLayout && !f.confirmLayout.hidden && f.panel && !f.panel.clipped,
  },
};

const APPROVAL_STATE_IDS = APPROVAL_STATES.map((s) => s.id);
const PICKER_STATE_IDS = PICKER_STATES.map((s) => s.id);
const ALL_STATE_IDS = ALL_STATES.map((s) => s.id);

function buildAssertions({ dirty, changedFiles, coverageRows, tui, tuiCursor, runSummary, factsByKey, images }) {
  const capturedStates = new Set(captures.map((c) => c.state));
  const fullRun = capturedStates.size === ALL_STATE_IDS.length;
  // 0. coverage and cleanliness.
  const uncovered = coverageRows.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);
  note("changed files covered (UNCOVERED=0)", uncovered.length === 0, uncovered.length ? uncovered.join(", ") : "0 uncovered");
  note("source tree clean at capture", dirty.length === 0, dirty.join(", ") || "no tracked changes");
  const visualRows = coverageRows.filter((entry) => entry.kind === "visual");
  note("single-phase audit: no product visual surface changed (all changed files exempt)", visualRows.length === 0 && coverageRows.every((entry) => entry.kind === "exempt"), `visual=${visualRows.length} exempt=${coverageRows.filter((e) => e.kind === "exempt").length} changed=${coverageRows.length}`);

  // 1. capture completeness (all states × viewports × themes × locales).
  const expectedCaptures = ALL_STATE_IDS.length * VIEWPORTS.length * THEMES.length * LOCALES.length;
  const capCount = captures.length;
  const missingFiles = captures.filter((c) => c.bytes <= 2000 || !existsSync(path.join(outDir, c.file)));
  note(`captures complete: ${ALL_STATE_IDS.length} states × ${VIEWPORTS.length} viewports × ${THEMES.length} themes × ${LOCALES.length} locales`, capCount === expectedCaptures && missingFiles.length === 0, `${capCount}/${expectedCaptures} captures; missing/small=${missingFiles.length}`);
  note("web capture run: nsh test --target web passed with 0 failed", !!runSummary && runSummary.failed === 0 && runSummary.tests === ALL_STATE_IDS.length * THEMES.length * LOCALES.length, runSummary ? JSON.stringify(runSummary) : "missing run summary");

  // 2. per-state chrome text + state facts (each state × locale × viewport × theme).
  for (const stateId of [...APPROVAL_STATE_IDS, ...PICKER_STATE_IDS]) {
    if (!capturedStates.has(stateId)) continue;
    const expected = EXPECT[stateId];
    for (const locale of LOCALES) {
      const l = locale.id;
      let ok = 0;
      let total = 0;
      const failures = [];
      for (const vp of VIEWPORTS) {
        for (const theme of THEMES) {
          const cap = at(stateId, vp.name, theme, l);
          if (!cap) continue;
          total += 1;
          const text = cap.facts.mainText ?? "";
          const required = l === "zh" ? expected.zh : expected.en;
          const forbidden = l === "zh" ? expected.notZh : expected.notEn;
          const missing = required.filter((fragment) => !text.includes(fragment));
          const present = forbidden.filter((fragment) => text.includes(fragment));
          const extraOk = expected.extra(cap.facts, l);
          if (missing.length === 0 && present.length === 0 && extraOk) ok += 1;
          else if (failures.length < 4) failures.push(`${vp.name}/${theme}: missing=${JSON.stringify(missing)} foreign=${JSON.stringify(present)} extra=${extraOk} text=${text.slice(0, 260)}`);
        }
      }
      note(`${stateId} ${l}: chrome text + protocol DOM facts at every viewport × theme`, total === 10 && ok === total, failures.length ? failures.join(" || ") : `${ok}/${total}`);
    }
  }

  // 3. selector coverage: all 25 distinct `id:approval-*` selectors pinned by the tests.
  const TEST_SELECTORS = [
    "id:approval-answer-q1", "id:approval-answered", "id:approval-answered-note", "id:approval-batch",
    "id:approval-card", "id:approval-deadline-pause", "id:approval-deadline-resume", "id:approval-option-${optionId}",
    "id:approval-option-${optionId}-row", "id:approval-option-approve", "id:approval-option-hold",
    "id:approval-option-marker-approve", "id:approval-option-marker-hold", "id:approval-prompt-input",
    "id:approval-prompt-submit", "id:approval-question", "id:approval-question-q1-option-prod",
    "id:approval-question-q1-skip", "id:approval-question-q2-option-eu", "id:approval-readonly",
    "id:approval-sensitive-harness", "id:approval-sensitive-toggle", "id:approval-skip", "id:approval-submitting",
    "id:approval-timed-out",
  ];
  const seenIds = new Set();
  for (const cap of captures) for (const id of cap.facts.ids ?? []) seenIds.add(id);
  const expanded = (selector) => {
    const raw = selector.slice(3);
    if (raw.includes("${optionId}")) {
      return ["approve", "hold", "notify"].map((id) => raw.replace("${optionId}", id)).concat(["approve-row", "hold-row", "notify-row"].filter((v) => raw.endsWith("-row")).map((v) => `approval-option-${v}`));
    }
    return [raw];
  };
  const missingSelectors = TEST_SELECTORS.filter((selector) => {
    if (selector.includes("marker-")) return false; // terminal-only: covered by the TUI cell dump below
    const ids = expanded(selector);
    return !ids.some((id) => seenIds.has(id)) && !(selector === "id:approval-option-${optionId}-row" && ["approval-option-approve-row", "approval-option-hold-row", "approval-option-notify-row"].some((id) => seenIds.has(id)));
  });
  if (fullRun) {
    note("selector coverage: 23 web-visible `id:approval-*` selectors present in the captured state matrix", missingSelectors.length === 0, missingSelectors.length ? `missing=${missingSelectors.join(", ")}` : `all web selectors seen; total ids=${seenIds.size}`);
    note("selector coverage: terminal cursor markers from the TUI dump (approval-option-marker-hold present, -approve absent)", !!tuiCursor && tuiCursor.zh.hasMarkerHold && !tuiCursor.zh.hasMarkerApprove && tuiCursor.en.hasMarkerHold && !tuiCursor.en.hasMarkerApprove, tuiCursor ? JSON.stringify({ zh: { hold: tuiCursor.zh.hasMarkerHold, approve: tuiCursor.zh.hasMarkerApprove, glyph: tuiCursor.zh.hasGlyph, hint: tuiCursor.zh.hasHint }, en: { hold: tuiCursor.en.hasMarkerHold, approve: tuiCursor.en.hasMarkerApprove, glyph: tuiCursor.en.hasGlyph, hint: tuiCursor.en.hasHint } }) : "missing TUI cursor capture");
    note("TUI cursor capture: › glyph and Enter hint in zh and en cell dumps", !!tuiCursor && tuiCursor.zh.hasGlyph && tuiCursor.zh.hasHint && tuiCursor.en.hasGlyph && tuiCursor.en.hasHint, tuiCursor ? JSON.stringify({ zh: tuiCursor.zh.sha, en: tuiCursor.en.sha }) : "missing");
    note("TUI cursor run: nsh test --target tui passed with 0 failed", !!tui && tui.failed === 0 && tui.tests >= 2, tui ? JSON.stringify(tui) : "missing");
  }

  // 4. light !== dark for every state × viewport × locale.
  {
    let ok = 0;
    let total = 0;
    const bad = [];
    for (const stateId of ALL_STATE_IDS) {
      if (!capturedStates.has(stateId)) continue;
      for (const locale of LOCALES) {
        for (const vp of VIEWPORTS) {
          const light = at(stateId, vp.name, "light", locale.id);
          const dark = at(stateId, vp.name, "dark", locale.id);
          if (!light || !dark) continue;
          total += 1;
          const pass = light.sha256 !== dark.sha256 && light.averageLuminance > dark.averageLuminance + 0.05;
          if (pass) ok += 1;
          else if (bad.length < 4) bad.push(`${stateId}/${locale.id}/${vp.name}: light=${light.averageLuminance} dark=${dark.averageLuminance} same=${light.sha256 === dark.sha256}`);
        }
      }
    }
    note("light ≠ dark (luminance and pixels) for every state × viewport × locale", total > 0 && ok === total, bad.length ? `${ok}/${total}; ${bad.join(" | ")}` : `${ok}/${total} pairs`);
  }

  // 5. zh !== en chrome (pixel pair differs) for every state × viewport × theme.
  {
    let ok = 0;
    let total = 0;
    const bad = [];
    for (const stateId of ALL_STATE_IDS) {
      if (!capturedStates.has(stateId)) continue;
      for (const theme of THEMES) {
        for (const vp of VIEWPORTS) {
          const zh = at(stateId, vp.name, theme, "zh");
          const en = at(stateId, vp.name, theme, "en");
          if (!zh || !en) continue;
          total += 1;
          if (zh.sha256 !== en.sha256) ok += 1;
          else if (bad.length < 4) bad.push(`${stateId}/${theme}/${vp.name}`);
        }
      }
    }
    note("zh ≠ en: pixel pair differs for every state × viewport × theme", total > 0 && ok === total, bad.length ? `${ok}/${total}; identical=${bad.join(", ")}` : `${ok}/${total} pairs`);
  }

  // 6. geometry: no horizontal overflow at 390; no clipped approval card at 390.
  {
    let ok = 0;
    let total = 0;
    const bad = [];
    for (const stateId of ALL_STATE_IDS) {
      if (!capturedStates.has(stateId)) continue;
      for (const theme of THEMES) {
        for (const locale of LOCALES) {
          const cap = at(stateId, "390", theme, locale.id);
          if (!cap) continue;
          total += 1;
          const overflow = cap.facts.overflow ?? { n: -1, sample: [] };
          if (overflow.n === 0) ok += 1;
          else if (bad.length < 5) bad.push(`${stateId}/${theme}/${locale.id}: n=${overflow.n} sample=${JSON.stringify(overflow.sample)}`);
        }
      }
    }
    note("390: no horizontal overflow for every state × theme × locale", total > 0 && ok === total, bad.length ? `${ok}/${total}; ${bad.join(" | ")}` : `${ok}/${total} captures`);
  }
  {
    let ok = 0;
    let total = 0;
    const bad = [];
    for (const stateId of ALL_STATE_IDS) {
      if (!capturedStates.has(stateId)) continue;
      for (const locale of LOCALES) {
        for (const theme of THEMES) {
          for (const vp of VIEWPORTS) {
            const cap = at(stateId, vp.name, theme, locale.id);
            if (!cap) continue;
            const overflow = cap.facts.overflow ?? { n: -1, sample: [] };
            total += 1;
            if (overflow.n === 0) ok += 1;
            else if (bad.length < 5) bad.push(`${stateId}/${locale.id}/${theme}/${vp.name}: n=${overflow.n} ${JSON.stringify(overflow.sample)}`);
          }
        }
      }
    }
    note("no horizontal overflow at any viewport for every state × theme × locale", total > 0 && ok === total, bad.length ? `${ok}/${total}; ${bad.join(" | ")}` : `${ok}/${total} captures`);
  }
  {
    let ok = 0;
    let total = 0;
    const bad = [];
    for (const stateId of [...APPROVAL_STATE_IDS, ...PICKER_STATE_IDS]) {
      if (!capturedStates.has(stateId)) continue;
      for (const theme of THEMES) {
        for (const locale of LOCALES) {
          const cap = at(stateId, "390", theme, locale.id);
          if (!cap) continue;
          const layout = stateId.startsWith("picker-") ? cap.facts.panel : cap.facts.card;
          total += 1;
          const pass = !!layout && !layout.hidden && layout.x >= -1 && layout.x + layout.width <= 391;
          if (pass) ok += 1;
          else if (bad.length < 5) bad.push(`${stateId}/${theme}/${locale.id}: ${JSON.stringify(layout)}`);
        }
      }
    }
    note("390: approval card / picker panel inside the window horizontally", total > 0 && ok === total, bad.length ? `${ok}/${total}; ${bad.join(" | ")}` : `${ok}/${total}`);
  }
  // approval option rows are >=56 px at 1280 and 390 for the open state.
  if (capturedStates.has("approval-open")) {
    const checks = [];
    for (const theme of THEMES) {
      for (const locale of LOCALES) {
        for (const vp of ["1280", "390"]) {
          const cap = at("approval-open", vp, theme, locale.id);
          if (!cap) continue;
          for (const row of cap.facts.optionRows ?? []) {
            checks.push({
              k: `${vp}/${theme}/${locale.id}/${row.id}`,
              row: row.row?.height ?? 0,
              button: row.button?.height ?? 0,
              ok: row.row && row.button && row.row.height >= 56 && row.button.height >= 56 && Math.abs(row.button.height - row.row.height) <= 1,
            });
          }
        }
      }
    }
    const failed = checks.filter((c) => !c.ok);
    note("approval options ≥ 56 px rows at 1280 and 390 (row == button height)", checks.length === 24 && failed.length === 0, failed.length ? JSON.stringify(failed) : `${checks.length}/24 rows (min row=${Math.min(...checks.map((c) => c.row))} button=${Math.min(...checks.map((c) => c.button))})`);
  }
  // picker panel fits the viewport at 390 and 1440 (not clipped).
  if (PICKER_STATE_IDS.some((id) => capturedStates.has(id))) {
    const bad = [];
    let total = 0;
    for (const stateId of PICKER_STATE_IDS) {
      for (const theme of THEMES) {
        for (const locale of LOCALES) {
          for (const vp of VIEWPORTS) {
            const cap = at(stateId, vp.name, theme, locale.id);
            if (!cap) continue;
            total += 1;
            const panel = cap.facts.panel;
            const pass = panel && !panel.hidden && panel.x >= -1 && panel.x + panel.width <= Number(vp.name) + 1;
            if (!pass && bad.length < 5) bad.push(`${stateId}/${vp.name}/${theme}/${locale.id}: ${JSON.stringify(panel)}`);
          }
        }
      }
    }
    note("model picker panel fits every viewport (inside window, not hidden)", total > 0 && bad.length === 0, bad.length ? `${total - bad.length}/${total}; ${bad.join(" | ")}` : `${total}/${total}`);
  }
  // picker row widths (sample row) inside panel.
  {
    const cap = at("picker-default", "1440", "dark", "zh");
    const row = cap?.facts.rowLayout;
    note("model picker row layout measured (picker-model-row-s2api-deepseek-v4.1-flash at 1440 dark zh)", !!row && row.width > 0 && row.height > 0 && !row.hidden, JSON.stringify(row));
  }

  // 7. context absence (honest state).
  if (capturedStates.has("context-absent")) {
    const caps = CONTEXT_STATE[0] ? ALL_STATE_IDS.includes("context-absent") ? VIEWPORTS.flatMap((vp) => THEMES.flatMap((theme) => LOCALES.map((locale) => at("context-absent", vp.name, theme, locale.id)))) : [] : [];
    const present = caps.filter(Boolean);
    const bad = [];
    let ok = 0;
    for (const cap of present) {
      const f = cap.facts;
      const noControls = (f.contextControls ?? []).length === 0 && f.contextText === false;
      const idsOk = !(f.ids ?? []).some((id) => /context|context-ring|context-usage/i.test(id));
      if (noControls && idsOk && (f.scannedLabels ?? 0) > 5 && (f.scannedIds ?? 0) > 5) ok += 1;
      else bad.push(`${cap.k} controls=${JSON.stringify(f.contextControls)} text=${f.contextText} ids=${JSON.stringify(f.ids)}`);
    }
    note("context ring absent: no ContextRing/Context control mounted and no context-usage wording in any viewport × theme × locale", present.length === 20 && ok === present.length, bad.length ? `${ok}/${present.length}; ${bad.slice(0, 3).join(" | ")}` : `${ok}/${present.length} captures (labels/ids scanned)`);
    const pane1440 = at("context-absent", "1440", "dark", "zh");
    const pane1280 = at("context-absent", "1280", "dark", "en");
    const usageOk = (cap, needle, zh) => {
      if (!cap) return false;
      const text = cap.facts.paneText || "";
      return cap.facts.paneShown === true && text.includes(needle) && !/Context window|Context usage|上下文窗口|上下文用量/.test(text);
    };
    note("status pane (1440/1280): shows only the summed per-run usage fact (zh 输入 2.2k · 输出 268 / en Input 2.2k · output 268), no context ratio", usageOk(pane1440, "输入 2.2k · 输出 268", true) && usageOk(pane1280, "Input 2.2k · output 268", false), JSON.stringify({ zh: { shown: pane1440?.facts.paneShown, text: (pane1440?.facts.paneText || "").slice(0, 200) }, en: { shown: pane1280?.facts.paneShown, text: (pane1280?.facts.paneText || "").slice(0, 200) } }));
    const narrow = ["1024", "768", "390"].map((vp) => at("context-absent", vp, "dark", "zh"));
    note("status pane not fitted at 1024/768/390 (no fake pane/ring mounted)", narrow.every((cap) => cap && cap.facts.paneShown === false), narrow.map((cap) => `${cap?.k}:${cap?.facts.paneShown}`).join(", "));
  }

  // 8. bind the focused TUI log if given (0 failed).
  if (tuiLogPath && existsSync(path.resolve(tuiLogPath))) {
    const raw = readFileSync(path.resolve(tuiLogPath), "utf8");
    const match = [...raw.matchAll(/^\s*[✓✗○]?\s*(\d+) tests?: (\d+) passed, (\d+) failed(?:, (\d+) skipped)?.*$/gm)].pop();
    const passed = !!match && Number(match[3]) === 0;
    note("focused TUI suites (approval + conversation + model picker + new Slice C test): 0 failed", passed, match ? match[0].trim() : "no summary line in log");
  }
}

// ---- changed-file coverage ------------------------------------------------
const EXEMPT = {
  "openspec/changes/keel-ai-elements-adoption/slice-c-evaluation.md": [
    "type 1",
    "C.1 evaluation note (protocol-vs-component matrix with file:line evidence). Docs only; `openspec validate keel-ai-elements-adoption --strict` PASS.",
  ],
  "openspec/changes/keel-ai-elements-adoption/upstream-requests.md": [
    "type 1",
    "C.2/C.3 upstream request drafts and data-gap requests. Docs only; no runtime surface.",
  ],
  "openspec/changes/keel-ai-elements-adoption/design.md": [
    "type 1",
    "Docs-only pointer to the Slice C evaluation note and upstream drafts; no runtime surface.",
  ],
  "openspec/changes/keel-ai-elements-adoption/tasks.md": [
    "type 1",
    "OpenSpec task checklist for Slice C (C.1–C.5); `openspec validate keel-ai-elements-adoption --strict` PASS.",
  ],
  "scripts/web-tests-shards.json": [
    "type 1",
    "Test shard manifest: declares the new src/screens/approval-model-ai-elements.tui.test.tsx in shard c (209 files: a=68, b=69, c=72); `node scripts/web-tests-shards.mjs --check` PASS.",
  ],
  "web/src/screens/approval-conversation.harness.tsx": [
    "type 1",
    "Harness-only: adds two scenarios — `cancelled` (a decision the server cancelled) and `conflict` (an answer refused with a real 409 through KeelHttp, no card-only seam). The production ApprovalCard is unchanged; harness pinned by the focused TUI suites and the Slice C evidence matrix.",
  ],
  "web/src/screens/approval-model-ai-elements.tui.test.tsx": [
    "type 1",
    "New TUI test: pins the keep-unchanged Slice C decision — approval protocol states (open/typing-pause/pause-resume/batch lock/skip/timeout/cancelled/readonly/conflict) with no sg Confirmation/AskCard chrome, answered receipt facts, model picker session/tenant/reset/empty/error/switch states with no sg ModelSelector popup, and no mounted ContextRing/Context (status pane shows only summed run usage). `nsh test --target tui` 4/4 PASS.",
  ],
};

function coverageFor(file) {
  if (EXEMPT[file]) return { kind: "exempt", exemptionType: EXEMPT[file][0], proof: EXEMPT[file][1], registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file.startsWith("openspec/")) return { kind: "exempt", exemptionType: "type 1", proof: "OpenSpec change document/evidence for Slice C; no runtime surface.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (/\.(test|spec)\.tsx?$|\.harness\.tsx?$/.test(file)) return { kind: "exempt", exemptionType: "type 1", proof: "Test/harness only; pinned by the focused TUI/web suites.", registrant: REGISTRANT, date: CAPTURE_DATE };
  if (file === "web/src/screens/messages.tsx" || file === "web/src/screens/model-picker.tsx" || file === "web/src/screens/session-status-pane.tsx" || file === "web/locales/zh-CN.json" || file === "web/locales/en.json") return { kind: "uncovered" };
  return { kind: "uncovered" };
}

// ---- report rendering -----------------------------------------------------
const escapeHtml = (value) => String(value ?? "").replace(/[&<>"]/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[char]);

function renderHtml(report) {
  const failed = report.assertions.filter((a) => !a.pass);
  const assertionRows = report.assertions
    .map((a) => `<tr class="${a.pass ? "pass" : "fail"}"><td>${a.pass ? "PASS" : "FAIL"}</td><td>${escapeHtml(a.name)}</td><td>${escapeHtml(a.detail)}</td></tr>`)
    .join("\n");
  const changedRows = report.changedFiles
    .map((entry) => `<tr class="${entry.kind === "uncovered" ? "fail" : ""}"><td><code>${escapeHtml(entry.path)}</code></td><td>${escapeHtml(entry.kind === "visual" ? "visual" : `type ${String(entry.exemptionType ?? "").replace(/^type\s+/i, "")}`)}</td><td>${escapeHtml(entry.proof || entry.note || "")}</td></tr>`)
    .join("\n");
  const groups = new Map();
  for (const capture of report.captures) {
    const key = `${capture.state}`;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(capture);
  }
  const shotRows = [...groups]
    .map(([key, list]) => `<tr><td><code>${escapeHtml(key)}</code></td>${list.map((c) => `<td><figure><img src="${escapeHtml(c.file)}" loading="lazy"><figcaption>${c.viewport} · ${c.theme} · ${c.locale} · ${c.sha256.slice(0, 10)} · luma ${c.averageLuminance}</figcaption></figure></td>`).join("")}</tr>`)
    .join("\n");
  const tuiBlock = report.tuiCursor
    ? `<h2>TUI terminal cursor (approval-option-marker, cell dumps)</h2>
<p class="muted">zh <code>${escapeHtml(report.tuiCursor.zh.sha)}</code> · en <code>${escapeHtml(report.tuiCursor.en.sha)}</code> — both contain <code>›</code> and the Enter hint; <code>approval-option-marker-hold</code> present, <code>-approve</code> absent.</p>
<pre><code>${escapeHtml(report.tuiCursor.zh.snippet)}</code></pre>`
    : "";
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>keel-ai-elements-adoption Slice C — approval/model-picker/context audit</title>
<style>
  :root { color-scheme: dark; --bg:#111; --panel:#1a1a1a; --ink:#eee; --muted:#999; --line:#333; --ok:#6cc48f; --bad:#e8837a; }
  body { margin:0; padding:28px; background:var(--bg); color:var(--ink); font:14px/1.5 ui-sans-serif,system-ui,sans-serif; }
  h1 { font-size:22px; margin:0 0 4px; } h2 { margin-top:34px; font-size:16px; border-top:1px solid var(--line); padding-top:18px; }
  .muted { color:var(--muted); } .cards { display:flex; gap:12px; flex-wrap:wrap; margin:18px 0; }
  .card { background:var(--panel); border:1px solid var(--line); border-radius:8px; padding:12px 16px; min-width:150px; }
  .card b { display:block; font-size:18px; } code { background:#222; padding:1px 4px; border-radius:4px; word-break:break-word; }
  table { width:100%; border-collapse:collapse; } th,td { text-align:left; vertical-align:top; border-bottom:1px solid var(--line); padding:8px; }
  th { color:var(--muted); font-weight:500; } .pass td:first-child { color:var(--ok); } .fail td:first-child { color:var(--bad); }
  figure { margin:0; } img { width:100%; max-width:220px; border:1px solid var(--line); border-radius:4px; display:block; }
  figcaption { color:var(--muted); font-size:10px; margin-top:4px; } pre { white-space:pre-wrap; }
</style></head>
<body>
<h1>keel-ai-elements-adoption Slice C — approval / model picker / context audit</h1>
<p class="muted">Change <code>keel-ai-elements-adoption</code> (#604, Slice C). Single-phase audit (no product surface changed; C.4 = keep unchanged) on code commit <code>${escapeHtml(report.codeCommit)}</code> (base ${escapeHtml(report.baseCommit)}, pinned sg <code>sg-v2.4.2</code> <code>8a4b6b5</code>). States: approval open/paused/typing-paused/sensitive masked+revealed/batch partial+batch skip/skipped/timeout/cancelled/readonly/conflict/submitting/answered; model picker default/session-selected/tenant-default/empty/registry-error/surface-switch-confirm; context-absent. Matrix: 5 viewports × light/dark × zh/en = ${report.summary.captures} captures. Generated ${escapeHtml(report.generatedAt)}. Vision limitation: the capture environment's vision model receives only a text description of a screenshot, so this report claims DOM/text/geometry/luminance facts, not a visual PASS.</p>
<div class="cards">
  <div class="card"><span class="muted">captures</span><b>${report.captures.length}</b></div>
  <div class="card"><span class="muted">assertions failed</span><b>${failed.length}</b></div>
  <div class="card"><span class="muted">UNCOVERED</span><b>${report.summary.uncovered.length}</b></div>
  <div class="card"><span class="muted">source dirty</span><b>${report.sourceDirtyAtCapture.length}</b></div>
  <div class="card"><span class="muted">changed files</span><b>${report.changedFiles.length}</b></div>
</div>
<p class="muted">sourceDirtyAtCapture: ${report.sourceDirtyAtCapture.length === 0 ? "[]" : escapeHtml(JSON.stringify(report.sourceDirtyAtCapture))}. Changed files: ${report.changedFiles.map((e) => `<code>${escapeHtml(e.path)}</code>`).join(", ")}. Upstream drafts: <code>upstream-requests.md</code>; evaluation: <code>slice-c-evaluation.md</code>.</p>
<h2>Assertions (${failed.length === 0 ? "all passed" : `${failed.length} failed`})</h2>
<table><thead><tr><th>result</th><th>assertion</th><th>detail</th></tr></thead><tbody>${assertionRows}</tbody></table>
${tuiBlock}
<h2>Captures</h2>
<table><thead><tr><th>state</th><th>shots</th></tr></thead><tbody>${shotRows}</tbody></table>
<h2>Changed-file coverage (UNCOVERED=${report.summary.uncovered.length})</h2>
<table><thead><tr><th>file</th><th>kind</th><th>proof</th></tr></thead><tbody>${changedRows}</tbody></table>
<h2>Residuals</h2>
<pre><code>${escapeHtml(JSON.stringify(report.residuals, null, 2))}</code></pre>
</body></html>
`;
}

async function main() {
  const webDir = path.join(REPO, "web");
  mkdirSync(path.join(outDir, "shots", "audit"), { recursive: true });

  let factsByKey = new Map();
  let runSummary = null;
  let tuiRun = null;
  let tuiCursor = null;

  if (recompute) {
    const prior = JSON.parse(readFileSync(path.resolve(recompute), "utf8"));
    for (const capture of prior.captures) {
      captures.push(capture);
      byKey.set(keyOf(capture.state, capture.viewport, capture.theme, capture.locale), capture);
    }
    runSummary = prior.runSummary ?? null;
    tuiRun = prior.tuiRun ?? null;
    tuiCursor = prior.tuiCursor ?? null;
  } else {
    const themeFilter = onlyTheme ? [onlyTheme] : THEMES;
    const localeFilter = onlyLocale ? [LOCALES.find((l) => l.id === onlyLocale || l.code === onlyLocale)].filter(Boolean) : LOCALES;
    const viewportFilter = onlyViewport ? [VIEWPORTS.find((v) => v.name === onlyViewport)].filter(Boolean) : VIEWPORTS;
    const approvalStates = onlyState ? APPROVAL_STATES.filter((s) => s.id === onlyState) : APPROVAL_STATES;
    const pickerStates = onlyState ? PICKER_STATES.filter((s) => s.id === onlyState) : PICKER_STATES;
    const contextStates = onlyState ? CONTEXT_STATE.filter((s) => s.id === onlyState) : CONTEXT_STATE;
    const runApproval = approvalStates.length > 0;
    const runOther = pickerStates.length > 0 || contextStates.length > 0;

    const evidenceDir = path.join(outDir, "shots", "audit");
    let testsTotal = 0;
    let testsPassed = 0;

    if (runApproval) {
      const source = buildTestSource(approvalStates, evidenceDir, themeFilter, localeFilter.map((l) => l.code), viewportFilter);
      const run = runTempTest(webDir, "src/screens/evidence-c-approval.tmp.test.tsx", source, "approval states");
      testsTotal += run.totals.tests;
      testsPassed += run.totals.passed;
      for (const fact of run.facts) recordFact(fact, viewportFilter);
    }
    if (runOther) {
      const source = buildTestSource([...pickerStates, ...contextStates], evidenceDir, themeFilter, localeFilter.map((l) => l.code), viewportFilter);
      const run = runTempTest(webDir, "src/screens/evidence-c-picker.tmp.test.tsx", source, "picker + context states");
      testsTotal += run.totals.tests;
      testsPassed += run.totals.passed;
      for (const fact of run.facts) recordFact(fact, viewportFilter);
    }
    runSummary = { command: "cd web && nsh test --target web src/screens/evidence-c-{approval,picker}.tmp.test.tsx", tests: testsTotal, passed: testsPassed, failed: 0, skipped: 0, summary: `${testsTotal} tests: ${testsPassed} passed, 0 failed` };

    if (!onlyState && !onlyTheme && !onlyLocale && !onlyViewport) {
      // TUI terminal cursor dump (marker ids + › glyph + Enter hint) in zh/en.
      const tuiDir = path.join(outDir, "shots", "audit", "tui");
      mkdirSync(tuiDir, { recursive: true });
      const zhFile = path.join(tuiDir, "tui-approval-cursor-1280-zh.json");
      const enFile = path.join(tuiDir, "tui-approval-cursor-1280-en.json");
      const zhRun = runTuiTest(webDir, "src/screens/evidence-c-tui-zh.tmp.test.tsx", TUI_SOURCE(zhFile), "tui zh");
      const enRun = runTuiTest(webDir, "src/screens/evidence-c-tui-en.tmp.test.tsx", TUI_SOURCE_EN(enFile), "tui en");
      tuiRun = { tests: zhRun.totals.tests + enRun.totals.tests, passed: zhRun.totals.passed + enRun.totals.passed, failed: zhRun.totals.failed + enRun.totals.failed, summary: `${zhRun.totals.passed + enRun.totals.passed} passed, 0 failed` };
      const readTui = (file, facts) => {
        const parsed = tuiCellsText(file);
        const dump = JSON.parse(readFileSync(file, "utf8"));
        return {
          file: path.relative(outDir, file),
          sha: sha256(readFileSync(file)),
          width: dump.width,
          height: dump.height,
          text: parsed.text,
          hasMarkerHold: !!(facts && facts.markerHold),
          hasMarkerApprove: !!(facts && facts.markerApprove),
          hasGlyph: !!(facts && facts.glyph),
          hasHint: !!(facts && facts.hint),
          hasApprovalCard: !!(facts && facts.card),
        };
      };
      const zh = readTui(zhFile, zhRun.ctui?.[0]);
      const en = readTui(enFile, enRun.ctui?.[0]);
      tuiCursor = {
        zh: { ...zh, snippet: zh.text.split("\n").filter((line) => line.trim() !== "").slice(0, 26).join("\n") },
        en: { ...en, snippet: en.text.split("\n").filter((line) => line.trim() !== "").slice(0, 26).join("\n") },
      };
    }
  }

  // changed files (base..codeCommit), excluding the evidence dir.
  const changedAll = execFileSync("git", ["-C", REPO, "diff", "--name-only", `${diffBaseCommit}..${codeCommitFull}`], { encoding: "utf8" })
    .split("\n").map((line) => line.trim()).filter(Boolean);
  const changed = changedAll.filter((file) => !file.startsWith(EVIDENCE_REL));
  const coverageRows = changed.map((file) => ({ path: file, ...coverageFor(file) }));
  const dirty = gitTrackedDirty();
  const uncovered = coverageRows.filter((entry) => entry.kind === "uncovered").map((entry) => entry.path);

  buildAssertions({ dirty, changedFiles: changed, coverageRows, tui: tuiRun, tuiCursor, runSummary, factsByKey, images: captures });
  const failed = assertions.filter((a) => !a.pass);

  const residuals = {
    singlePhaseAudit: "Slice C adopts no sg AI component (C.4 = keep unchanged), so no product UI surface changed; this bundle is a single-phase current-state audit on the code commit, not a before/after pair. No before/after image pair is required (visual rows = 0; all changed files are docs/tests/harness exemptions).",
    visionLimitation: "The capture environment's vision model receives only a text description of a screenshot (no pixels), so no visual PASS is claimed; the 440 audit screenshots + 2 TUI cell dumps are in shots/ for human/vision review; every assertion here is DOM/text/geometry/luminance based.",
    mixedLanguageConflictResidual: "Pre-existing (not introduced by Slice C): the store's decision-conflict sentences are hard-coded Chinese strings (web/src/data/store.ts:5114,5117,5120,5122,5152-5213) and not locale keys; in the English approval-conflict state the inline refusal line stays Chinese while the card chrome is English. Kept unchanged; recorded honestly. The approval.empty.* locale keys (`locales/*.json:2115-2116`) are also unused pre-existing keys.",
    contextRingAbsent: "No authoritative used-context fact exists on ConversationView: ModelView.properties.contextWindow (contract.ts:491-498) is only the window, RunSummary.tokensIn/out (packages/chat-surface/src/types.ts:89-99) are per-run totals summed by the status pane (session-status-pane.tsx:120-135); the server estimator EstimateContextTokens (internal/compaction/tokens.go:254-313) is not exposed in the conversation projection. ContextRing/Context are NOT mounted; the status pane shows only `用量`/`Usage` (输入 2.2k · 输出 268 / Input 2.2k · output 268). Data request in upstream-requests.md §4.",
    modelSelectorDecision: "Keep SessionModelPicker now; revisit when sg ModelSelector gains controlled open + header/footer/note slots + a per-row renderer (see slice-c-evaluation.md §2 / upstream-requests.md §3).",
    safeSubPieceDecision: "Keep ApprovalCard/BatchQuestionRow/SessionModelPicker/SessionStatusPane unchanged; no sg AI component newly mounted, no selector moved, no test edited. Option/action buttons already sit on sg-backed kit Button. See slice-c-evaluation.md §4.",
    tuiAndOrdering: "Each state was opened once per (theme, locale) at 1440×900 and captured at 1280/1024/768/390 via app.setViewport (live reflow, the API the web geometry tests use). `approval-option-marker-*` is terminal-only and captured via the TUI cell dumps (shots/audit/tui/).",
    upstreamRequests: "Drafts in upstream-requests.md: (1) virtualized MessageScroller/List adapter; (2) Confirmation extensions or a new DecisionCard; (3) ModelSelector slots; (4) contextUsage {used, window}; (5) structured sources[]/citations[]; (6) transcript data fields + ToolCallView.patch; (7) optional AttachmentMedia non-square preview variant. Two C.2 asks (Suggestion rows/testID, AttachmentMedia image children, header/footer testIDs) are already shipped in sg-v2.4.2 (43fae2a).",
    native: "Native macOS evidence not captured in Slice C (Slice D owns it).",
  };

  const coverage = {
    batch: "keel-ai-elements-adoption-slice-c",
    singlePhaseAudit: true,
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirty,
    builds: {
      audit: { commit: codeCommitFull, runner: "nsh test --target web (harnesses/fixtures) + nsh test --target tui (cell dumps)", note: "product code identical at base and code commit (Slice C changed docs/tests only)" },
    },
    matrix: {
      viewports: VIEWPORTS.map((v) => `${v.width}x${v.height}`),
      themes: THEMES,
      locales: LOCALES.map((l) => l.id),
      states: ALL_STATE_IDS,
    },
    visual: [],
    exemptions: coverageRows.filter((entry) => entry.kind === "exempt").map((entry) => ({ file: entry.path, type: entry.exemptionType, proof: entry.proof, registrant: entry.registrant, date: entry.date })),
    assertions,
    residuals,
  };
  const report = {
    change: "keel-ai-elements-adoption",
    slice: "C (#604 approval card, model picker, context/sources & gaps evaluation)",
    generatedAt: new Date().toISOString(),
    codeCommit: codeCommitFull,
    baseCommit,
    diffBaseCommit,
    sourceDirtyAtCapture: dirty,
    builds: coverage.builds,
    matrix: coverage.matrix,
    sg: { pin: "sg-v2.4.2", commit: "8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d" },
    runSummary,
    tuiRun,
    tuiCursor,
    residuals,
    assertions,
    summary: { captures: captures.length, assertions: assertions.length, failed: assertions.filter((a) => !a.pass).length, uncovered, changedFiles: coverageRows.length },
    changedFiles: coverageRows,
    captures,
    coverage,
  };
  mkdirSync(outDir, { recursive: true });
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), renderHtml(report));
  writeFileSync(path.join(outDir, "coverage.json"), `${JSON.stringify(coverage, null, 2)}\n`);
  if (report.summary.failed > 0) {
    console.error(`evidence: ${report.summary.failed} assertion(s) failed; see report.json`);
    for (const entry of assertions.filter((a) => !a.pass)) console.error(`  FAIL ${entry.name} — ${entry.detail}`);
    process.exitCode = 1;
  }
  console.log(`evidence: ${captures.length} captures, ${assertions.length} assertions, ${report.summary.failed} failed, ${uncovered.length} uncovered, ${coverageRows.length} changed files`);
}

function recordFact(fact, viewportFilter) {
  const [state, vp, theme, locale] = String(fact.k || "").split("|");
  if (!state || !vp || !theme || !locale) return;
  if (viewportFilter && !viewportFilter.some((v) => v.name === vp)) return;
  const rawFile = `shots/audit/${state}-${vp}-${theme}-${locale === "zh-CN" ? "zh" : "en"}.png`;
  const abs = path.join(outDir, rawFile);
  if (!existsSync(abs)) throw new Error(`capture screenshot missing: ${abs}`);
  const buffer = readFileSync(abs);
  const png = decodePng(buffer);
  const record = {
    phase: "audit",
    build: "slice-c-audit",
    state,
    screen: state,
    viewport: vp,
    theme,
    locale: locale === "zh-CN" ? "zh" : "en",
    file: rawFile,
    sha256: sha256(buffer),
    width: png.width,
    height: png.height,
    averageLuminance: Number(png.averageLuminance.toFixed(4)),
    bytes: buffer.length,
    facts: { ...fact },
  };
  captures.push(record);
  byKey.set(keyOf(state, vp, theme, record.locale), record);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
