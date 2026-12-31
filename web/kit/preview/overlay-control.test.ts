import { expect, open, test } from "nsh/test";
import { space } from "../../src/ui/kit/tokens";
import {
  PREVIEW_OVERLAY_NAMES,
  formatOverlayControl,
  overlayControlOpen,
  overlayControlState,
  overlaySearchWithState,
  overlayUrlFor,
  parseOverlayControl,
  setOverlayControlState,
} from "./overlay-control";

test("overlay control parses a single URL directive and defaults unspecified overlays to closed", () => {
  const control = parseOverlayControl("?mode=canvas&theme=dark&overlay=Dialog:open");
  expect(overlayControlState(control, "Dialog")).toBe("open");
  expect(overlayControlState(control, "Popover")).toBe("default");
  expect(overlayControlOpen(control, "Dialog")).toBe(true);
  expect(overlayControlOpen(control, "Popover")).toBe(undefined);
  expect(PREVIEW_OVERLAY_NAMES.includes("Dialog")).toBe(true);
  expect(PREVIEW_OVERLAY_NAMES.includes("Combobox")).toBe(true);
  expect(PREVIEW_OVERLAY_NAMES.includes("Command")).toBe(true);
});

test("overlay control accepts comma-separated, repeated, bare, and case-insensitive directives", () => {
  const comma = parseOverlayControl("?overlay=Dialog:open,Popover:closed,DropdownMenu:true,Toast:SHOW");
  expect(comma.Dialog).toBe(true);
  expect(comma.Popover).toBe(false);
  expect(comma.DropdownMenu).toBe(true);
  expect(comma.Toast).toBe(true);
  const repeated = parseOverlayControl("?overlay=sheet:on&x=1&overlay=AlertDialog%3Aoff");
  expect(repeated.Sheet).toBe(true);
  expect(repeated.AlertDialog).toBe(false);
  const bare = parseOverlayControl("?overlay=Tooltip");
  expect(bare.Tooltip).toBe(true);
  const invalid = parseOverlayControl("?overlay=Button:open,Dialog:maybe,Nope:closed");
  expect(Object.keys(invalid).join(",")).toBe("");
});

test("overlay control updates one directive without disturbing theme or mode", () => {
  const next = overlaySearchWithState("?mode=canvas&theme=light&overlay=Dialog:closed", "Dialog", "open");
  expect(next).toBe("?mode=canvas&theme=light&overlay=Dialog:open");
  const added = overlaySearchWithState("?mode=canvas&theme=light", "Popover", "open");
  expect(added).toBe("?mode=canvas&theme=light&overlay=Popover:open");
  const two = overlaySearchWithState(added, "Dialog", "closed");
  expect(two).toBe("?mode=canvas&theme=light&overlay=Dialog:closed,Popover:open");
  const cleared = overlaySearchWithState(two, "Dialog", "default");
  expect(cleared).toBe("?mode=canvas&theme=light&overlay=Popover:open");
  const lastCleared = overlaySearchWithState(cleared, "Popover", "default");
  expect(lastCleared).toBe("?mode=canvas&theme=light");
});

test("overlay control map helpers are immutable and keep canonical order", () => {
  const initial = parseOverlayControl("?overlay=Popover:open,Dialog:closed");
  const next = setOverlayControlState(initial, "Dialog", "open");
  expect(initial.Dialog).toBe(false);
  expect(next.Dialog).toBe(true);
  expect(formatOverlayControl(next)).toBe("Dialog:open,Popover:open");
  const removed = setOverlayControlState(next, "Popover", "default");
  expect(formatOverlayControl(removed)).toBe("Dialog:open");
  expect(overlayControlState(removed, "Popover")).toBe("default");
});

test("overlay URL keeps readable colon/comma directives and builds relative display paths", () => {
  const absolute = overlayUrlFor("http://127.0.0.1:13784/?mode=canvas&theme=dark", "Dialog", "open");
  expect(absolute.url).toBe("http://127.0.0.1:13784/?mode=canvas&theme=dark&overlay=Dialog:open");
  expect(absolute.display).toBe("/?mode=canvas&theme=dark&overlay=Dialog:open");
  const relative = overlayUrlFor("/?mode=canvas", "Popover", "closed");
  expect(relative.display).toBe("/?mode=canvas&overlay=Popover:closed");
  expect(relative.url).toBe("/?mode=canvas&overlay=Popover:closed");
  const bare = overlayUrlFor(null, "Sheet", "open");
  expect(bare.display).toBe("/?overlay=Sheet:open");
});

test("global spacing tokens are all 4px multiples and encode nested Gestalt hierarchy", () => {
  const values = Object.values(space);
  expect(values.every((value) => typeof value === "number" && value % 4 === 0)).toBe(true);
  expect(space.xl).toBe(16);
  expect(space.lg).toBe(12);
  expect(space.md).toBe(8);
  expect(space.xs).toBe(4);
  expect(space.xxs % 4).toBe(0);
  expect(space.dense % 4).toBe(0);
  expect(space.sm % 4).toBe(0);
  expect(space.xl).toBeGreaterThan(space.lg);
  expect(space.lg).toBeGreaterThan(space.md);
  expect(space.md).toBeGreaterThan(space.xs);
});

/** Forced overlay states must reach the real components through their controlled open props.
 * One app per test (sg-v2.13.1 `check-test-practice`): each overlay is its own
 * declared test case in this top-level loop. */
for (const item of [
  { id: "Command" },
  { id: "Popover", content: "气泡内容" },
  { id: "DropdownMenu", content: "重命名" },
  { id: "ContextMenu", content: "复制路径" },
  { id: "Tooltip", content: "保存并继续" },
  { id: "Toast", content: "已保存" },
  { id: "Select", content: "选项 B" },
  { id: "Combobox", content: "选项 B" },
] as { id: string; content?: string }[]) {
  test(`TUI: forced overlay state renders ${item.id}`, async () => {
    const app = await open("./overlay-control-harness.tsx", { width: 1440, height: 1600 });
    expect(app.shows("id:canvas-overlay-trigger-Popover")).toBe(true);
    if (item.content) expect(app.shows(`text:${item.content}`)).toBe(false);
    else expect(app.shows(`id:canvas-local-overlay-${item.id}`)).toBe(false);
    await app.press(`id:overlay-force-${item.id}`);
    if (item.content) await app.waitFor(`text:${item.content}`);
    else await app.waitFor(`id:canvas-local-overlay-${item.id}`);
  });
}

type LayoutNode = { testID?: string; frame?: { x: number; y: number; width: number; height: number }; children?: LayoutNode[] };
const layoutNode = (nodes: LayoutNode[] | undefined, testID: string): LayoutNode | undefined => {
  for (const node of nodes ?? []) {
    if (node.testID === testID) return node;
    const hit = layoutNode(node.children, testID);
    if (hit) return hit;
  }
  return undefined;
};

test("TUI: ComponentsCanvas toolbar exposes overlay URL control and forces the real Dialog layer closed/open inside its canvas card", async () => {
  const app = await open("./overlay-control-canvas-harness.tsx", { width: 1440, height: 900 });
  expect(app.shows("id:canvas-overlay-control")).toBe(true);
  expect(app.shows("id:canvas-overlay-url")).toBe(true);
  // The contained layer draws inside the Dialog card (sg-v2.12.0 `layer="container"`),
  // so the stage is a zero-height clipped box while closed and grows with children when open.
  // The card sits far down the 1600 px world, so the TUI checks the layout tree frames
  // (relative containment still holds there) instead of screen-clipped `shows`.
  const closedStage = layoutNode(app.layoutTree() as unknown as LayoutNode[], "canvas-overlay-stage-Dialog");
  expect(closedStage?.frame?.height).toBe(0);
  // Force closed first (layer stays hidden) so the toolbar remains reachable.
  await app.press("id:canvas-overlay-state-closed");
  expect(app.texts().join("\n")).toContain("overlay=Dialog:closed");
  expect(app.texts().join("\n")).not.toContain("对话框内容");
  await app.press("id:canvas-overlay-state-open");
  await new Promise((resolve) => setTimeout(resolve, 400));
  expect(app.texts().join("\n")).toContain("overlay=Dialog:open");
  const tree = app.layoutTree() as unknown as LayoutNode[];
  const stage = layoutNode(tree, "canvas-overlay-stage-Dialog");
  expect(stage?.frame?.height).toBeGreaterThan(0);
  // The contained dialog's panel (the stage's descendant view frames) stays inside the stage box.
  const panel = stage?.children?.[0]?.children?.find((node) => (node.frame?.height ?? 0) > 0);
  expect(Boolean(panel)).toBe(true);
  expect(panel!.frame!.x >= stage!.frame!.x && panel!.frame!.y >= stage!.frame!.y && panel!.frame!.x + panel!.frame!.width <= stage!.frame!.x + stage!.frame!.width && panel!.frame!.y + panel!.frame!.height <= stage!.frame!.y + stage!.frame!.height).toBe(true);
});
