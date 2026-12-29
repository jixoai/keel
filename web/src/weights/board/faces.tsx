// Shared state faces for the board Weights (issue #717, change
// keel-ui-composition). Every face is assembled from kit atoms only and reads
// copy from the existing locale catalog; no raw colours, sizes, or ad-hoc
// signals live here.
import type { JSX } from "nsh";
import { View } from "nsh";
import { color, space } from "../../ui/kit";

/** The Weight root + its visible state marker (the preview/TUI seam). */
export function WeightRoot(props: { testID?: string; title: string; state: string; children?: JSX.Element }) {
  return (
    <View
      testID={props.testID ?? "weight-board-root"}
      accessibilityLabel={`${props.title}: ${props.state}`}
      style={{ flex: 1, minHeight: 0, minWidth: 0, flexDirection: "column" }}
    >
      <StateMarker testID={props.testID ? `${props.testID}-state-${props.state}` : `weight-board-state-${props.state}`} state={props.state} />
      {props.children}
    </View>
  );
}

/** A state marker for a Weight whose face is composed from its own children. */
export function StateMarker(props: { testID: string; state: string }) {
  // A 16×16 zero-opacity marker: present to the a11y/layout host (so TUI
  // selectors can assert it) without painting anything or taking a layout band.
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.state}
      style={{ position: "absolute", top: 0, left: 0, width: space.xl, height: space.xl, opacity: 0 }}
    />
  );
}

export const faceColor = (): string => color.foreground;
