// The failed-turn copy: a machine sentence becomes a human one, and the raw
// provider text survives only as the banner's detail.
import { expect, test } from "nsh/test";
import { turnErrorCopy } from "./turn-error";
import { setLocale } from "nsh/i18n";

// These cases pin the Chinese product vocabulary; the UI follows the
// interface language, so the file fixes it before asserting literals.
setLocale("zh-CN");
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
test("turnErrorCopy: 鉴权/服务端各有可行动的摘要", () => {
  expect(turnErrorCopy("upstream 401: invalid api key").summary).toBe(
    "模型服务拒绝了这次请求（401），请检查密钥或权限。",
  );
  expect(turnErrorCopy("upstream 503: overloaded").summary).toBe("模型服务暂时不可用（503），稍后重试。");
  expect(turnErrorCopy("upstream 504: gateway timeout").summary).toBe("模型服务暂时不可用（504），稍后重试。");
});
test("turnErrorCopy: 只有模型/上游上下文的超时才说模型超时", () => {
  for (const raw of [
    "upstream request timed out after 60s",
    "provider timeout: no headers",
    "model request deadline exceeded",
  ]) {
    const copy = turnErrorCopy(raw);
    expect(copy.summary).toBe("模型服务响应超时，稍后重试。");
    expect(copy.detail).toBe(raw);
  }
});
test("turnErrorCopy: 非模型超时走通用摘要，不误报也不建议重试模型", () => {
  for (const raw of [
    "OAuth callback timed out",
    "timeout waiting for board message",
    "handoff: drain deadline exceeded",
    'hooks: command hook "deploy" timeout',
    "stdio write deadline",
    "request timed out after 60s",
  ]) {
    const copy = turnErrorCopy(raw);
    expect(copy.summary).toBe("这次操作超时，未完成。");
    expect(copy.summary).not.toContain("模型");
    expect(copy.summary).not.toContain("重试");
    expect(copy.detail).toBe(raw);
  }
});
test("turnErrorCopy: store 的「重试失败：」前缀不挡住人话化", () => {
  const raw = "重试失败：upstream 429: rate limit exceeded (retry-after 30s)";
  const copy = turnErrorCopy(raw);
  expect(copy.summary).toBe("模型服务限流，约 30 秒后可重试。");
  expect(copy.detail).toBe(raw);
});
test("turnErrorCopy: 真实后端的 transport/agent 前缀先剥离再分类", () => {
  for (const raw of [
    "transport: upstream 429: rate limit exceeded (retry-after 30s)",
    "agent: model turn failed: transport: upstream 429: rate limit exceeded (retry-after 30s)",
    "重试失败：transport: upstream 429: rate limit exceeded (retry-after 30s)",
    "provider: 429: rate limit exceeded (retry-after 30s)",
  ]) {
    const copy = turnErrorCopy(raw);
    expect(copy.summary).toBe("模型服务限流，约 30 秒后可重试。");
    expect(copy.detail).toBe(raw);
  }
  // Connect retries can exhaust without a body.
  const bare = turnErrorCopy("transport: upstream 429");
  expect(bare.summary).toBe("模型服务限流，稍后重试。");
  expect(bare.detail).toBe("transport: upstream 429");
});
test("turnErrorCopy: 模型侧流/传输超时归为模型服务超时", () => {
  for (const raw of [
    "stream idle timeout",
    "idle timeout: no data received",
    "content stall timeout",
    "transport: deadline exceeded: context deadline exceeded",
    "read error: transport: deadline exceeded: context deadline exceeded",
    "transport: network timeout: dial tcp 10.0.0.1:443: i/o timeout",
  ]) {
    const copy = turnErrorCopy(raw);
    expect(copy.summary).toBe("模型服务响应超时，稍后重试。");
    expect(copy.detail).toBe(raw);
  }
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
