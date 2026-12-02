// The media gateway's base resolution (change keel-native-shell, task 4.1).
//
// The request path is unchanged; only the origin it starts from is per launch.
// No network is touched here: `mediaUrl` is pure and `setMediaBase` is the
// harness seam.
import { expect, test } from "nsh/test";
import { DEFAULT_NATIVE_API_BASE } from "./native-origin";
import { mediaUrl, setMediaBase } from "./media";

test("media URL: the web page keeps the same-origin path", () => {
  expect(mediaUrl("/v1/media/capabilities", "")).toBe("/v1/media/capabilities");
  expect(mediaUrl("/v1/media/images/generate", "")).toBe("/v1/media/images/generate");
});

test("media URL: the native shell prefixes the absolute kernel origin", () => {
  expect(mediaUrl("/v1/media/capabilities", DEFAULT_NATIVE_API_BASE)).toBe(
    `${DEFAULT_NATIVE_API_BASE}/v1/media/capabilities`,
  );
  expect(mediaUrl("/v1/media/audio/speech", "http://127.0.0.1:13751")).toBe(
    "http://127.0.0.1:13751/v1/media/audio/speech",
  );
});

test("media base seam: a harness override wins; empty restores the launch base", () => {
  // The launch base in tests is "" (same-origin), so both states are relative;
  // the override pins the harness's synthetic origin exactly as before.
  setMediaBase("http://keel.test/");
  expect(mediaUrl("/v1/media/capabilities")).toBe("http://keel.test/v1/media/capabilities");
  setMediaBase("");
  expect(mediaUrl("/v1/media/capabilities")).toBe("/v1/media/capabilities");
});
