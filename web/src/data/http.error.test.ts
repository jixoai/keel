// The user-facing error sentence (issue #228 P2): a 503 whose detail already
// says the service is unavailable keeps one prefix, never two.
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { errorMessageOf, KeelApiError } from "./http";

test("503: an already-prefixed English detail is not wrapped twice", () => {
  setLocale("en");
  try {
    const error = new KeelApiError(503, "The service is temporarily unavailable.");
    expect(errorMessageOf(error)).toBe("The service is temporarily unavailable.");
    expect(errorMessageOf(error)).not.toContain("Service unavailable:");
    expect(errorMessageOf(new KeelApiError(503, "maintenance window"))).toBe(
      "Service unavailable: maintenance window",
    );
  } finally {
    setLocale("zh-CN");
  }
});

test("503: Chinese detail keeps one prefix", () => {
  setLocale("zh-CN");
  expect(errorMessageOf(new KeelApiError(503, "服务暂不可用，请稍后重试。"))).toBe("服务暂不可用，请稍后重试。");
  expect(errorMessageOf(new KeelApiError(503, "维护窗口"))).toBe("服务暂不可用：维护窗口");
});
