// The Collapsible face smoke subject (sg-v2.11.0, PR #186): renders the
// default `framed` disclosure and a `variant="bare"` disclosure inside a
// caller-owned Card so the smoke test can assert both faces' geometry
// (`framed` one panel face with a concentric row, `bare` no face and control
// radius row). A dedicated small harness keeps it clear of the full barrel
// harness, whose long vertical stack overflows the TUI viewport.
import { mount, Text, View } from "nsh";
import { Card, Collapsible } from "./solid-glass";

function SolidGlassCollapsibleFaces() {
  return (
    <View style={{ gap: 8 }}>
      <Collapsible
        open
        onOpenChange={() => {}}
        title="Framed smoke"
        icon="info"
        testID="smoke-collapsible-framed"
      >
        <Text>framed body</Text>
      </Collapsible>
      <Card testID="smoke-collapsible-host">
        <Collapsible
          variant="bare"
          open
          onOpenChange={() => {}}
          title="Bare smoke"
          icon="info"
          testID="smoke-collapsible-bare"
        >
          <Text>bare body</Text>
        </Collapsible>
      </Card>
    </View>
  );
}

mount(SolidGlassCollapsibleFaces);
