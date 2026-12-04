// Message Markdown — the conversation's one assistant-text renderer.
//
// The live partial and the committed segment both mount here: same component,
// same `chatMarkdown` normalization, same options. The only difference is the
// streaming flag (parser behavior + caret). That is what keeps the commit
// from re-wrapping or restyling the answer.
//
// Structure follows shadcn AI Elements' `Response`: a selectable Markdown
// body with code blocks that carry their own copy action and links that open
// outside the app. `TextView` supplies the blocks, syntax highlighting and
// copy behavior; this module supplies the chat normalization, the theme
// tokens and the streaming caret.
import { openUrl, View } from "nsh";
import { TextView } from "nsh/base";
import { color, font, lineHeight, radius, space, typeScale } from "../ui/kit";
import { chatMarkdown } from "./chat-markdown";

/** A fenced block's built-in copy action (the label is its accessible name
 * and its visible face on targets without a pointer). */
const CODE_ACTIONS = [{ id: "copy", label: "复制代码" }];

/** Only real external targets leave the app; `#anchor` and any other scheme
 * stay reported, as `TextView`'s default. */
export const isExternalUrl = (url: string) => /^(?:https?:|mailto:)/i.test(url);

/** The streaming caret: a 2px token bar that pulses where the text arrives.
 * `TextView` takes it as an element, so it stays a decoration, not a second
 * message component. */
function StreamCaret() {
  return (
    <View
      style={{
        width: space.xxs,
        height: typeScale.lg,
        marginLeft: space.xxs,
        borderRadius: radius.pill,
        backgroundColor: color.brand,
        animationName: "pulse",
        animationDuration: 900,
        animationIterationCount: "infinite",
      }}
    />
  );
}

export function MessageResponse(props: {
  text: string;
  streaming?: boolean;
  /** The reasoning body renders at the smaller secondary scale. */
  compact?: boolean;
  testID?: string;
}) {
  const streaming = () => props.streaming === true;
  const scale = () => (props.compact ? typeScale.sm : typeScale.base);
  const textLine = () => Math.round(scale() * (props.compact ? lineHeight.relaxed : lineHeight.normal));
  return (
    <TextView
      testID={props.testID}
      markdown={chatMarkdown(props.text, streaming())}
      options={{ streaming: streaming(), math: false, html: true }}
      selectable
      codeBlockActions={CODE_ACTIONS}
      streamingCaret={streaming() ? <StreamCaret /> : undefined}
      onLinkPress={({ url }) => {
        if (isExternalUrl(url)) void openUrl(url).catch(() => undefined);
      }}
      styles={{
        root: {
          fontSize: scale(),
          lineHeight: textLine(),
          color: props.compact ? color.mutedForeground : color.foreground,
        },
        paragraph: { fontSize: scale(), lineHeight: textLine() },
        code: {
          fontFamily: font.mono,
          color: props.compact ? color.mutedForeground : color.foreground,
          backgroundColor: color.muted,
        },
        codeBlockCode: {
          fontFamily: font.mono,
          fontSize: typeScale.caption,
          lineHeight: Math.round(typeScale.caption * lineHeight.normal),
          color: color.foreground,
        },
        link: { color: color.link },
        tableCell: { fontSize: typeScale.caption, lineHeight: Math.round(typeScale.caption * lineHeight.normal) },
      }}
    />
  );
}
