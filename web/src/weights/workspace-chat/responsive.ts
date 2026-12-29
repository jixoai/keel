// Domain-local viewport helper for the chat Weights (issue #717). The books
// shell helper lives under a screen module; a Weight may not import screens, so
// the breakpoint fact is repeated here (same 767px phone ceiling). This is an
// intentional domain-local copy of the books-screen helper; keep both in sync
// if the phone ceiling ever changes.
import { windowSize } from "nsh";

export const CHAT_MOBILE_MAX_PX = 767;
export const isMobile = (): boolean => windowSize().width <= CHAT_MOBILE_MAX_PX;
