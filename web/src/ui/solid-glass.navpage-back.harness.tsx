// NavPage official back-contract harness (sg-v2.13.0, PR #195):
// a two-page `NavStack` driven by the native back (`app.back()`) with
// `popOnBack`, `onBackPress` and `onDismiss` readouts. Mirrors the upstream
// `src/sg/kit/navpage-back.fixture.tsx`, consumed through the Keel kit barrel.
import { mount, signal, Text, View } from "nsh";
import { Button, createNavStack, NavPage, NavStack } from "./solid-glass";

const stack = createNavStack(["home", "detail"]);
const allow = signal(true);
const presses = signal(0);
const blocked = signal(0);
const dismisses = signal(0);

function Harness() {
  return (
    <View style={{ flex: 1, padding: 8, gap: 4 }}>
      <Text testID="navpage-routes">{stack.routes().join(",")}</Text>
      <Text testID="navpage-presses">{String(presses())}</Text>
      <Text testID="navpage-blocked">{String(blocked())}</Text>
      <Text testID="navpage-dismisses">{String(dismisses())}</Text>
      <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
        <Button testID="navpage-guard" label={allow() ? "Guard" : "Allow"} onPress={() => allow.set(!allow())} />
        <Button testID="navpage-push" label="Push" onPress={() => stack.push(`p${stack.routes().length + 1}`)} />
      </View>
      <View style={{ flex: 1 }}>
        <NavStack state={stack}>
          {(route) => (
            <NavPage
              testID="navpage-page"
              popOnBack={allow()}
              onBackPress={() => {
                presses.update((n) => n + 1);
                if (!allow()) blocked.update((n) => n + 1);
              }}
              onDismiss={() => dismisses.update((n) => n + 1)}
              header={
                <View style={{ height: 40, flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 8 }}>
                  <Text style={{ fontSize: 12.5 }}>{`Page ${route}`}</Text>
                </View>
              }
            >
              <View style={{ flex: 1, padding: 8 }}>
                <Text>{`Body ${route}`}</Text>
              </View>
            </NavPage>
          )}
        </NavStack>
      </View>
    </View>
  );
}

mount(Harness);
