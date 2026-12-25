// The Bot identity mark's one rendering path (change keel-icon-image-storage).
//
// A stored image is the only writable avatar shape; a legacy text row renders
// its glyph and a mascot row keeps the built-in mark's letter fallback (this
// repository has no mascot asset to draw). The component does not compose a
// recipe from persisted fields.
import { Text } from "nsh";
import type { BotAvatar } from "../../data/identity";
import { Avatar, color, typeScale, weight } from "../../ui/kit";
import { StoredIcon } from "../../ui/stored-icon";

const letterOf = (name: string | undefined): string => {
  const trimmed = (name ?? "").trim();
  if (!trimmed) return "?";
  return [...trimmed][0] ?? "?";
};

/** The fallback glyph's scale: the token ladder follows the avatar's own step. */
const fallbackTextSize = (size: number) => (size <= 24 ? typeScale["2xs"] : typeScale.sm);

export function BotMark(props: { avatar?: BotAvatar; name?: string; size?: number }) {
  const size = props.size ?? 32;
  // NSH components run once: the name/avatar arrive after the detail read, so
  // the glyph must be read inside the render getter, not frozen in the body.
  const glyph = () => (props.avatar?.kind === "text" ? props.avatar.text : letterOf(props.name));
  const fallback = (
    <Avatar
      name={props.name}
      size={size}
      fallback={(
        <Text style={{ fontSize: fallbackTextSize(size), fontWeight: weight.medium, color: color.mutedForeground }}>
          {glyph()}
        </Text>
      )}
    />
  );
  if (props.avatar?.kind === "image") {
    return (
      <StoredIcon
        testID="bot-stored-avatar"
        fileId={props.avatar.fileId}
        size={size}
        shape="circle"
        accessibilityLabel={props.name ? `${props.name} 头像` : "Bot 头像"}
        fallback={fallback}
      />
    );
  }
  return fallback;
}
