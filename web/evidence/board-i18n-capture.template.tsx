// Board i18n + sizing evidence capture (issue #191).
//
// NOT a discovered test (its name ends .template.tsx). The evidence script
// copies it to `web/board-i18n-capture.test.tsx`, replaces __REPORT_DIR__, and
// runs `nsh test --target web board-i18n-capture.test.tsx`. Every shot follows
// a real transition on the app's fixture transport.
import { open, test } from "nsh/test";

const OUT = "__REPORT_DIR__/shots";

type Locale = "en" | "zh-CN";
type Width = 1440 | 390;

const app = (locale: Locale, width: Width) =>
  open("./App.tsx", {
    width,
    height: 900,
    locale,
    localeSettings: { languages: [locale] },
    host: { params: { fixture: true } },
  });

async function openBoard(locale: Locale, width: Width) {
  const view = await app(locale, width);
  await view.press(width <= 767 ? "id:books-tab-board" : "id:books-chapter-board");
  await view.waitFor("id:board-page", { timeout: 20_000 });
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  return view;
}

const geometry = (view: Awaited<ReturnType<typeof openBoard>>, width: Width, screen: string, locale: Locale) => {
  const ids = [
    "board-new-task",
    "board-shortcuts",
    "board-view-queue",
    "board-view-sync",
    "board-state-tab-open",
    "board-state-tab-all",
    "board-filter-channel",
    "board-filter-archive",
    "board-filter-open",
    "board-new-task-channel",
    "board-new-task-label-key",
    "board-new-task-submit",
  ];
  const boxes: Record<string, { x: number; y: number; width: number; height: number }> = {};
  for (const id of ids) {
    const box = view.layout(`id:${id}`);
    if (!box) continue;
    boxes[id] = { x: box.x, y: box.y, width: box.width, height: box.height };
  }
  console.log(`GEOMETRY ${JSON.stringify({ locale, width, screen, boxes })}`);
};

test("board i18n evidence: 1440/390 x en/zh queue, new task, sync, automation", async () => {
  for (const locale of ["en", "zh-CN"] as const) {
    for (const width of [1440, 390] as const) {
      const view = await openBoard(locale, width);
      await view.screenshot(`${OUT}/${locale}-${width}-queue.png`);
      geometry(view, width, "queue", locale);

      await view.press("id:board-new-task");
      await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
      await view.screenshot(`${OUT}/${locale}-${width}-new-task.png`);
      geometry(view, width, "new-task", locale);
      await view.press(locale === "en" ? "label:Cancel new task" : "label:取消新建任务");
      await view.waitUntil(() => !view.shows("id:board-new-task-text"), { timeout: 20_000 });

      await view.press("id:board-view-sync");
      await view.waitFor("id:board-sync-entry-slack", { timeout: 20_000 });
      await view.screenshot(`${OUT}/${locale}-${width}-sync.png`);
      geometry(view, width, "sync", locale);

      await view.press("id:board-view-automation");
      await view.waitFor("id:board-watcher-triage-inbox", { timeout: 20_000 });
      await view.screenshot(`${OUT}/${locale}-${width}-automation.png`);
      geometry(view, width, "automation", locale);
    }
  }
}, 600_000);
