// Evidence-only entry: mount the chat Markdown/turn harness (its `running`
// scenario phases reproduce Owner #759's streaming state: a running turn with a
// tool card, committed text and an equal streaming preview) so the packaged web
// host can screenshot it at 1280/390 dark/light. Never part of the shipped app.
// The phase is passed by the capture script through the `#nsh-params` JSON
// script element (`host.params`).
import "./src/screens/message-markdown.harness";
