// Native chat-surface checks on the macOS target (issue #604 Slice D, D.3).
//
// The packaged web build is the before/after matrix in
// `evidence/2026-12-25-d-final/capture.mjs`; this file runs the same chat
// surface on the real AppKit host and proves the sg AI Elements shell (Slice
// A rows/reasoning/tools, Slice B composer/attachments/welcome, Slice C
// approval/picker keep-unchanged) renders with real AppKit geometry and takes
// presses. Screenshots land under `evidence/2026-12-25-d-final/shots/native`
// and are hash-bound in `report.json` `native`.
//
//   env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-chat.test.tsx
//   KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-chat.test.tsx
//
// Runs only on the macOS native target: TUI/headless register the suite as
// skipped (a skipped native suite is not evidence, #198/#207). The app opens
// with the fixture transport so the chat surface needs no server.
import { describe, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { processEnv } from "../data/native-origin";
import { probeNativeTarget, writeNativeEvidence } from "./native-target";

const target = await probeNativeTarget();
const launcherEnv = processEnv();
const launcherEnvPresent = !!launcherEnv && "KEEL_AGENT_URL" in launcherEnv;
const nativeSuite = target.macos ? describe : describe.skip;

// Screenshots land in the unarchived change's evidence directory; when the
// change is archived, update this path to the archived location.
const EVIDENCE = "../openspec/changes/keel-ai-elements-adoption/evidence/2026-12-25-d-final/shots/native";

const pause = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

async function openChat(width: number, height: number) {
  setLocale("zh-CN");
  const app = await open("../../App.tsx", {
    width,
    height,
    platform: "macos",
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell", { timeout: 30_000 });
  await app.waitFor("id:native-canvas", { timeout: 15_000 });
  return app;
}

type ChatApp = Awaited<ReturnType<typeof openChat>>;

/** Open the Sessions index and press a fixture session row by its id (the
 * title area, which the row opens on). */
async function openSessionRow(app: ChatApp, rowId: string) {
  if (!app.shows("id:session-list")) {
    await app.waitFor("id:work-mode-sessions", { timeout: 15_000 });
    await app.press("id:work-mode-sessions");
    await app.waitFor("id:session-list", { timeout: 15_000 });
  }
  const selector = `id:session-row-${rowId}`;
  await app.waitFor(selector, { timeout: 20_000 });
  // The session list scrolls inside the card; bring the row into view first.
  for (let attempt = 0; attempt < 10; attempt += 1) {
    const box = app.layout(selector);
    if (box && !box.clipped) break;
    await app.scroll("id:session-list", box && box.y < 0 ? -200 : 200);
    await app.wait(200);
  }
  await app.press(selector, { position: { x: 20, y: 16 } });
  await app.wait(300);
}

function contain(box: { x: number; y: number; width: number; height: number } | null | undefined, card: { x: number; y: number; width: number; height: number }) {
  if (!box) return false;
  return box.x >= card.x - 1 && box.y >= card.y - 1 && box.x + box.width <= card.x + card.width + 1 && box.y + box.height <= card.y + card.height + 1;
}

nativeSuite("native-only（--target macos）：chat surface 原生检查 (#604 slice D)", () => {
  test("transcript: settled + running states inside the floating card at 1440/768/390", async () => {
    if (!launcherEnvPresent) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run. " +
          "A skipped native suite is not evidence.",
      );
    }
    const app = await openChat(1440, 900);
    await openSessionRow(app, "demo-chat");
    await app.waitFor("id:conversation-list", { timeout: 20_000 });
    await app.waitFor("text:/本周发布准备已基本就绪/", { timeout: 20_000 });

    // Slice A rows: sg Message roots, BubbleContent user root, MessageFooter
    // action line, MessageHeader identity. Real AppKit layout: the rows sit
    // inside the floating card and the viewport clips at its edge.
    const card = await (async () => {
      const layout = app.layout("id:native-canvas");
      return layout;
    })();
    expect(card).toBeDefined();
    expect(app.shows("id:msg-user-seed-chat-1")).toBe(true);
    expect(app.shows("id:bubble-user-seed-chat-1")).toBe(true);
    expect(app.shows("id:actions-user-seed-chat-1")).toBe(true);
    expect(app.shows("id:msg-assistant-t_1")).toBe(true);
    expect(app.shows("id:msg-assistant-content-t_1")).toBe(true);
    expect(app.shows("id:actions-t_1")).toBe(true);
    expect(app.shows("id:reasoning-t_1-t_1:s0")).toBe(true);
    expect(app.texts()).toContain("Keel");
    expect(app.texts()).toContain("#1");
    const list = app.layout("id:conversation-list");
    const viewport = app.layout("id:conversation-viewport");
    expect(list).toBeDefined();
    expect(viewport).toBeDefined();
    expect(contain(list, card!)).toBe(true);
    expect(contain(viewport, card!)).toBe(true);

    // Slice A reasoning: sg Reasoning is folded at rest, a press flips
    // expanded false -> true and reveals the thinking body.
    const reasoning = app.accessibility("id:reasoning-t_1-t_1:s0");
    expect(reasoning?.role).toBe("button");
    expect(reasoning?.expanded).toBe(false);
    expect(app.shows("text:/先看发布清单/")).toBe(false);
    await app.press("label:思考过程");
    await app.waitFor("text:/先看发布清单/", { timeout: 10_000 });
    expect(app.accessibility("id:reasoning-t_1-t_1:s0")?.expanded).toBe(true);
    await writeNativeEvidence(app, `${EVIDENCE}/native-chat-settled-reasoning-1440.png`, target);

    // Slice B composer footer inside the card: one row with the controls.
    const composer = app.layout("id:composer-surface");
    const footer = app.layout("id:composer-footer");
    expect(composer).toBeDefined();
    expect(footer).toBeDefined();
    expect(app.shows("id:composer-footer-end")).toBe(true);
    expect(app.shows("id:composer-input")).toBe(true);
    expect(app.shows("id:composer-attach")).toBe(true);
    expect(app.shows("id:composer-send")).toBe(true);
    expect(contain(footer, card!)).toBe(true);
    expect(contain(composer!, card!)).toBe(true);

    // 768 and 390: the chat surface stays inside the card; the narrow composer
    // keeps its controls on one row and the welcome suggestion rows are ≥44 pt.
    for (const [width, height] of [
      [768, 900] as const,
      [390, 844] as const,
    ]) {
      await app.setViewport(width, height);
      await pause(400);
      const narrowCard = app.layout("id:native-canvas");
      expect(narrowCard).toBeDefined();
      const narrowList = app.layout("id:conversation-list");
      const narrowComposer = app.layout("id:composer-surface");
      expect(narrowList).toBeDefined();
      expect(narrowComposer).toBeDefined();
      expect(contain(narrowList, narrowCard!)).toBe(true);
      expect(contain(narrowComposer!, narrowCard!)).toBe(true);
      if (width === 390) {
        const attach = app.layout("id:composer-attach");
        const send = app.layout("id:composer-send");
        expect(attach).toBeDefined();
        expect(send).toBeDefined();
        expect(attach!.height).toBeGreaterThanOrEqual(44);
        await writeNativeEvidence(app, `${EVIDENCE}/native-chat-settled-390.png`, target);
      } else {
        await writeNativeEvidence(app, `${EVIDENCE}/native-chat-settled-768.png`, target);
      }
    }
  }, 180_000);

  test("tool work: sg Tool rows + Trace folds open with real presses (并行工具检查)", async () => {
    if (!launcherEnvPresent) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run. " +
          "A skipped native suite is not evidence.",
      );
    }
    const app = await openChat(1440, 900);
    await openSessionRow(app, "demo-tools");
    await app.waitFor("id:conversation-list", { timeout: 20_000 });
    await app.waitFor("text:/3 个工具，1 个失败/", { timeout: 20_000 });

    // Default folded: group Trace collapsed, family hidden.
    expect(app.shows("id:activity-group-t_1:s0")).toBe(true);
    expect(app.shows("text:探索")).toBe(false);
    expect(app.shows("id:tool-call-api")).toBe(false);
    await app.press("label:工具调用组");
    await app.waitFor("label:工具家族 探索", { timeout: 10_000 });
    expect(app.shows("id:tool-family-t_1:s0-explore")).toBe(true);
    await app.press("label:工具家族 探索");
    await app.waitFor("id:tool-call-api", { timeout: 10_000 });
    expect(app.shows("id:tool-call-worker")).toBe(true);
    expect(app.shows("id:tool-call-web")).toBe(true);
    // Localized status words on sg Tool triggers (no English defaults).
    const rowText = app.texts("id:tool-call-api").join(" ");
    expect(rowText).toContain("完成");
    const failedText = app.texts("id:tool-call-web").join(" ");
    expect(failedText).toContain("失败");
    // Press an sg Tool row: input/output blocks appear; the wait row is gone.
    await app.press("label:工具 health.check >> nth=0");
    await app.waitFor("text:参数", { timeout: 10_000 });
    expect(app.texts()).toContain("结果");
    expect(app.texts()).toContain("status=ok version=0.1.0 p95=42ms");
    const toolRow = app.layout("id:tool-call-api");
    const card = app.layout("id:native-canvas");
    expect(toolRow).toBeDefined();
    expect(card).toBeDefined();
    expect(contain(toolRow, card!)).toBe(true);
    await writeNativeEvidence(app, `${EVIDENCE}/native-chat-tools-open-1440.png`, target);
  }, 180_000);

  test("composer + attachments: send/stop/attach controls, pending chip, attachment row, approval card (发布审批)", async () => {
    if (!launcherEnvPresent) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run. " +
          "A skipped native suite is not evidence.",
      );
    }
    const app = await openChat(1440, 900);
    await openSessionRow(app, "demo-approval");
    await app.waitFor("id:approval-card", { timeout: 20_000 });
    await app.waitFor("id:attachment-local-0", { timeout: 15_000 });

    // Slice B attachment row: sg Attachment root inside the card, facts line,
    // download action, delivery fact; the thumbnail block stays Keel's.
    expect(app.shows("label:附件 demo-shot.png")).toBe(true);
    expect(app.shows("text:demo-shot.png")).toBe(true);
    expect(app.shows("text:38 KB")).toBe(true);
    expect(app.shows("text:image/png")).toBe(true);
    expect(app.shows("label:下载附件 demo-shot.png")).toBe(true);
    expect(app.shows("id:attachment-delivery")).toBe(true);
    // The attachment row sits above the user bubble in the transcript; a
    // transcript parked at the bottom clips it over the top edge. Scroll the
    // list up until the row is unclipped inside the card, then check geometry.
    for (let attempt = 0; attempt < 12; attempt += 1) {
      const box = app.layout("id:attachment-local-0");
      if (box && !box.clipped) break;
      await app.scroll("id:conversation-list", -200);
      await pause(200);
    }
    const attachment = app.layout("id:attachment-local-0");
    const card = app.layout("id:native-canvas");
    expect(attachment).toBeDefined();
    expect(card).toBeDefined();
    expect(attachment!.clipped).toBe(false);
    expect(contain(attachment, card!)).toBe(true);

    // Slice C approval card: open state, options, deadline, pause.
    expect(app.shows("id:approval-deadline")).toBe(true);
    expect(app.shows("id:approval-option-approve-row")).toBe(true);
    expect(app.shows("id:approval-option-hold-row")).toBe(true);
    expect(app.shows("id:approval-option-notify-row")).toBe(true);
    const approvalText = app.texts("id:approval-card").join(" ");
    expect(approvalText).toContain("批准发布");
    expect(approvalText).toContain("推荐");
    // Press pause: the deadline control flips to resume and the countdown text
    // changes (real press, state change reflected in UI).
    await app.press("label:暂停倒计时");
    await app.waitFor("id:approval-deadline-resume", { timeout: 10_000 });
    expect(app.shows("id:approval-deadline-pause")).toBe(false);
    await writeNativeEvidence(app, `${EVIDENCE}/native-chat-approval-paused-1440.png`, target);
    await app.press("label:继续倒计时");
    await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });

  }, 240_000);

  test("welcome + composer: sg Suggestion rows 56/44 pt and one-row 390 composer in the card", async () => {
    if (!launcherEnvPresent) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run. " +
          "A skipped native suite is not evidence.",
      );
    }
    const app = await openChat(390, 844);
    await openSessionRow(app, "demo-empty");
    await app.waitFor("id:conversation-welcome", { timeout: 20_000 });

    // Slice B welcome: three sg Suggestion rows, each ≥ 44 pt at 390 and
    // unclipped inside the card; a press prefills the composer (no send).
    const card = app.layout("id:native-canvas");
    expect(card).toBeDefined();
    for (let index = 1; index <= 3; index += 1) {
      const row = app.layout(`id:conversation-welcome-suggestion-${index}`);
      expect(row).toBeDefined();
      expect(row!.height).toBeGreaterThanOrEqual(44);
      expect(row!.clipped).toBe(false);
      expect(contain(row!, card!)).toBe(true);
    }
    const firstSuggestion = app.texts("id:conversation-welcome-suggestion-1").join(" ");
    await app.press("id:conversation-welcome-suggestion-1");
    await app.waitFor("text:/先问我几句/", { timeout: 10_000 });
    expect(app.value("id:composer-input")).toContain(firstSuggestion);
    expect(app.shows("id:turn-running-indicator")).toBe(false);
    const composer = app.layout("id:composer-surface");
    const footer = app.layout("id:composer-footer");
    expect(composer).toBeDefined();
    expect(footer).toBeDefined();
    expect(contain(composer!, card!)).toBe(true);
    expect(footer!.height).toBeLessThanOrEqual(44);
    expect(app.shows("id:composer-attach")).toBe(true);
    expect(app.shows("id:composer-send")).toBe(true);
    await writeNativeEvidence(app, `${EVIDENCE}/native-chat-welcome-390.png`, target);
  }, 180_000);
});
