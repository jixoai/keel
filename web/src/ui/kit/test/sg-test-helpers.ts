// Shared test helpers for Solid Glass components in kit tests (S3 B0.3).
//
// Why these exist: sg exposes roles, accessible names and state as the stable
// contract; testIDs exist only on a subset of parts (Input, Textarea, Select,
// Combobox, Tabs, CardTitle/Description after v1.7.2, Dialog, Empty wrapper,
// ...). Where sg has no testID (Label, Checkbox, Switch, Radio/RadioGroup,
// Separator, Empty child parts, menu parts), B1–B4 tests migrate selectors to
// the localized label/text/role the user sees, or wrap the control in a
// no-paint layout wrapper that carries testID/a11y only. These helpers keep
// those selectors spelled one way across screens, kit tests and review.
//
// They are test-only and import nothing from the app: passing the `nsh/test`
// App (or a small view-shaped object) keeps them usable from pure tests too.
import type { AccessibilityNode } from "nsh/test";

/** The view surface a helper needs from `open()`'s App. */
export type SgTestView = {
  shows(selector: string): boolean;
  press(selector: string): Promise<void>;
  type?(selector: string, text: string): Promise<void>;
  accessibility(selector?: string | null): AccessibilityNode | null;
  enabled?(selector: string): boolean;
  value?(selector: string): string | null;
};

/** `id:<testID>` — the sg part that has a testID prop. */
export const sgId = (testID: string): string => `id:${testID}`;
/** `label:<accessibilityLabel>` — sg's accessible name (Checkbox/Switch/Radio/Tab/action). */
export const sgLabel = (label: string): string => `label:${label}`;
/** `role:<role>` or `role:<role>[<name>]` — the sg role and its accessible name. */
export const sgRole = (role: string, name?: string): string =>
  name === undefined ? `role:${role}` : `role:${role}[${name}]`;
/** `text:<visible text>` — for parts with no role/label (Label/Separator text). */
export const sgText = (text: string): string => `text:${text}`;
/** `<scope> >> <selector>` — narrows a query to one container (wrapper testID or role). */
export const sgWithin = (scope: string, selector: string): string => `${scope} >> ${selector}`;

/** The accessibility node the selector names, or `null` when absent. */
export const sgA11y = (view: SgTestView, selector: string): AccessibilityNode | null => view.accessibility(selector);

/** The accessible name sg reports: its `accessibilityLabel`, else its texts. */
export const sgName = (view: SgTestView, selector: string): string | null => view.accessibility(selector)?.name ?? null;

/** The roles of a selector's node and every descendant, depth-first. */
export const sgRoles = (node: AccessibilityNode | null): string[] => {
  if (!node) return [];
  return [node.role ?? "", ...node.children.flatMap((child) => sgRoles(child))].filter(Boolean);
};

/** The node for `role` inside `scope`, or `null`. */
export const sgChildByRole = (node: AccessibilityNode | null, role: string): AccessibilityNode | null => {
  if (!node) return null;
  if (node.role === role) return node;
  for (const child of node.children) {
    const found = sgChildByRole(child, role);
    if (found) return found;
  }
  return null;
};

/** Whether a state-carrying node reports disabled/selected/checked/expanded/pressed as expected. */
export type SgStateExpectation = {
  disabled?: boolean;
  selected?: boolean;
  checked?: string | null;
  expanded?: boolean | null;
  pressed?: string | null;
  current?: string | null;
};

export const sgStateOf = (node: AccessibilityNode | null): Required<SgStateExpectation> & { exists: boolean } => ({
  exists: node !== null,
  disabled: node?.disabled ?? false,
  selected: node?.selected ?? false,
  checked: node?.checked ?? null,
  expanded: node?.expanded ?? null,
  pressed: node?.pressed ?? null,
  current: node?.current ?? null,
});

/** A compact state string for assertion failure messages. */
export const sgStateSummary = (node: AccessibilityNode | null): string =>
  node === null
    ? "missing"
    : `role=${node.role ?? "-"} name=${JSON.stringify(node.name)} disabled=${node.disabled} selected=${node.selected}` +
      ` checked=${node.checked ?? "-"} expanded=${node.expanded ?? "-"} pressed=${node.pressed ?? "-"} current=${node.current ?? "-"}`;

/** Presses the first selector that matches, returning which one it was; throws with what was tried. */
export async function sgPressFirst(view: SgTestView, selectors: string[]): Promise<string> {
  for (const selector of selectors) {
    if (view.shows(selector)) {
      await view.press(selector);
      return selector;
    }
  }
  throw new Error(`sgPressFirst: none of ${JSON.stringify(selectors)} is on screen`);
}
