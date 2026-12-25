// Kit-internal touch-floor signal. `ToolbarItem` provides it while a tool sits
// on a phone bar; the kit's `Button` and `Toggle` read it and grow to 44×44
// themselves. It is not in the public kit barrel (`components/index.ts`): a
// screen never provides or reads this context, so exporting it would widen the
// public API with an internal implementation detail.
import { context } from "nsh";

/** Whether an interactive child sits in a container that holds the 44px
 * touch floor on a phone (`ToolbarItem`). A `Button` / `Toggle` inside one
 * grows to the floor itself, so the finger hits the control, not just the
 * box around it; outside one this reads `false` and nothing changes. */
export const TouchTargetContext = context<() => boolean>(() => false);
