// Transcript rows pinned to the Solid Glass AI Elements (issue #604 / change
// keel-ai-elements-adoption, Slice A). The whole app on the fixture transport:
// the user row is sg Message/MessageContent + BubbleGroup/Bubble/BubbleContent,
// the assistant row is sg Message/MessageAvatar/MessageContent + MessageHeader,
// the action line is sg MessageFooter, the reasoning row is sg Reasoning, the
// tool rows are sg Tool and the group/family folds are sg Trace.
//
// The selectors kept from the pre-migration host live on the sg roots or the
// call-site layout wrapper (`msg-*`, `bubble-*`, `actions-*`, `reasoning-*`,
// `activity-group-*` on the sg Trace trigger, `tool-<id>` on the sg Tool
// trigger, `tool-family-*` on the sg Trace trigger). sg puts `testID` on the
// disclosure line, so tests press by the line's accessible label.
import { expect, open, test } from "nsh/test";

const openApp = async () => {
  const app = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1200,
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  return app;
};

test("TUI: 对话行使用 sg Message/Bubble 结构并保留可寻址的 testID", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 并行工具检查");
  await app.press("label:打开会话 并行工具检查");
  await app.waitFor("text:/api 与 worker 正常/");

  // The user's words sit in the BubbleContent root, inside the sg Message row
  // and MessageContent column (testIDs on the sg roots; MessageContent carries
  // one natively, MessageAvatar is the speaker's face).
  expect(app.shows("id:msg-user-seed-tools-1")).toBe(true);
  expect(app.shows("id:bubble-user-seed-tools-1")).toBe(true);
  expect(app.shows("id:actions-user-seed-tools-1")).toBe(true);
  expect(app.shows("text:检查 api、worker、web 三个服务的健康状态。")).toBe(true);

  // The assistant column: Message row + MessageContent + MessageHeader detail
  // (`#1` ordinal) and the MessageFooter action line for the turn.
  expect(app.shows("id:msg-assistant-t_1")).toBe(true);
  expect(app.shows("id:msg-assistant-content-t_1")).toBe(true);
  expect(app.shows("id:actions-t_1")).toBe(true);
  expect(app.texts()).toContain("Keel");
  expect(app.texts()).toContain("#1");

  // Reasoning is the sg Reasoning disclosure: its accessible name is Keel's
  // localized `conversation.thinking.a11y`, folded at rest, and a press on the
  // line reveals the body inside sg's left-border body.
  const reasoning = app.accessibility("label:思考过程");
  expect(reasoning?.role).toBe("button");
  expect(reasoning?.expanded).toBe(false);
  expect(app.shows("text:/三个检查彼此独立/")).toBe(false);
  await app.press("label:思考过程");
  await app.waitFor("text:/三个检查彼此独立/");
  expect(app.accessibility("label:思考过程")?.expanded).toBe(true);
  await app.press("label:思考过程");
  await app.waitFor("text:/三个检查彼此独立/", { state: "gone" });

  // The tool group starts collapsed (pinned default) and its fold is the sg
  // Trace trigger: the old `activity-group-<segment>` id moved onto it.
  expect(app.shows("id:activity-group-t_1:s0")).toBe(true);
  expect(app.shows("text:/3 个工具，1 个失败/")).toBe(true);
  expect(app.shows("text:探索")).toBe(false);

  await app.press("label:工具调用组");
  await app.waitFor("label:工具家族 探索");
  expect(app.shows("id:tool-family-t_1:s0-explore")).toBe(true);
  // sg Trace puts the status mark on the trigger line; the family count stays
  // the description.
  expect(app.texts()).toContain("3 个 · 1 个失败");

  await app.press("label:工具家族 探索");
  await app.waitFor("id:tool-call-api");
  expect(app.shows("id:tool-call-worker")).toBe(true);
  expect(app.shows("id:tool-call-web")).toBe(true);
  // Tool rows are sg Tool triggers: title = call name, description = args +
  // duration, status word localized (no English default).
  expect(app.texts()).toContain("service=api · timeoutMs=2000 · 320ms");
  expect(app.texts()).toContain("完成");
  expect(app.texts()).toContain("失败");
  expect(app.texts()).not.toContain("Done");
  expect(app.texts()).not.toContain("Failed");
});

test("TUI: sg Tool 展开显示本地化参数/结果与复制，结果以 CodeBlock 呈现", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 并行工具检查");
  await app.press("label:打开会话 并行工具检查");
  await app.waitFor("text:/api 与 worker 正常/");
  await app.press("label:工具调用组");
  await app.press("label:工具家族 探索");
  await app.waitFor("id:tool-call-api");

  // Collapsed: neither the input nor the output block is mounted.
  expect(app.shows("text:参数")).toBe(false);
  await app.press("label:工具 health.check >> nth=0");
  await app.waitFor("text:参数");
  expect(app.texts()).toContain("结果");
  expect(app.texts()).toContain("status=ok version=0.1.0 p95=42ms");
  // The sg CodeBlock copy buttons carry the localized label, not sg's English
  // default. The press order is the document order: the user message's copy,
  // then the first call's input block (arguments), then its output block.
  const copyLabels = (() => {
    const out: string[] = [];
    const walk = (node: { role?: string | null; label?: string | null; children: unknown[] }) => {
      if (node.role === "button" && node.label === "复制") out.push(node.label);
      for (const child of node.children as typeof node[]) walk(child);
    };
    const root = app.accessibility();
    if (root) walk(root);
    return out.length;
  })();
  expect(copyLabels).toBeGreaterThanOrEqual(3);
  await app.press("label:复制 >> nth=2");
  await app.waitFor("text:已复制");
  expect(app.clipboard()).toBe("status=ok version=0.1.0 p95=42ms");
});

test("TUI: 已结算回合的 MessageFooter 复制回答携带整段助手文本", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 发布准备周报");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("text:/本周发布准备已基本就绪/");
  await app.press("label:复制回答");
  await app.waitFor("text:已复制");
  expect(app.clipboard()).toContain("本周发布准备已基本就绪");
  expect(app.clipboard()).toContain("建议今天完成截图与说明");
});

test("TUI: 压缩分隔条使用 sg Marker 并保留既有文案", async () => {
  const app = await openApp();
  await app.press("id:session-row-demo-compact-only");
  await app.waitFor("text:/上下文已压缩/");
  expect(app.texts()).toContain("上一轮 68 条消息已压缩：只剩摘要，没有可重问的输入。");
});
