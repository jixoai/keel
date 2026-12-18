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

test("English errors drop a Chinese server detail", () => {
  setLocale("en");
  try {
    expect(errorMessageOf(new KeelApiError(500, "服务暂时没有响应"))).toBe("Request failed (HTTP 500).");
    expect(errorMessageOf(new KeelApiError(503, "维护窗口"))).toBe("Service unavailable");
    expect(errorMessageOf(new KeelApiError(403, "缺少权限", [], undefined, undefined, { requiredKey: "audit.read" }))).toBe(
      "Permission denied: audit.read",
    );
    // An English detail is still useful and stays.
    expect(errorMessageOf(new KeelApiError(500, "upstream timed out"))).toContain("upstream timed out");
    // A frontend-owned Chinese sentence is UI copy, not a server detail: the
    // English locale must not replace it (work-navigation regression).
    expect(errorMessageOf(new Error("项目读取失败"))).toBe("项目读取失败");
  } finally {
    setLocale("zh-CN");
  }
});

test("503: Chinese detail keeps one prefix", () => {
  setLocale("zh-CN");
  expect(errorMessageOf(new KeelApiError(503, "服务暂不可用，请稍后重试。"))).toBe("服务暂不可用，请稍后重试。");
  expect(errorMessageOf(new KeelApiError(503, "维护窗口"))).toBe("服务暂不可用：维护窗口");
});
