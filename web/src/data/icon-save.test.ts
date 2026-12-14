// The render → upload → persist path (change keel-icon-image-storage). These
// tests inject the renderer/uploader so the stored document is the only thing
// under assertion: an image fileId, never a text/pattern recipe.
import { expect, test } from "nsh/test";
import type { BotAvatar } from "./identity";
import type { IconPalette } from "./icon-image";
import { saveBotAvatarText, uploadIconRecipe, type IconSaveDeps } from "./icon-save";

const palette: IconPalette = { background: "#0f172a", foreground: "#f8fafc", pattern: "#94a3b8" };

const deps = (captured: { blob?: Blob; fileId?: string }): IconSaveDeps => ({
  render: async () => {
    const blob = new Blob(["rendered-image-bytes"], { type: "image/png" });
    captured.blob = blob;
    return blob;
  },
  upload: async (blob) => {
    captured.blob = blob;
    captured.fileId = "file-icon-1";
    return { fileId: "file-icon-1" };
  },
});

test("uploadIconRecipe: the rendered blob is uploaded and only its fileId returns", async () => {
  const captured: { blob?: Blob; fileId?: string } = {};
  const fileId = await uploadIconRecipe(
    { text: "🚀发", fontSize: 20, displaySize: 48, pattern: "dots", gradientStart: "#2563eb", gradientEnd: "#14b8a6" },
    palette,
    deps(captured),
  );
  expect(fileId).toBe("file-icon-1");
  expect(captured.blob?.type).toBe("image/png");
  expect(captured.fileId).toBe("file-icon-1");
});

test("saveBotAvatarText: the text input is rendered, uploaded and PATCHed as an image avatar", async () => {
  const captured: { blob?: Blob; fileId?: string } = {};
  let savedId = "";
  let savedAvatar: BotAvatar | undefined;
  const avatar = await saveBotAvatarText("bot-1", "售", palette, async (botId, next) => {
    savedId = botId;
    savedAvatar = next;
    return true;
  }, deps(captured));
  expect(avatar).toEqual({ kind: "image", fileId: "file-icon-1" });
  expect(savedId).toBe("bot-1");
  expect(savedAvatar).toEqual({ kind: "image", fileId: "file-icon-1" });
  expect(JSON.stringify(savedAvatar)).not.toContain("text");
  expect(captured.blob?.type).toBe("image/png");
});

test("saveBotAvatarText: a refused save throws instead of reporting success", async () => {
  let failed = false;
  try {
    await saveBotAvatarText("bot-1", "售", palette, async () => false, deps({}));
  } catch {
    failed = true;
  }
  expect(failed).toBe(true);
});
