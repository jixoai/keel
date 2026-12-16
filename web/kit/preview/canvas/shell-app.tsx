// Full-screen preview-only Shell / MultiLayers route: `?mode=shell`.
import { Text, UrlScheme, View, setColorScheme, windowSize } from "nsh";
import { Button } from "../../../src/ui/kit/components/button";
import { color, space, typeScale, weight } from "../../../src/ui/kit/tokens";
import { ShellPreview } from "../shell-preview";

export function ShellCanvasApp() {
  const parsed = new URL(UrlScheme.url() ?? "/", "http://local");
  const theme = parsed.searchParams.get("theme") === "light" ? "light" : "dark";
  const state = parsed.searchParams.get("state") ?? "default";
  const rawLayout = parsed.searchParams.get("layout");
  const layout = rawLayout === "desktop" || rawLayout === "mobile" ? rawLayout : "auto";
  setColorScheme(theme);
  return <View testID="shell-app-root" style={{ flex: 1, backgroundColor: color.background }}>
    <ShellPreview state={state} layout={layout} fullscreen />
  </View>;
}
