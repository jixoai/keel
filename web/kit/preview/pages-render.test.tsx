// Real page/composite render tests (#478): open the full preview host at the
// web app root (its app directory must include web/assets) and drive one page
// wrapper per scenario through host params.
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

test("page preview: Conversation renders the real transcript, tool rows, approval and composer", async () => {
  const app = await page("Conversation", "default", "wide");
  // Wait for the real list rather than reading whatever frame `open()` left:
  // the TUI target can resolve before the list has mounted.
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  const screen = app.texts().join("\n");
  expect(app.shows("id:preview-page-host")).toBe(true);
  expect(app.shows("id:conversation-panel")).toBe(true);
  expect(app.shows("id:conversation-list")).toBe(true);
  expect(app.shows("id:composer-dock")).toBe(true);
  expect(screen).toContain("发布检查清单");
  expect(screen).toContain("本次灰度发布使用哪个批次比例？");
  expect(screen).toContain("5% 内部先验");
  expect(screen).toContain("2 个工具，全部完成");
  expect(screen).toContain("工作区干净");
});

test("page preview: Conversation loading/empty/error/frozen select the real faces", async () => {
  const loading = await page("Conversation", "loading", "wide");
  expect(loading.shows("id:conversation-loading")).toBe(true);
  expect(loading.shows("id:conversation-list")).toBe(false);
  const empty = await page("Conversation", "empty", "wide");
  expect(empty.shows("id:conversation-panel")).toBe(true);
  expect(empty.shows("id:conversation-list")).toBe(false);
  expect(empty.texts().join("\n")).toContain("从一件事开始");
  const error = await page("Conversation", "error", "wide");
  expect(error.shows("id:turn-error-banner")).toBe(true);
  expect(error.texts().join("\n")).toContain("模型连接超时（示例错误）");
  const frozen = await page("Conversation", "disabled", "wide");
  expect(frozen.shows("id:frozen-composer-dock")).toBe(true);
  expect(frozen.shows("id:composer-dock")).toBe(false);
  expect(frozen.texts().join("\n")).toContain("发布冻结（示例）");
});

test("page preview: an unsupported state shows UNSUPPORTED and mounts no screen", async () => {
  const app = await page("Conversation", "permission-denied", "wide");
  expect(app.shows("id:preview-page-unsupported")).toBe(true);
  expect(app.shows("id:conversation-panel")).toBe(false);
  expect(app.texts().join("\n")).toContain("permission-denied");
});

test("page preview: WorkNavigation renders its real modes and permission face", async () => {
  const sessions = await page("WorkNavigation", "default", "sessions");
  expect(sessions.shows("id:work-navigation-scroll")).toBe(true);
  expect(sessions.texts().join("\n")).toContain("发布准备 · v0.26");
  expect(sessions.texts().join("\n")).toContain("同事的验收记录");
  const projects = await page("WorkNavigation", "default", "projects");
  expect(projects.texts().join("\n")).toContain("发布准备");
  expect(projects.texts().join("\n")).toContain("1 Bot");
  const empty = await page("WorkNavigation", "empty", "sessions");
  expect(empty.texts().join("\n")).toContain("还没有会话");
  const projectsEmpty = await page("WorkNavigation", "empty", "projects");
  expect(projectsEmpty.shows("id:projects-empty")).toBe(true);
  const error = await page("WorkNavigation", "error", "sessions");
  expect(error.shows("id:work-load-error")).toBe(true);
  const denied = await page("WorkNavigation", "permission-denied", "sessions");
  expect(denied.shows("id:work-permission")).toBe(true);
  expect(denied.texts().join("\n")).toContain("暂无访问权限");
  expect(denied.texts().join("\n")).toContain("查看会话");
});

test("page preview: SessionList renders rows, search and the permission/error faces", async () => {
  const app = await page("SessionList", "default", "wide");
  expect(app.shows("id:session-list")).toBe(true);
  expect(app.texts().join("\n")).toContain("发布准备 · v0.26");
  const empty = await page("SessionList", "empty", "wide");
  expect(empty.shows("id:session-list-empty")).toBe(true);
  const error = await page("SessionList", "error", "wide");
  expect(error.shows("id:session-list-error")).toBe(true);
  const denied = await page("SessionList", "permission-denied", "wide");
  expect(denied.shows("id:session-list-error")).toBe(true);
  expect(denied.texts().join("\n")).toContain("无权限读取会话");
});

test("page preview: real interactions — SessionList search/filter and WorkNavigation mode switch", async () => {
  const list = await page("SessionList", "default", "wide");
  await list.press("id:session-filter-shared");
  await list.waitFor("text:同事的验收记录");
  await list.waitFor("text:发布准备 · v0.26", { state: "gone" });

  const work = await page("WorkNavigation", "default", "sessions");
  await work.press("id:work-mode-projects");
  await work.waitFor("text:发布准备");
  expect(work.texts().join("\n")).toContain("1 Bot");
});
