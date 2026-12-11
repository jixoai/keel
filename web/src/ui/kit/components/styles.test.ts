// The control-size ladder — the one number every toolbar, filter row and form
// control reads. `field` is the product's shell height (34px); `sm`/`default`/
// `lg` stay the kit's dense ladder (24/28/32). The 44px touch floor enters
// through the kit's helpers (`touchStyle`/`touchTargetStyle`/`touchHeightProp`),
// never as a page's own literal.
import { expect, test } from "nsh/test";
import {
  controlFieldHeight,
  controlHeight,
  controlIconSize,
  controlPadding,
  controlRadius,
  corners,
  touchFloor,
  touchHeightProp,
  touchStyle,
  touchTargetStyle,
  withoutUndefined,
} from "./styles";
import { radius, space, touchTarget } from "../tokens";

test("kit 尺寸：field 是 34px，其余仍是 24/28/32 的密集阶梯", () => {
  expect(controlHeight("sm")).toBe(24);
  expect(controlHeight("default")).toBe(28);
  expect(controlHeight("lg")).toBe(32);
  expect(controlHeight("field")).toBe(34);
});

test("kit 尺寸：field 的半径与内边距跟 default 同一语言", () => {
  expect(controlRadius("field")).toBe(radius.md);
  expect(controlPadding("field")).toBe(space.md);
  expect(controlIconSize("field")).toBe(14);
});

test("kit 尺寸：显式触屏高度覆盖阶梯，否则由 size 派生", () => {
  expect(controlFieldHeight("field")).toBe(34);
  expect(controlFieldHeight("sm")).toBe(24);
  expect(controlFieldHeight("field", 44)).toBe(44);
});

test("kit 触屏：44 只经 helper 进入，指针布局保持组件自身尺寸", () => {
  // `touchTarget` is the token; the helpers are the only sanctioned way to it.
  expect(touchTarget).toBe(44);
  expect(touchFloor(true)).toBe(44);
  expect(touchFloor(false)).toBe(controlHeight("default"));
  // A floor, not a cap: minHeight lets a taller control keep its content height.
  expect(touchStyle(true)).toEqual({ minHeight: 44 });
  expect(touchStyle(false)).toBe(null);
  expect(touchTargetStyle(true)).toEqual({ minWidth: 44, minHeight: 44 });
  expect(touchTargetStyle(false)).toBe(null);
  expect(touchHeightProp(true)).toBe(44);
  expect(touchHeightProp(false)).toBe(undefined);
});

test("kit 圆角：corners() 打开 continuous，所有圆角面读它", () => {
  expect(corners()).toEqual({ borderCurve: "continuous" });
});

test("withoutUndefined：条件值为空时不抹掉组件的默认高度", () => {
  const style = withoutUndefined({ height: undefined, width: 120, flex: 1 });
  expect(style).toEqual({ width: 120, flex: 1 });
  const nested = withoutUndefined([{ height: 34 }, { height: undefined, flex: 1 }]);
  expect(nested).toEqual([{ height: 34 }, { flex: 1 }]);
  expect(withoutUndefined(undefined)).toBe(undefined);
  expect(withoutUndefined(false)).toBe(false);
});
