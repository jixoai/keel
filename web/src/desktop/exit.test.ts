// The tray quit's host request — change keel-desktop-exit (issue #75).
//
// The plan resolver is pure: a browser page, a TUI and a hostless developer
// run must never post the exit, and a native launch must target this host's
// origin with this launch's token. The request itself is pinned for status and
// failure handling (it must never throw into the quit path).
import { expect, test } from "nsh/test";
import {
  EXIT_REQUEST_TIMEOUT_MS,
  EXIT_TOKEN_ENV,
  EXIT_TOKEN_HEADER,
  desktopExitPlan,
  quitAfterHostRequest,
  requestDesktopExit,
} from "./exit";

const TOKEN = "0123456789abcdef0123456789abcdef";

/** A native launch: no host module, a desktop platform, an env bridge. */
const native = (env?: Record<string, string>) =>
  desktopExitPlan({ hostAvailable: false, platformOs: "macos", env });

/** A fetch double recording one call and answering status. */
const fetching = (status: number, calls: Array<{ url: string; init?: RequestInit }>) => {
  return async (url: string, init?: RequestInit) => {
    calls.push({ url, init });
    return { status } as Response;
  };
};

test("原生壳：托盘退出请求指向本机 origin 与本次启动的 token", () => {
  const plan = native({ KEEL_AGENT_URL: "http://127.0.0.1:13750", [EXIT_TOKEN_ENV]: TOKEN });
  expect(plan).toEqual({
    base: "http://127.0.0.1:13750",
    token: TOKEN,
    url: "http://127.0.0.1:13750/v1/runtime/shutdown",
  });
});

test("没有 origin 变量的启动不发请求（与 apiBase 的同一判定）", () => {
  // `resolveApiBase` keeps "" until the launcher names KEEL_AGENT_URL; a token
  // alone cannot address a host, so the quit falls back to the child watch.
  expect(native({ [EXIT_TOKEN_ENV]: TOKEN })).toBeNull();
});

test("页面宿主、web 平台、嵌入宿主与无 token 的启动都没有退出请求", () => {
  expect(desktopExitPlan({ hostAvailable: true, platformOs: "macos", env: { [EXIT_TOKEN_ENV]: TOKEN } })).toBeNull();
  expect(desktopExitPlan({ hostAvailable: false, platformOs: "web", env: { [EXIT_TOKEN_ENV]: TOKEN } })).toBeNull();
  expect(native({})).toBeNull();
  expect(native({ KEEL_AGENT_URL: "http://127.0.0.1:13750" })).toBeNull();
  expect(native({ [EXIT_TOKEN_ENV]: "   " })).toBeNull();
});

test("202 是唯一成功：其余状态一律视为未确认，调用方仍退出", async () => {
  const plan = native({ KEEL_AGENT_URL: "http://127.0.0.1:13750", [EXIT_TOKEN_ENV]: TOKEN });
  const calls: Array<{ url: string; init?: RequestInit }> = [];
  expect(await requestDesktopExit(plan, fetching(202, calls), 50)).toBe(true);
  expect(calls).toHaveLength(1);
  expect(calls[0].url).toBe("http://127.0.0.1:13750/v1/runtime/shutdown");
  expect(calls[0].init?.method).toBe("POST");
  const headers = calls[0].init?.headers as Record<string, string>;
  expect(headers[EXIT_TOKEN_HEADER]).toBe(TOKEN);

  for (const status of [200, 401, 403, 503]) {
    expect(await requestDesktopExit(plan, fetching(status, []), 50)).toBe(false);
  }
});

test("主机已死/不可达：请求在界内失败，不抛给退出流程", async () => {
  const plan = native({ KEEL_AGENT_URL: "http://127.0.0.1:13750", [EXIT_TOKEN_ENV]: TOKEN });
  const failing = async () => {
    throw new Error("ECONNREFUSED");
  };
  expect(await requestDesktopExit(plan, failing, 50)).toBe(false);
  // No plan at all is the browser/TUI path: nothing is attempted.
  expect(await requestDesktopExit(null, failing, 50)).toBe(false);
});

test("超时预算存在且短于用户可感知的卡顿", () => {
  expect(EXIT_REQUEST_TIMEOUT_MS).toBeGreaterThan(0);
  expect(EXIT_REQUEST_TIMEOUT_MS).toBeLessThanOrEqual(3000);
});

test("fetch 永不 settle：超时 abort 后返回 false，退出流程仍然调用 Application.quit", async () => {
  const plan = native({ KEEL_AGENT_URL: "http://127.0.0.1:13750", [EXIT_TOKEN_ENV]: TOKEN });
  let aborted = false;
  // The host accepted the connection but never answered: only the abort timer
  // can settle the request.
  const hanging = async (_url: string, init?: RequestInit) =>
    new Promise<Response>((_resolve, reject) => {
      init?.signal?.addEventListener("abort", () => {
        aborted = true;
        reject(new Error("aborted"));
      });
    });
  let quits = 0;
  const answered = await quitAfterHostRequest(plan, {
    request: (target) => requestDesktopExit(target, hanging, 25),
    quit: () => {
      quits++;
    },
  });
  expect(answered).toBe(false);
  expect(aborted).toBe(true);
  expect(quits).toBe(1);
});
