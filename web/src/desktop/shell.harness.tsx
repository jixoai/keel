// A released-app-shaped harness: the shell is installed before `mount`, as
// web/App.tsx does, and the root returns a plain view (the implicit main
// window).
import { mount, Text, View } from "nsh";
import { installDesktopShell } from "./shell";

installDesktopShell({ openLink: () => {}, invalidLink: () => {} });

function App() {
  return (
    <View>
      <Text>shell-harness</Text>
    </View>
  );
}
mount(App);
