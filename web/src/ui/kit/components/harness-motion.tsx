// TUI harness · the motion foundation — what `useMotion()` hands an
// interactive primitive, printed as one line so a test can assert both the
// normal and the reduced-motion contract without inspecting platform styles.
import { mount, Text, View } from "nsh";
import { typeScale, useMotion } from "../index";

function value(style: unknown, key: string): string {
  if (style === null || typeof style !== "object") return "none";
  const entry = (style as Record<string, unknown>)[key];
  return entry === undefined ? "none" : String(entry);
}

function Harness() {
  const motion = useMotion();
  return (
    <View style={{ padding: 8 }}>
      <Text testID="motion-readout" style={{ fontSize: typeScale.sm }}>
        {[
          motion.reduced,
          value(motion.transition(), "transitionDuration"),
          value(motion.active(), "transform"),
          value(motion.lift(), "transform"),
          motion.overlayAnimation(),
        ].join("|")}
      </Text>
    </View>
  );
}

mount(Harness);
