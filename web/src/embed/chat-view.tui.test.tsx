// TUI verification for the embeddable chat view — change
// keel-embeddable-chat-view.
//
// The harness (`chat-view.harness.tsx`) mounts `KeelHarnessChatView` on the
// app's fixture transport with a scripted identity transport for the
// collaboration reads. The matrix:
//
//   captain        no collaboration rail / team entry, main conversation only
//   collaboration  member task cards + subagent records, session navigation
//   team-only      subagents hidden, team cards still drawn
//   nav-ignored    a board entry with no sink: the press is a no-op
//   nav-custom     a board entry with a sink: one intent, no self-navigation
//   approval       the option press emits onDecision/onApproval and answers
//   approval-ro    read-only: no composer, options locked, no event
//   mention        onMention/onSend fire and a handled send never hits the store
//   composer-*     send/stop/whole-composer switches
import { expect, open, test } from "nsh/test";

const harness = (scenario: string, width = 1440) =>
  open("./chat-view.harness.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, scenario } },
  });

const screenOf = (view: { texts: () => string[] }) => view.texts().join("\n");

test("TUI: captain-only——只画主 Bot 对话，协作面与团队入口都不出现", async () => {
  const app = await harness("captain");
  await app.waitFor("text:/本周发布准备已基本就绪/");
  expect(app.shows("id:keel-chat-view")).toBe(true);
  expect(app.shows("id:chat-view-collaboration")).toBe(false);
  expect(app.shows("id:chat-view-nav")).toBe(false);
  expect(screenOf(app)).not.toContain("归档查询");
  expect(screenOf(app)).toContain("session:demo-chat");
});

test("TUI: collaboration——成员任务卡与子代理记录可见，选中只发导航事件", async () => {
  const app = await harness("collaboration");
  await app.waitFor("id:chat-view-collaboration");
  expect(app.shows("id:chat-collab-task-task-archive")).toBe(true);
  expect(app.shows("id:chat-collab-task-task-terms")).toBe(true);
  expect(app.shows("id:chat-collab-subagent-demo-member-archive")).toBe(true);
  expect(screenOf(app)).toContain("归档查询");
  expect(screenOf(app)).toContain("条款核对");
  expect(screenOf(app)).toContain("子代理");
  // The captain conversation is still the main column.
  expect(screenOf(app)).toContain("本周发布准备已基本就绪");

  await app.press("id:chat-collab-task-task-archive");
  await app.waitFor("text:nav:session:demo-member-archive");
  await app.press("id:chat-collab-subagent-demo-member-terms");
  await app.waitFor("text:nav:session:demo-member-terms");
});

test("TUI: team-only——隐藏子代理后团队卡仍在，子代理行不画", async () => {
  const app = await harness("team-only");
  await app.waitFor("id:chat-view-collaboration");
  expect(app.shows("id:chat-collab-task-task-archive")).toBe(true);
  expect(app.shows("id:chat-collab-subagent-demo-member-archive")).toBe(false);
  const screen = screenOf(app);
  expect(screen).toContain("归档查询");
  expect(screen).not.toContain("知识库");
  expect(screen).not.toContain("分叉不计");
});

test("TUI: navigation 无宿主 sink——按键是 no-op，路由与对话不变", async () => {
  const app = await harness("nav-ignored");
  await app.waitFor("id:chat-view-nav");
  await app.press("id:chat-view-nav-board");
  // No event row, no Keel route change, and the chat is still on screen.
  expect(screenOf(app)).not.toContain("nav:board");
  expect(screenOf(app)).toContain("route:workspace");
  expect(screenOf(app)).toContain("本周发布准备已基本就绪");
});

test("TUI: navigation 自定义 sink——只发一个 intent，视图自己不导航", async () => {
  const app = await harness("nav-custom");
  await app.waitFor("id:chat-view-nav");
  await app.press("id:chat-view-nav-board");
  await app.waitFor("text:nav:board:");
  expect(screenOf(app)).toContain("route:workspace");
  expect(screenOf(app)).toContain("本周发布准备已基本就绪");
});

test("TUI: 审批事件——onDecision/onApproval 收到选项，未接管时仍由 Keel 作答", async () => {
  const app = await harness("approval");
  await app.waitFor("text:需要你的确认");
  await app.press("text:批准发布");
  await app.waitFor("text:decision:dec-release:approve");
  await app.waitFor("text:approval:dec-release:approve");
  await app.waitFor("text:/已确认/");
});

test("TUI: readOnly——没有 composer，审批选项锁定且不发事件", async () => {
  const app = await harness("approval-ro");
  await app.waitFor("text:需要你的确认");
  expect(app.shows("id:composer-input")).toBe(false);
  expect(app.shows("id:composer-dock")).toBe(false);
  // The option is rendered but disabled: pressing it is refused by the host,
  // and the component emits no answer event of its own.
  expect(screenOf(app)).not.toContain("decision:");
  expect(screenOf(app)).not.toContain("approval:");
  // The history and the question stay readable.
  expect(screenOf(app)).toContain("发布包已构建并签名");
});

test("TUI: composer 开关——send 隐藏 / stop 隐藏 / 整体关闭", async () => {
  const nosend = await harness("composer-nosend");
  await nosend.waitFor("id:composer-input");
  expect(nosend.shows("id:composer-send")).toBe(false);

  const nostop = await harness("composer-nostop");
  await nostop.waitFor("id:composer-input");
  expect(nostop.shows("id:composer-stop")).toBe(false);

  const off = await harness("composer-off");
  await off.waitFor("id:keel-chat-view");
  expect(off.shows("id:composer-input")).toBe(false);
  expect(off.shows("id:composer-dock")).toBe(false);
});

test("TUI: composer 核心动作有可见文字——附件与发送不是 icon-only", async () => {
  const app = await harness("captain");
  await app.waitFor("id:composer-send");
  const screen = screenOf(app);
  expect(screen).toContain("添加附件");
  expect(screen).toContain("发送");
});

test("TUI: onMention/onSend——宿主接管的发送不写存储", async () => {
  const app = await harness("mention");
  await app.waitFor("id:composer-input");
  await app.type("id:composer-input", "@alice 看一下发布清单");
  await app.press("label:发送");
  await app.waitFor("text:mention:alice");
  await app.waitFor("text:send:queue:@alice 看一下发布清单");
  // A handled send clears the draft but does not start a Keel run: the
  // fixture's canned reply never arrives.
  expect(screenOf(app)).not.toContain("已检查当前工作区");
});

test("TUI: readOnly 隐藏 composer，但失败原因仍可读", async () => {
  const app = await harness("readonly-error");
  await app.waitFor("text:这次运行失败了");
  expect(app.shows("id:composer-input")).toBe(false);
  expect(app.shows("id:composer-dock")).toBe(false);
  // The banners get their own dock instead of disappearing with the input.
  expect(app.shows("id:conversation-banners")).toBe(true);
  // The harness's own event log carries the raw event (`error:turn:…`); the
  // product surface must not.
  const productTexts = () =>
    app.texts().filter((text) => !/^(?:route|session|error):/.test(text));
  const screen = productTexts().join("\n");
  expect(screen).toContain("模型服务限流，约 30 秒后可重试。");
  expect(screen).not.toContain("upstream 429");
  expect(screen).toContain("生成发布说明");
  // The provider's own words stay one press away, in the single 详情 fold.
  await app.press("label:回合失败 >> id:turn-error-detail");
  await app.waitFor("id:turn-error-detail-text");
  expect(productTexts().filter((text) => text.includes("upstream 429")).length).toBe(1);
});

test("TUI: slots.collaboration——窄视图也渲染，且不受 visibility.team/subagents 门控", async () => {
  const app = await harness("collab-slot", 390);
  await app.waitFor("id:host-collab-slot");
  expect(app.shows("id:host-collab-slot")).toBe(true);
  // The built-in rail (and its 720px width gate) is replaced, not duplicated.
  expect(app.shows("id:chat-view-collaboration")).toBe(false);
  expect(screenOf(app)).toContain("宿主协作面板");
});


// Change keel-session-freeze: the server's freeze projection is what removes
// the composer and locks the surface. `readOnly` (a HOST prop) is untouched
// here: a host that never asked for read-only must still see the lock, and the
// two states must not diverge.
test("TUI: 服务端冻结——宿主未设 readOnly 时 composer 仍消失，锁横幅带 actor 与原因", async () => {
  const app = await harness("frozen");
  await app.waitFor("text:/帮我总结一下这周的发布准备情况/");
  await app.waitFor("id:session-frozen-banner");
  expect(app.shows("id:composer-input")).toBe(false);
  expect(app.shows("id:composer-dock")).toBe(false);
  // The history stays readable and the transcript scrolls.
  expect(app.shows("id:conversation-list")).toBe(true);
  expect(screenOf(app)).toContain("安全管理员 · 移交安全评审");
  // The lock replaced the composer dock, not the whole conversation.
  expect(app.shows("id:frozen-composer-dock")).toBe(true);
});

test("TUI: 服务端冻结 + 待答审批——审批卡仍在但不可作答，事件不发出", async () => {
  const app = await harness("frozen-approval");
  await app.waitFor("text:需要你的确认");
  await app.waitFor("id:session-frozen-banner");
  expect(app.shows("id:composer-input")).toBe(false);
  expect(screenOf(app)).not.toContain("decision:");
  expect(screenOf(app)).not.toContain("approval:");
  // The frozen transcript stays readable behind the lock.
  expect(screenOf(app)).toContain("发布包已构建并签名");
});
