/** The step keys the canvas owns for card navigation, chosen so they never read as the pagination demo's 上一页/下一页 controls. */
export const CANVAS_CARD_STEP_KEYS = { next: "]", previous: "[" } as const;

/** Next/previous card index with wrap-around; `index` -1 means "no card focused yet", so next opens at the first card and previous at the last. */
export const cardStepIndex = (index: number, direction: -1 | 1, count: number) => {
  if (!(count > 0)) return -1;
  if (index < 0) return direction > 0 ? 0 : count - 1;
  return ((index + direction) % count + count) % count;
};
