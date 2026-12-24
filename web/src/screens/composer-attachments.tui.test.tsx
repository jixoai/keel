// TUI acceptance for the composer's pending attachment chips (Owner #604
// Slice B): chips are the pinned sg `Tag` (icon, name, `onRemove` with a
// localized `removeLabel`); removal changes the list; the attachments group
// keeps its `composer.attachmentsA11y` name and each chip keeps
// `composer.attachmentA11y` on its layout wrapper (`Tag` has no label prop).
import { expect, open, test } from "nsh/test";

const openHarness = (locale: "zh-CN" | "en") =>
  open("./composer-attachments.harness.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    host: { params: { fixture: true } },
  });

test("TUI: 待发送附件使用 sg Tag，移除改变列表", async () => {
  const app = await openHarness("zh-CN");
  await app.waitFor("id:composer-attachments");
  // Group name kept; each chip carries its per-attachment accessible label on
  // the layout wrapper and its `composer-attachment-N` testID on the sg Tag.
  expect(app.accessibility("id:composer-attachments")?.label).toBe("已添加附件");
  expect(app.shows("label:附件 receipt.png")).toBe(true);
  expect(app.shows("id:composer-attachment-1")).toBe(true);
  expect(app.shows("text:receipt.png")).toBe(true);
  // A longer name is ellipsised on the chip; the full name stays in the
  // wrapper's and remove button's accessible names.
  expect(app.shows("label:附件 release-notes-with-a-very-long-name.png")).toBe(true);
  expect(app.shows("text:release-notes-w…")).toBe(true);
  expect(app.shows("label:移除附件 receipt.png")).toBe(true);
  expect(app.shows("label:移除附件 release-notes-with-a-very-long-name.png")).toBe(true);

  await app.press("label:移除附件 receipt.png");
  await app.waitFor("text:receipt.png", { state: "gone" });
  expect(app.shows("id:composer-attachment-1")).toBe(true);
  expect(app.shows("id:composer-attachment-2")).toBe(false);
  expect(app.shows("text:release-notes-w…")).toBe(true);

  await app.press("label:移除附件 release-notes-with-a-very-long-name.png");
  await app.waitFor("id:composer-attachments", { state: "gone" });
});

test("TUI: 英文界面附件移除标签本地化，不回落中文", async () => {
  const app = await openHarness("en");
  await app.waitFor("id:composer-attachments");
  expect(app.accessibility("id:composer-attachments")?.label).toBe("Attached files");
  expect(app.shows("label:Attachment receipt.png")).toBe(true);
  expect(app.shows("label:Remove attachment receipt.png")).toBe(true);
  expect(app.texts().join("\n")).not.toContain("移除附件");
});
