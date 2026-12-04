// Test-only probe: reports the platform and the blur the kit asks for, so the
// native/web split is assertable without a window.
import { mount, platform, Text, View } from "nsh";
import { glassBlur, glassCard } from "../ui/kit";

function GlassProbe() {
  return (
    <View testID="glass-probe" style={glassCard()}>
      <Text testID="glass-probe-os">{platform.os}</Text>
      <Text testID="glass-probe-blur">{glassBlur() ?? "none"}</Text>
    </View>
  );
}

mount(GlassProbe);
