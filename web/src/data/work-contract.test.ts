// Project/Bot wire parsing (change keel-icon-image-storage): the persisted
// project mark is an image reference; retired recipe keys are ignored, and a
// legacy text Bot avatar still reads honestly.
import { expect, test } from "nsh/test";
import { parseProjectChip, parseProjectLogo, parseWorkBot, parseWorkProject } from "./work-contract";

test("project logo: only the stored image reference is read", () => {
  expect(parseProjectLogo({ fileId: "f-1" })).toEqual({ fileId: "f-1" });
  expect(parseProjectLogo({ fileId: "  f-1  " })).toEqual({ fileId: "f-1" });
  expect(parseProjectLogo({})).toEqual({});
  expect(parseProjectLogo(null)).toEqual({});
  // A legacy row's recipe is not turned into a client-side drawing contract.
  expect(parseProjectLogo({ text: "🚀发", pattern: "dots", gradientStart: "#2563eb", shape: "circle" })).toEqual({});
  expect(parseProjectLogo({ fileId: "f-1", text: "old" })).toEqual({ fileId: "f-1" });
});

test("project chip and project: the logo travels as a reference", () => {
  const chip = parseProjectChip({ projectId: "p-1", name: "发布准备", logo: { fileId: "f-1" } });
  expect(chip.logo).toEqual({ fileId: "f-1" });
  const project = parseWorkProject({
    projectId: "p-1", name: "发布准备", description: "d", logo: { fileId: "f-1" },
    createdAt: "2026-12-01", updatedAt: "2026-12-02",
  });
  expect(project.logo).toEqual({ fileId: "f-1" });
  expect(project.projectId).toBe("p-1");
});

test("Bot avatar: image is the current shape; legacy text still reads", () => {
  const image = parseWorkBot({ id: "b-1", name: "客服", title: "", avatar: { kind: "image", fileId: "f-2" } });
  expect(image?.avatar).toEqual({ kind: "image", fileId: "f-2" });
  const legacy = parseWorkBot({ id: "b-2", name: "历史", title: "", avatar: { kind: "text", text: "K", preset: 0 } });
  expect(legacy?.avatar).toEqual({ kind: "text", text: "K", preset: 0 });
  const bare = parseWorkBot({ id: "b-3", name: "无标记", title: "" });
  expect(bare?.avatar).toBeUndefined();
});
