// Evidence entry: the committed board harness as an app root for
// `nsh package --target web`. It lives beside web/nsh.json so packaging reads
// the real app manifest (id, theme, locales, host), and the state scenario is
// passed by the capture script through `#nsh-params` (`host.params.scenario`).
import "./src/screens/board/harness";
