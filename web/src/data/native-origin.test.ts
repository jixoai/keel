// The API origin per launch — change keel-native-shell, task 4.1.
//
// The web page and every embedding host keep the relative base they always
// had; only the packaged native app (no host, not the web platform, the
// launcher's KEEL_AGENT_URL granted) gets an absolute one, because its fetch
// is NSURLSession and refuses relative URLs. No network is touched here: the
// resolver is pure.
import { expect, test } from "nsh/test";
import { DEFAULT_NATIVE_API_BASE, apiBase, resolveApiBase } from "./native-origin";

/** A native shell: no host module, the macOS platform, an env bridge. */
const native = (env?: Record<string, string>) =>
  resolveApiBase({ hostAvailable: false, platformOs: "macos", env });

test("页面宿主与服务端同源：基址保持相对", () => {
  expect(resolveApiBase({ hostAvailable: true, platformOs: "web", env: {} })).toBe("");
  // A TUI host (or a test host) keeps its old relative base even if the
  // launcher exported the variable.
  expect(
    resolveApiBase({
      hostAvailable: true,
      platformOs: "macos",
      env: { KEEL_AGENT_URL: "http://127.0.0.1:13751" },
    }),
  ).toBe("");
});

test("原生壳读取 KEEL_AGENT_URL：绝对 http(s)，去掉末尾斜杠", () => {
  expect(native({ KEEL_AGENT_URL: " http://127.0.0.1:13751/ " })).toBe("http://127.0.0.1:13751");
  expect(native({ KEEL_AGENT_URL: "https://keel.example" })).toBe("https://keel.example");
});

test("原生壳的环境变量为空或不可用为绝对地址时回落到本地默认", () => {
  expect(native({ KEEL_AGENT_URL: "" })).toBe(DEFAULT_NATIVE_API_BASE);
  expect(native({ KEEL_AGENT_URL: "  " })).toBe(DEFAULT_NATIVE_API_BASE);
  // A relative or non-http value cannot carry an absolute request either.
  expect(native({ KEEL_AGENT_URL: "/v1" })).toBe(DEFAULT_NATIVE_API_BASE);
  expect(native({ KEEL_AGENT_URL: "file:///tmp/keel" })).toBe(DEFAULT_NATIVE_API_BASE);
});

test("没有启动变量或环境桥的宿主（测试/嵌入）保持相对基址", () => {
  expect(native({})).toBe("");
  expect(native({ PATH: "/usr/bin" })).toBe("");
  expect(resolveApiBase({ hostAvailable: false, platformOs: "macos", env: undefined })).toBe("");
});

test("测试宿主自身保持相对基址（不改测试行为）", () => {
  // Headless: no host, but the capability grants no env name. TUI/headed:
  // a host answers. Both keep the store's default transport same-origin.
  expect(apiBase()).toBe("");
});

test("浏览器页面即使没有 host 也不拨本机回环", () => {
  // nsh's wasm runtime reports an empty process.env; the web platform is the
  // guard that keeps a page with a broken host.js same-origin even if a
  // future build injected the variable.
  expect(resolveApiBase({ hostAvailable: false, platformOs: "web", env: {} })).toBe("");
  expect(
    resolveApiBase({
      hostAvailable: false,
      platformOs: "web",
      env: { KEEL_AGENT_URL: "http://127.0.0.1:13750" },
    }),
  ).toBe("");
});
