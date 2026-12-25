// The render → upload → persist path (change keel-icon-image-storage). These
// tests inject the renderer/uploader so the stored document is the only thing
// under assertion: an image fileId, never a text/pattern recipe.
//
// Issue #327: the save path no longer takes a caller palette. It renders
// through the same `renderIdentityIcon` (theme-neutral `identityIconPalette`)
// as the editor preview.
import { expect, test } from "nsh/test";
import type { BotAvatar } from "./identity";
import { iconSvg, identityIconPalette, type IconRecipe } from "./icon-image";
import { saveBotAvatarText, uploadIconRecipe, type IconSaveDeps } from "./icon-save";

const deps = (captured: { blob?: Blob; fileId?: string; recipe?: IconRecipe }): IconSaveDeps => ({
  render: async (recipe) => {
    captured.recipe = recipe;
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
  const captured: { blob?: Blob; fileId?: string; recipe?: IconRecipe } = {};
  const recipe: IconRecipe = {
    text: "🚀发", fontSize: 20, displaySize: 48, pattern: "dots", gradientStart: "#2563eb", gradientEnd: "#14b8a6",
  };
  const fileId = await uploadIconRecipe(recipe, deps(captured));
  expect(fileId).toBe("file-icon-1");
  expect(captured.blob?.type).toBe("image/png");
  expect(captured.fileId).toBe("file-icon-1");
  // The save path hands the renderer the recipe unchanged: it has no palette
  // argument of its own that could disagree with the preview.
  expect(captured.recipe).toEqual(recipe);
});

test("uploadIconRecipe: preview and save project the same theme-neutral bytes", async () => {
  const recipe: IconRecipe = {
    text: "🚀发", fontSize: 20, displaySize: 48, pattern: "dots",
    gradientStart: "#2563eb", gradientEnd: "#14b8a6", gradientAngle: 135, shape: "circle",
  };
  let savedBytes = "";
  await uploadIconRecipe(recipe, {
    render: async (next) => {
      // The real renderer is `renderIdentityIcon`; this harness records the
      // same recipe→palette projection the preview uses. The web PNG target
      // unblocked in nsh 0.10.0, but this suite still asserts the shared
      // projection without an encoder.
      savedBytes = iconSvg(next, identityIconPalette(next));
      return new Blob([savedBytes], { type: "image/png" });
    },
    upload: async () => ({ fileId: "file-icon-1" }),
  });
  const previewBytes = iconSvg(recipe, identityIconPalette(recipe));
  expect(savedBytes).toBe(previewBytes);
});

test("saveBotAvatarText: the text input is rendered, uploaded and PATCHed as an image avatar", async () => {
  const captured: { blob?: Blob; fileId?: string; recipe?: IconRecipe } = {};
  let savedId = "";
  let savedAvatar: BotAvatar | undefined;
  const avatar = await saveBotAvatarText("bot-1", "售", async (botId, next) => {
    savedId = botId;
    savedAvatar = next;
    return true;
  }, deps(captured));
  expect(avatar).toEqual({ kind: "image", fileId: "file-icon-1" });
  expect(savedId).toBe("bot-1");
  expect(savedAvatar).toEqual({ kind: "image", fileId: "file-icon-1" });
  expect(JSON.stringify(savedAvatar)).not.toContain("text");
  expect(captured.blob?.type).toBe("image/png");
  expect(captured.recipe?.shape).toBe("circle");
});

test("saveBotAvatarText: a refused save throws instead of reporting success", async () => {
  let failed = false;
  try {
    await saveBotAvatarText("bot-1", "售", async () => false, deps({}));
  } catch {
    failed = true;
  }
  expect(failed).toBe(true);
});
