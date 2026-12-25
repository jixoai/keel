// Evidence entry: the committed B4 board-view harness as an app root for
// `nsh package --target web src/embed/board-view.harness.tsx` cannot read the
// app manifest from the nested path, so this top-level root beside web/nsh.json
// is the one entry the capture script packages (same pattern as BoardStates.tsx). It lives beside web/nsh.json so packaging reads
// the real app manifest (id, theme, locales, host), and the scenario is passed
// by the capture script through `#nsh-params` / the page query (`?scenario=`).
import "./src/embed/board-view.harness";
