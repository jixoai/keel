// A Markdown persona field shared by Bot creation and the 精灵 account tab.
//
// The web target edits Markdown in NSH's native RichEditor (`nsh/base`, no
// webview); terminal and native hosts fall back to the kit's Textarea. The
// value is always the Markdown text, so it is stored verbatim in a Role
// instruction.
import { cleanup, effect, platform, untracked, View } from "nsh";
import { createRichEditor, markdown, RichEditor, starterKit, type RichEditorSession } from "nsh/base";
import {
  Textarea,
  alpha,
  color,
  font,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
  box,
  corners,} from "../../ui/kit";

let session: RichEditorSession | null = null;
let writing = false;
const EMPTY_DOC = { type: "doc", content: [{ type: "paragraph" }] };

function editor(): RichEditorSession | null {
  if (platform.os !== "web" || platform.idiom === "terminal") return null;
  if (!session) session = createRichEditor({ plugins: [starterKit(), markdown()] });
  return session;
}

export function PersonaEditor(props: {
  value: () => string;
  onChange: (value: string) => void;
  placeholder: string;
  testID?: string;
  disabled?: boolean;
}) {
  const rich = editor();
  if (!rich) {
    return (
      <Textarea
        testID={props.testID ?? "persona-editor"}
        value={props.value()}
        onChange={props.onChange}
        placeholder={props.placeholder}
        accessibilityLabel={props.placeholder}
        rows={5}
        disabled={props.disabled === true}
      />
    );
  }
  effect(() => {
    const off = rich.on("update", () => {
      if (writing) return;
      props.onChange(rich.getMarkdown().replace(/\u200b/g, "").replace(/\n$/, ""));
    });
    cleanup(off);
  });
  effect(() => {
    const text = props.value();
    untracked(() => {
      if (writing) return;
      const current = rich.getMarkdown().replace(/\n+$/, "");
      if (current === text.replace(/\n+$/, "")) return;
      writing = true;
      rich.setContent(text ? text : EMPTY_DOC, text ? "markdown" : "json");
      writing = false;
    });
  });
  return (
    <View
      style={{
        borderWidth: 1,
        borderColor: color.input,
        borderRadius: radius.md, ...corners(),
        backgroundColor: color.field,
        paddingHorizontal: space.md,
        paddingVertical: space.sm,
        minHeight: box.preview,
      }}
    >
      <RichEditor
        editor={rich}
        editable={props.disabled !== true}
        testID={props.testID ?? "persona-editor"}
        accessibilityLabel={props.placeholder}
        placeholder={null}
        styles={{
          root: { minHeight: box.editor, backgroundColor: "transparent" },
          content: {
            paddingHorizontal: space.none,
            paddingVertical: space.none,
            fontSize: typeScale.base,
            lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
            color: color.foreground,
          },
          placeholder: { color: color.mutedForeground },
          caret: { backgroundColor: color.brand },
          selection: { backgroundColor: alpha(color.brand, 0.3) },
          nodes: {
            paragraph: {
              fontSize: typeScale.base,
              lineHeight: Math.round(typeScale.base * lineHeight.relaxed),
            },
            heading: { fontWeight: weight.semibold },
            bulletList: { paddingLeft: space.lg },
            orderedList: { paddingLeft: space.lg },
            blockquote: {
              borderLeftWidth: 2,
              borderLeftColor: color.border,
              paddingLeft: space.sm,
              color: color.mutedForeground,
            },
            codeBlock: {
              fontFamily: font.mono,
              backgroundColor: color.muted,
              borderRadius: radius.sm, ...corners(),
              paddingHorizontal: space.sm,
              paddingVertical: space.xs,
            },
          },
        }}
      />
    </View>
  );
}
