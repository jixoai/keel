// The API origin per launch — change keel-native-shell, task 4.1.
//
// The web page and every embedding host keep the relative base they always
// had; only the packaged native app (no host, not the web platform, the
// launcher's KEEL_AGENT_URL granted) gets an absolute one, because its fetch
// is NSURLSession and refuses relative URLs. No network is touched here: the
// resolver is pure.
import { expect, test } from "nsh/test";
import { DEFAULT_NATIVE_API_BASE, apiBase, isNativeShell, nativeShellFrom, resolveApiBase } from "./native-origin";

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

// ---- the native-shell signal (issue #189) ---------------------------------

test("原生壳判定只读启动事实：有 host、web 平台或没有启动变量的宿主都不是原生", () => {
  // A page host (the real web page) always answers calls.
  expect(
    nativeShellFrom({ hostAvailable: true, platformOs: "macos", env: { KEEL_AGENT_URL: "http://127.0.0.1:13750" } }),
  ).toBe(false);
  // The browser runtime is "web" even if a variable somehow exists.
  expect(
    nativeShellFrom({ hostAvailable: false, platformOs: "web", env: { KEEL_AGENT_URL: "http://127.0.0.1:13750" } }),
  ).toBe(false);
  // A TUI/headless launch has no launcher variable.
  expect(nativeShellFrom({ hostAvailable: false, platformOs: "macos", env: {} })).toBe(false);
});

test("原生壳判定只认启动契约：KEEL_AGENT_URL 授权（含空值回落到本机默认）", () => {
  expect(
    nativeShellFrom({ hostAvailable: false, platformOs: "macos", env: { KEEL_AGENT_URL: "http://127.0.0.1:13751" } }),
  ).toBe(true);
  expect(nativeShellFrom({ hostAvailable: false, platformOs: "macos", env: { KEEL_AGENT_URL: "" } })).toBe(true);
  // A malformed value still means the launcher granted the variable; the base
  // resolver falls back to the documented loopback default.
  expect(nativeShellFrom({ hostAvailable: false, platformOs: "macos", env: { KEEL_AGENT_URL: "/v1" } })).toBe(true);
});

test("用户可控输入从不进入原生判定：查询串/宿主参数/请求头都不在签名里", () => {
  // The function takes launch facts only. A query parameter, `host.params`,
  // `location`, or a request header cannot be passed as one: there is no such
  // input, and a browser page's own facts keep it false (previous test).
  const pageFacts = { hostAvailable: true, platformOs: "web", env: {} as Record<string, string> };
  expect(nativeShellFrom(pageFacts)).toBe(false);
  // The running test host is not native either, even though it is a desktop
  // platform: no host module and no launcher variable.
  expect(isNativeShell()).toBe(false);
  expect(apiBase()).toBe("");
});
