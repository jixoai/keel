// A released-app-shaped harness: the shell is installed before `mount`, as
// web/App.tsx does, and the root returns a plain view (the implicit main
// window). Two buttons drive the install/cleanup cycle so the leak test can
// prove the close-to-hide listener and the wired set go with the cleanup.
import { Button } from "../ui/kit";
import { mount, Text, View } from "nsh";
import { installDesktopShell } from "./shell";

let cleanup: () => void = () => {};
const install = () => {
  cleanup();
  cleanup = installDesktopShell({ openLink: () => {}, invalidLink: () => {} });
};
install();

function App() {
  return (
    <View>
      <Text>shell-harness</Text>
      <Button testID="shell-cleanup" label="cleanup-shell" onPress={() => cleanup()} />
      <Button testID="shell-reinstall" label="reinstall-shell" onPress={install} />
    </View>
  );
}
mount(App);
