// Test-only target probe for issue #207. The test file itself runs in the
// headless engine under every `nsh test --target`; the app it opens reports
// the target's platform. Keep this file free of product imports.
import { mount, Text, View, platform } from "nsh";

function NativeTargetProbe() {
  const facts = JSON.stringify({ os: platform.os, idiom: platform.idiom });
  return (
    <View>
      <Text testID="native-target-probe">{facts}</Text>
    </View>
  );
}

mount(NativeTargetProbe);
