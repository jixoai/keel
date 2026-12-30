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
import { openUrl, reduceMotion, View } from "nsh";
import { TextView } from "nsh/base";
import { store } from "../../data/store";
import { color, font, lineHeight, radius, space, typeScale } from "../../ui/kit";
import { chatMarkdown } from "./chat-markdown";
import { createDerivedController } from "./runtime";
import { machine as messageResponseMachine, messageResponseStateOf, type MessageResponseState } from "./message-markdown.machine";
import { messageMarkdownTypography } from "./message-markdown-typography";

export { messageMarkdownTypography } from "./message-markdown-typography";
export type { MessageMarkdownTypography } from "./message-markdown-typography";

/** A fenced block's built-in copy action (the label is its accessible name
 * and its visible face on targets without a pointer). */
const CODE_ACTIONS = [{ id: "copy", label: "复制代码" }];

/** Only real external targets leave the app; `#anchor` and any other scheme
 * stay reported, as `TextView`'s default. `mailto:` is in `nsh.json`'s
 * `openUrl.schemes`, and a failure is surfaced rather than swallowed. */
export const isExternalUrl = (url: string) => /^(?:https?:|mailto:)/i.test(url);

/** Open a link outside the app. No app for the scheme and a denied capability
 * are both reported to the reader instead of vanishing (the same feedback the
 * settings surfaces give). */
function openExternal(url: string) {
  void openUrl(url).then(
    (result) => {
      if (!result.opened) store.flash({ tone: "danger", text: `没有应用能打开链接：${url}` });
    },
    (error: unknown) => {
      store.flash({
        tone: "danger",
        text: `无法打开链接：${error instanceof Error ? error.message : String(error)}`,
      });
    },
  );
}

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
        animationName: reduceMotion() ? undefined : "pulse",
        animationDuration: reduceMotion() ? 0 : 900,
        animationIterationCount: reduceMotion() ? undefined : "infinite",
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
  // The Weight's streaming/settled state is derived through its pure machine
  // by the domain controller; render reads controller.state().
  const controller = createDerivedController(messageResponseMachine, () =>
    messageResponseStateOf({ streaming: props.streaming === true }),
  );
  const state = (): MessageResponseState => controller.state();
  const streaming = () => state() === "streaming";
  // The body scale (15px standard body, 13px compact reasoning) and its
  // rounded leading come from the one pure helper, issue #743.
  const bodyTypography = () => messageMarkdownTypography(props.compact === true);
  const scale = () => bodyTypography().fontSize;
  const textLine = () => bodyTypography().lineHeight;
  return (
    <TextView
      testID={props.testID}
      markdown={chatMarkdown(props.text, { streaming: streaming() })}
      // `math` keeps TextView's default (true): `$…$` rendered under the old
      // raw-TextView path and must not regress to literal text here.
      options={{ streaming: streaming(), html: true }}
      selectable
      codeBlockActions={CODE_ACTIONS}
      streamingCaret={streaming() ? <StreamCaret /> : undefined}
      onLinkPress={({ url }) => {
        if (isExternalUrl(url)) openExternal(url);
      }}
      styles={{
        root: {
          fontSize: scale(),
          lineHeight: textLine(),
          color: props.compact ? color.mutedForeground : color.foreground,
        },
        paragraph: { fontSize: scale(), lineHeight: textLine() },
        heading1: { fontSize: typeScale["2xl"], lineHeight: Math.round(typeScale["2xl"] * lineHeight.tight) },
        heading2: { fontSize: typeScale.xl, lineHeight: Math.round(typeScale.xl * lineHeight.tight) },
        heading3: { fontSize: typeScale.lg, lineHeight: Math.round(typeScale.lg * lineHeight.tight) },
        heading4: { fontSize: typeScale.base, lineHeight: Math.round(typeScale.base * lineHeight.snug) },
        heading5: { fontSize: typeScale.base, lineHeight: Math.round(typeScale.base * lineHeight.snug) },
        heading6: { fontSize: typeScale.caption, lineHeight: Math.round(typeScale.caption * lineHeight.snug) },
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
