// The one ThemeToggle used by the canvas Chrome and the Playground modal.
import { Button } from "../../src/ui/kit/components/button";

export function ThemeToggle(props: { theme: "dark" | "light"; onToggle: () => void; testID?: string }) {
  const isDark = () => props.theme === "dark";
  return <Button
    testID={props.testID}
    size="sm"
    variant="ghost"
    icon={isDark() ? "moon" : "sun"}
    label={`主题 ${isDark() ? "深色" : "浅色"}`}
    accessibilityLabel={`切换主题，当前${isDark() ? "深色" : "浅色"}`}
    onPress={props.onToggle}
  />;
}
