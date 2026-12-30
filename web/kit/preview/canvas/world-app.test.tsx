// Main canvas (Canvas World player): the three modal overlay cards (Dialog /
// AlertDialog / Sheet) render the REAL Keel adapters with sg-v2.12.0
// `layer="container"` inside each card's positioned stage, while the other
// layer-only entries keep their result specimen. No native window dialog mounts.
import { expect, open, test } from "nsh/test";

type Node = { testID?: string; children?: Node[] };
const find = (nodes: Node[] | undefined, id: string): Node | undefined => {
  for (const node of nodes ?? []) {
    if (node.testID === id) return node;
    const hit = find(node.children, id);
    if (hit) return hit;
  }
  return undefined;
};

test("TUI: world canvas modal cards host the real contained layers inside their stages", async () => {
  const app = await open("./world/App.tsx", { width: 1440, height: 900 });
  await new Promise((resolve) => setTimeout(resolve, 900));
  const tree = app.layoutTree() as unknown as Node[];
  for (const [stageId, id, title, description] of [
    ["layer-specimen-dialog-stage", "layer-specimen-dialog", "对话框", "说明文字"],
    ["layer-specimen-alert-stage", "layer-specimen-alert", "删除这个会话？", "删除后无法恢复"],
    ["layer-specimen-sheet-stage", "layer-specimen-sheet", "筛选", undefined],
  ] as const) {
    const stage = find(tree, stageId);
    expect(stage).not.toBe(undefined);
    // The real contained layer mounts inside the stage: its root, backdrop and
    // sg `${testID}-panel` derivative are descendants of the stage node.
    expect(find(stage!.children, `${id}-backdrop`)).not.toBe(undefined);
    expect(find(stage!.children, `${id}-panel`)).not.toBe(undefined);
    const a11y = JSON.stringify(app.accessibility() ?? null);
    expect(a11y).toContain(title);
    if (description) expect(a11y).toContain(description);
  }
  // Non-modal layer entries still use the result specimen stage.
  expect(find(tree, "layer-specimen-stage")).not.toBe(undefined);
});
