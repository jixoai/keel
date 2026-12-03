// Header authentication — change keel-native-header-auth.
//
// The native shell no longer relies on cookies: every API request carries the
// human session bearer. The browser keeps the same transport (no cookie
// exchange, no CSRF).
import { expect, test } from "nsh/test";
import { KeelHttp, type FetchLike } from "./http";

const capture = () => {
  const seen: Array<Record<string, string>> = [];
  const fetchImpl: FetchLike = async (_input, init) => {
    seen.push((init?.headers ?? {}) as Record<string, string>);
    return new Response("{}", { status: 200, headers: { "content-type": "application/json" } });
  };
  return { seen, fetchImpl };
};

test("native absolute base sends the session bearer on every API request", async () => {
  const { seen, fetchImpl } = capture();
  const http = new KeelHttp("http://127.0.0.1:13750", fetchImpl);
  (http as unknown as { sessionToken: string }).sessionToken = "keel_sess_native";
  await http.request("/v1/ready");
  expect(seen[0].Authorization).toBe("Bearer keel_sess_native");
});

test("anonymous browser requests carry no Authorization header", async () => {
  const { seen, fetchImpl } = capture();
  const http = new KeelHttp("", fetchImpl);
  await http.request("/v1/ready");
  expect(seen[0].Authorization).toBeUndefined();
});
