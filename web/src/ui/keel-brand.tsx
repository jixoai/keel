// 原始需求：#228 · 2026-12-12。Joined Keel 品牌几何在 shell 与 welcome 共用。
import { colorScheme, Image, platform, View } from "nsh";
import type { ImageAsset } from "nsh";
import { Icon } from "./icons";
import { color, iconSize } from "./kit";
import keelDark from "../../assets/brand/keel-dark.svg";
import keelLight from "../../assets/brand/keel-light.svg";

const assets = { light: keelLight, dark: keelDark } as unknown as Record<"light" | "dark", ImageAsset>;

export function KeelMark(props: { size: number; accessibilityLabel?: string }) {
  const scheme = () => colorScheme() === "dark" ? "dark" : "light";
  return (
    <View
      accessibilityLabel={props.accessibilityLabel}
      accessibilityElementsHidden={props.accessibilityLabel === undefined}
      style={{ width: props.size, height: props.size, flexShrink: 0, alignItems: "center", justifyContent: "center" }}
    >
      <If when={platform.idiom === "terminal"} else={
        <Image
          src={assets[scheme()]}
          accessibilityElementsHidden
          fadeDuration={0}
          style={{ width: "100%", height: "100%", objectFit: "contain" }}
        />
      }>
        <Icon name="layers" size={props.size > iconSize["2xl"] ? iconSize["2xl"] : iconSize.xl} tint={color.brand} />
      </If>
    </View>
  );
}
