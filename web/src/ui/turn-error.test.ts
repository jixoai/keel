// The failed-turn copy: a machine sentence becomes a human one, and the raw
// provider text survives only as the banner's detail.
import { expect, test } from "nsh/test";
import { turnErrorCopy } from "./turn-error";

const RAW = "upstream 429: rate limit exceeded (retry-after 30s)";

test("turnErrorCopy: 限流原文变成人话，原文只留在详情", () => {
  const copy = turnErrorCopy(RAW);
  expect(copy.summary).toBe("模型服务限流，约 30 秒后可重试。");
  expect(copy.summary).not.toContain("upstream");
  expect(copy.summary).not.toContain("retry-after");
  expect(copy.detail).toBe(RAW);
});

test("turnErrorCopy: 无 retry-after 的限流不编造秒数", () => {
  const copy = turnErrorCopy("upstream 429: rate limit exceeded");
  expect(copy.summary).toBe("模型服务限流，稍后重试。");
  expect(copy.detail).toBe("upstream 429: rate limit exceeded");
});

test("turnErrorCopy: 鉴权/服务端/超时各有可行动的摘要", () => {
  expect(turnErrorCopy("upstream 401: invalid api key").summary).toBe(
    "模型服务拒绝了这次请求（401），请检查密钥或权限。",
  );
  expect(turnErrorCopy("upstream 503: overloaded").summary).toBe("模型服务暂时不可用（503），稍后重试。");
  expect(turnErrorCopy("upstream 504: gateway timeout").summary).toBe("模型服务暂时不可用（504），稍后重试。");
  expect(turnErrorCopy("request timed out after 60s").summary).toBe("模型服务响应超时，稍后重试。");
});

test("turnErrorCopy: 未知错误原文就是摘要，不重复到详情", () => {
  const copy = turnErrorCopy("provider returned an unexpected stop reason");
  expect(copy.summary).toBe("provider returned an unexpected stop reason");
  expect(copy.detail).toBe("");
});

test("turnErrorCopy: 空错误有人话兜底", () => {
  const copy = turnErrorCopy("   ");
  expect(copy.summary).toBe("模型调用没有完成，稍后重试。");
  expect(copy.detail).toBe("");
});
