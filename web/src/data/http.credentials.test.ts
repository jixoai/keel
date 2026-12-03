// Native loopback credentials — change keel-native-csrf-error-copy.
//
// The native shell's document origin is not the API origin, so `same-origin`
// drops the auth and CSRF cookies and every write answers 403. The transport
// must use `include` for an absolute base; a browser page keeps same-origin.
import { expect, test } from "nsh/test";
import { KeelHttp, type FetchLike } from "./http";

const capture = () => {
  const seen: Array<"omit" | "same-origin" | "include" | undefined> = [];
  const fetchImpl: FetchLike = async (_input, init) => {
    seen.push(init?.credentials);
    return new Response("{}", { status: 200, headers: { "content-type": "application/json" } });
  };
  return { seen, fetchImpl };
};

test("native absolute base sends cookies on every API request", async () => {
  const { seen, fetchImpl } = capture();
  const http = new KeelHttp("http://127.0.0.1:13750", fetchImpl);
  await http.request("/v1/ready");
  expect(seen).toEqual(["include"]);
});

test("relative web base keeps the same-origin default", async () => {
  const { seen, fetchImpl } = capture();
  const http = new KeelHttp("", fetchImpl);
  await http.request("/v1/ready");
  expect(seen).toEqual(["same-origin"]);
});
