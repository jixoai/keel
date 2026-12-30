import { mount, View } from "nsh";
import { LayerSpecimen } from "./layer-specimens";

/** Test subject: the real contained layer faces the main canvas card shows for
 * Dialog / AlertDialog / Sheet (no camera transform, one stage each). */
function LayerSpecimensHarness() {
  return <View testID="layer-specimens-root" style={{ gap: 12, padding: 12 }}>
    <LayerSpecimen entryId="Dialog" variantId="default" />
    <LayerSpecimen entryId="AlertDialog" variantId="default" />
    <LayerSpecimen entryId="Sheet" variantId="right" />
  </View>;
}

mount(LayerSpecimensHarness);
