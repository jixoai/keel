// Render-then-upload for a user-authored icon (change keel-icon-image-storage).
//
// One helper so the project logo and the Bot avatar cannot drift: compose the
// recipe, turn it into an image blob, upload it, and hand back the fileId. The
// callers only persist that reference.
//
// The renderer is `renderIdentityIcon`, the same theme-neutral palette path the
// editor preview uses (issue #327). Callers pass only the recipe: there is no
// theme-dependent palette argument to disagree with the preview.
import type { BotAvatar } from "./identity";
import { renderIdentityIcon, type IconRecipe } from "./icon-image";
import { uploadIconBlob } from "./blob-image";

export interface IconSaveDeps {
  /** Test seam: replace the shared identity renderer (the default). */
  render?: (recipe: IconRecipe) => Promise<Blob>;
  /** Test seam: replace the uploader (the default is the live/fixture path). */
  upload?: typeof uploadIconBlob;
}

let testRenderer: ((recipe: IconRecipe) => Promise<Blob>) | null = null;
/** Harness seam for a host that cannot render (TUI screen tests): a screen test
 * injects a renderer and declares the host capable. Product code never sets it. */
export function setIconRendererForTest(render: ((recipe: IconRecipe) => Promise<Blob>) | null): void {
  testRenderer = render;
}

/** Render one recipe and upload it; resolves to the platform `fileId`. */
export async function uploadIconRecipe(recipe: IconRecipe, deps: IconSaveDeps = {}): Promise<string> {
  const blob = await (deps.render ?? testRenderer ?? renderIdentityIcon)(recipe);
  const uploaded = await (deps.upload ?? uploadIconBlob)(blob);
  if (!uploaded?.fileId) throw new Error("上传没有返回 fileId");
  return uploaded.fileId;
}

/** The Bot editor's text/emoji input → stored image avatar document. */
export async function saveBotAvatarText(
  botId: string,
  text: string,
  save: (botId: string, avatar: BotAvatar) => Promise<boolean>,
  deps: IconSaveDeps = {},
): Promise<BotAvatar> {
  const fileId = await uploadIconRecipe(
    { text, fontSize: 18, displaySize: 32, shape: "circle" },
    deps,
  );
  const avatar: BotAvatar = { kind: "image", fileId };
  const saved = await save(botId, avatar);
  if (!saved) throw new Error("头像保存失败。");
  return avatar;
}
