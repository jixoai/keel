// Locale acceptance for the board surface (issue #191): every rendered string
// comes from the `board.*` namespace, so English has no Chinese fallback and
// Chinese keeps its shipped copy. Fixture people/task text stay verbatim in
// either locale; the helper removes those data strings before the CJK check.
import { afterEach, expect, open, test } from "nsh/test";
import { openPrimaryNav, openSettings } from "../shell-test-helpers";
import { setLocale, t } from "nsh/i18n";

const en = () => setLocale("en");
const zh = () => setLocale("zh-CN");
afterEach(() => setLocale(null));

const app = (locale: "en" | "zh-CN", width = 1440) => {
  if (locale === "en") en();
  else zh();
  return open("../../../App.tsx", {
    width,
    locale,
    localeSettings: { languages: [locale] },
    host: { params: { fixture: true } },
  });
};

async function openBoard(locale: "en" | "zh-CN", width = 1440) {
  const view = await app(locale, width);
  await openPrimaryNav(view, "board");
  await view.waitFor("id:board-page", { timeout: 20_000 });
  return view;
}

/** Fixture data that is user content, not UI copy. Both the full string and
 * its first line are removed because the queue renders only the first line. */
const FIXTURE_DATA = [
  "李娜",
  "陈墨",
  // The Project embedding's sample Bot actor (a real Board actor's handle is
  // the Bot ID; the display name is fixture data, not board copy).
  "客服一号",
  "林岚",
  "周谨",
  "发布员·小铖",
  "接单器",
  "池中",
  "上线新的渠道对账任务",
  "把渠道对账从手工表迁到定时任务；失败时回滚，不要留下半套数据。",
  "对账口径已和财务对齐，等前置任务。",
  "补齐渠道对账的字段映射",
  "前置任务：字段映射表与空值策略。",
  "字段映射已合并，空值按 0 处理。",
  "核对渠道 B 的结算周期",
  "前置任务：结算周期以渠道合同为准。",
  "合同附件缺失，无法确认结算周期。",
  "补齐退款审计日志",
  "把退款审批、执行和追偿写进同一份审计；需要可检索。",
  "审计字段清单在文档末尾，直接照着补。",
  "修复结算页偶发重复扣款",
  "弱网下重复提交会生成两笔退款；先复现，再修，再压测。",
  "已复现：重复点击会把 submit token 带两次。",
  "已加防抖和幂等键，正在压测。",
  "为移动端接入任务通知",
  "任务进入待回复或完成时推送给移动端；先走现有通知通道。",
  "移动端通知文案由谁定稿？是产品还是客服？",
  "文案先由产品出草稿，客服只做术语校对。",
  "归档 Q3 事故复盘",
  "把三次事故的时间线和修复项归档；不需要新结论。",
  "发布前依赖版本对表",
  "确认发布分支与 lockfile 一致。",
  "已核对，发布分支与 lockfile 一致。",
  "版本对表结果贴在发布单。",
  "生成发布说明草稿",
  "按合并记录生成发布说明；失败时保留日志。",
  "上游合并记录接口超时，草稿没有生成。",
  "补齐灰度回滚脚本",
  "当前只支持整包回滚，不满足灰度发布。",
  "本季度不发布灰度能力。",
  "核对渠道 B 的重复退款流水",
  "这笔重复扣款需要按渠道规则追偿。",
  "历史工单：渠道 C 对账差异（已归档）",
  "旧超级助理工单归档保留，只读。",
  "归档；不再恢复旧看板。",
  "归档记录只读保留。",
  // Avatar fallbacks render the last character of the fixture name.
  "李",
  "陈",
  "林",
  "周",
  "铖",
];
/** The TUI host abbreviates the global system bar to these labels; they are
 * shell chrome, not the board surface. The notification action is translated
 * (and its dynamic count cannot be a fixed exclusion), so it is not listed. */
const SYSTEM_BAR_CHROME = new Set(["声", "声音", "音设", "浅色", "命令", "设置", "章节"]);

const expectNoChineseUi = (texts: string[]) => {
  let joined = texts.filter((text) => !SYSTEM_BAR_CHROME.has(text)).join("\n");
  for (const data of [...FIXTURE_DATA].sort((left, right) => right.length - left.length)) {
    joined = joined.split(data).join("");
  }
  expect(joined).not.toMatch(/[\u3400-\u9fff]/);
};

test("English: queue labels are translated and contain no Chinese fallback", async () => {
  const view = await openBoard("en");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  // The five filter controls live behind the one Filters entry (Slice 4).
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  const text = view.texts().join("\n");
  expect(text).toContain("Task queue");
  expect(text).toContain("no page refresh needed");
  expect(text).toContain("New task");
  expect(text).toContain("Queue");
  expect(text).toContain("All channels");
  expect(text).toContain("Open");
  expect(text).toContain("Ready");
  expect(text).toContain("Claimed");
  expect(text).toContain("Dependencies");
  expect(text).toContain("Oldest first");
  // One applied filter is singular: `1 filters` was the shipped bug.
  await view.press("id:board-filter-archive");
  await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
  await view.press("id:board-filter-done");
  await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
  const filtered = view.texts().join("\n");
  expect(filtered).toContain("Filters · 1");
  expect(filtered).not.toContain("1 filters");
  expect(text).not.toContain("任务队列");
  expect(text).not.toContain("新建任务");
  expect(text).not.toContain("正在连接实时更新");
  expectNoChineseUi(view.texts());
});

test("English: new-task, task, sync and automation paths have no Chinese fallback", async () => {
  const view = await openBoard("en");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });

  await view.press("id:board-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  let text = view.texts().join("\n");
  expect(text).toContain("New task");
  expect(text).toContain("Create task");
  expect(text).toContain("Task description");
  expect(text).not.toContain("频道");
  expectNoChineseUi(view.texts());
  await view.press("label:Cancel new task");

  await view.press("id:board-row-809");
  await view.waitFor("id:board-task-card", { timeout: 20_000 });
  text = view.texts().join("\n");
  expect(text).toContain("Task #809");
  expect(text).toContain("Dependencies");
  expect(text).toContain("Assignee");
  expect(text).not.toContain("前置依赖");
  expectNoChineseUi(view.texts());
  await view.press("id:board-task-back");
  await view.waitFor("id:board-queue", { timeout: 20_000 });

  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  text = view.texts().join("\n");
  expect(text).toContain("Inbound");
  expect(text).toContain("Outbound");
  expect(text).toContain("Credential valid");
  expect(text).not.toContain("入站");
  expectNoChineseUi(view.texts());

  await view.press("id:board-view-automation");
  await view.waitFor("id:board-automation", { timeout: 20_000 });
  text = view.texts().join("\n");
  expect(text).toContain("Watchers");
  expect(text).toContain("Schedules");
  expect(text).toContain("Enabled");
  expect(text).not.toContain("监视器");
  expectNoChineseUi(view.texts());
}, 180_000);

test("English: channel management and owner sheet have no Chinese fallback", async () => {
  en();
  const view = await open("./harness.tsx", {
    width: 1440,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { scenario: "channel-manage" } },
  });
  await view.waitFor("id:board-channel-manage-row-work", { timeout: 20_000 });
  await view.press("id:board-channel-owners-work");
  await view.waitFor("text:/Owners · work/", { timeout: 20_000 });
  let text = view.texts().join("\n");
  expect(text).toContain("Owners · work");
  expect(text).toContain("Parent-channel owners inherit automatically");
  expect(text).not.toContain("所有者");
  expectNoChineseUi(view.texts());

});

test("English: a nested channel's inherited owner keeps its parent path (no Chinese fallback)", async () => {
  en();
  // #203/#213: a nested channel's inherited owner keeps its parent path and
  // the group/Team Bot grants render as localized read-only labels.
  const inherited = await open("./harness.tsx", {
    width: 1440,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { scenario: "channel-manage" } },
  });
  await inherited.waitFor("id:board-channel-manage-row-work/production", { timeout: 20_000 });
  await inherited.press("id:board-channel-owners-work/production");
  await inherited.waitFor("text:/Inherited from work/", { timeout: 20_000 });
  const text = inherited.texts().join("\n");
  expect(text).toContain("Inherited from work");
  expectNoChineseUi(inherited.texts());
}, 120_000);

test("Chinese: the same paths keep the shipped Chinese copy", async () => {
  const view = await openBoard("zh-CN");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  let text = view.texts().join("\n");
  expect(text).toContain("任务队列");
  expect(text).toContain("不需要刷新页面");
  expect(text).toContain("新建任务");
  expect(text).toContain("全部频道");
  expect(text).toContain("打开");
  expect(text).toContain("已认领");
  expect(text).toContain("前置");
  expect(text).not.toContain("Task queue");

  await view.press("id:board-filter-done");
  await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });
  await view.press("id:board-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  text = view.texts().join("\n");
  expect(text).toContain("创建任务");
  expect(text).toContain("任务说明");
  expect(text).not.toContain("Create task");
}, 120_000);

test("Missing board keys are visible, not a Chinese fallback", () => {
  en();
  const rawT = t as (key: string, options?: { locale?: string }) => string;
  const missing = rawT("board.missing.key");
  expect(missing).toBe("en.board.missing.key");
  expect(missing).not.toMatch(/[\u3400-\u9fff]/);
  zh();
  expect(rawT("board.missing.key")).toBe("zh-CN.board.missing.key");
});
