// Conversation Markdown body typography (issue #743).
//
// The assistant answer is the product's main reading body, so it aligns to the
// standard Chinese body scale (`typeScale.base`, 15px) instead of the 17px
// editorial `prose` role. Reasoning (`compact`) keeps the smaller secondary
// scale. One pure helper feeds both the root and paragraph styles of
// `MessageResponse`, so a revert to `prose` fails an automated assertion.
import { lineHeight, typeScale } from "../../ui/kit";

export interface MessageMarkdownTypography {
  readonly fontSize: number;
  readonly lineHeight: number;
}

export function messageMarkdownTypography(compact: boolean): MessageMarkdownTypography {
  if (compact) {
    return {
      fontSize: typeScale.caption,
      lineHeight: Math.round(typeScale.caption * lineHeight.relaxed),
    };
  }
  return {
    fontSize: typeScale.base,
    lineHeight: Math.round(typeScale.base * lineHeight.normal),
  };
}
