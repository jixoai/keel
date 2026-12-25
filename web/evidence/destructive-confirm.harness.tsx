// Evidence-only entry for change keel-ui-sg-migration-slice2 (batch 2B-1).
// It shows the destructive Button facade inside its real container: an open
// kit AlertDialog confirm (AlertDialog itself is not migrated in 2B-1). Never
// shipped: no product module imports it.
import { mount, View } from "nsh";
import { restoreAppearance } from "../src/ui/appearance";
import { AlertDialog } from "../src/ui/kit";
import { color } from "../src/ui/kit/tokens";

function Harness() {
  return (
    <View testID="destructive-dialog-screen" style={{ flex: 1, backgroundColor: color.background }}>
      <AlertDialog
        testID="facade-confirm-dialog"
        open
        destructive
        title="Delete provider?"
        description="This removes the provider and every model it defines. The confirmation is the destructive Button face."
        confirmLabel="Delete provider"
        cancelLabel="Cancel"
        onConfirm={() => undefined}
        onCancel={() => undefined}
      />
    </View>
  );
}

void restoreAppearance();
mount(Harness);
