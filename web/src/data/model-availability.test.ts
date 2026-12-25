// The availability vocabulary against the server's own shapes (issue #126).
//
// `internal/servicehost/models.go` keeps a complete provider `Executable: true`
// when its credential cannot be resolved; it appends an issue on
// `access.env`/`access.ref`/`access` and forces `Selectable: false` on the
// provider and its models. The samples below are those messages verbatim, so a
// regression to "read the flag" fails here rather than only in a real tenant.
import { expect, test } from "nsh/test";
import type { ModelView, ProviderView } from "./contract";
import {
  credentialIssueCopy,
  credentialIssueOf,
  isSessionFamily,
  issueCopy,
  modelAvailability,
  providerAvailability,
} from "./model-availability";

const model = (overrides: Partial<ModelView> = {}): ModelView => ({
  providerId: "s2api",
  modelId: "deepseek-v4.1-flash",
  providerType: "llm",
  properties: { contextWindow: 128000 },
  options: { maxOutputTokens: { max: 8192 } },
  enabled: true,
  executable: true,
  selectable: true,
  ...overrides,
});

/** The server's provider view for a complete provider whose credential does
 * not resolve: still executable, still enabled, Selectable forced false. */
const providerWithoutCredential = (overrides: Partial<ProviderView> = {}): ProviderView => ({
  providerId: "s2api",
  name: "S2API",
  visibility: "visible",
  api: { type: "openai-chat-completions", baseUrl: "https://s2api.top/v1" },
  models: [model({ selectable: false })],
  issues: [
    {
      field: "access.env",
      message:
        'access.env (S2API_KEY) is not set in this process, no secret named "S2API_KEY" is stored for this tenant, and no API key is configured',
    },
  ],
  executable: true,
  selectable: false,
  ...overrides,
});

test("P1-1: 完整配置 + 凭据不可解析的模型不渲染 可执行", () => {
  // The old rule (flag only) called this 可执行 — the exact defect #126 filed.
  const row = model({ selectable: false });
  const provider = providerWithoutCredential({ models: [row] });
  expect(row.executable).toBe(true);
  expect(provider.executable).toBe(true);
  expect(modelAvailability(row, provider)).toMatchObject({
    label: "不可执行",
    variant: "warning",
  });
  expect(modelAvailability(row, provider).reason).toContain("S2API_KEY");
  // The provider badge answers the same fact.
  expect(providerAvailability(provider)).toMatchObject({ label: "不可用", variant: "destructive" });
});

test("P1-1: 行级凭据问题同样生效；未解析的模型仍是 未验证", () => {
  const rowIssue = model({
    issues: [{ field: "access.ref", message: "secret reference (s2api) is not declared" }],
  });
  expect(modelAvailability(rowIssue, { providerId: "s2api", executable: true })).toMatchObject({
    label: "不可执行",
  });
  // No row and no facts at all: unknown, never 可执行.
  expect(modelAvailability(undefined, undefined)).toMatchObject({ label: "未验证" });
  // A complete, credential-OK model is executable even when not selectable (a
  // decision endpoint is exactly that).
  const decision = model({ providerType: "decision", selectable: false });
  expect(modelAvailability(decision, { providerId: "s2api", executable: true })).toMatchObject({
    label: "可执行",
  });
  // A cancelled selection flag on its own is not a credential failure.
  expect(isSessionFamily("decision")).toBe(false);
});

test("P1-1: 禁用或配置不完整的模型仍按 不可执行", () => {
  expect(modelAvailability(model({ enabled: false }), { providerId: "s2api" })).toMatchObject({
    label: "不可执行",
  });
  expect(modelAvailability(model({ executable: false }), { providerId: "s2api" })).toMatchObject({
    label: "不可执行",
  });
});

test("P1-1: Provider 不完整时，其完整模型也不是 可执行（回归）", () => {
  // resolveProvider and resolveModel compute completeness independently: a
  // model can be fully described (`executable: true`) under a provider whose
  // `api.baseUrl` is missing or whose access declaration is unusable. The
  // server keeps the model in ProviderViews while ModelViews drops the
  // provider; the card must not advertise 可执行 under a 不可用 badge.
  const completeModel = model({ executable: true, enabled: true });
  const incompleteProvider = {
    providerId: "s2api",
    executable: false,
    issues: [{ field: "api.baseUrl", message: "base URL is required" }],
  } as ProviderView;
  expect(incompleteProvider.issues?.[0]?.field).toBe("api.baseUrl");
  // No credential issue in sight: the provider-completeness branch is the one
  // that must fire.
  expect(modelAvailability(completeModel, incompleteProvider)).toMatchObject({
    label: "不可执行",
    variant: "warning",
  });
  expect(modelAvailability(completeModel, incompleteProvider).reason).toContain("Provider 的配置不完整");
  // The documented exception survives: a decision endpoint is still 可执行
  // under a complete provider.
  const decision = model({ providerType: "decision", selectable: false });
  expect(modelAvailability(decision, { providerId: "s2api", executable: true })).toMatchObject({
    label: "可执行",
  });
  // A complete provider leaves the complete model 可执行.
  expect(modelAvailability(completeModel, { providerId: "s2api", executable: true })).toMatchObject({
    label: "可执行",
  });
});

test("P1-2: 服务端真实凭据消息给出中文主行，原始串留在详情", () => {
  const unset = {
    field: "access.env",
    message:
      'access.env (ANTHROPIC_API_KEY) is not set in this process, no secret named "ANTHROPIC_API_KEY" is stored for this tenant, and no API key is configured',
  };
  expect(credentialIssueCopy(unset)).toContain("ANTHROPIC_API_KEY");
  expect(credentialIssueCopy(unset)).toContain("没有找到环境变量");
  expect(credentialIssueCopy(unset)).not.toMatch(/is not set in this process/i);

  const empty = {
    field: "access.env",
    message: "access.env (S2API_KEY) is set but empty",
  };
  expect(credentialIssueCopy(empty)).toBe("环境变量 S2API_KEY 已设置为空值；空值不会被其它来源替代。");

  const noStorage = {
    field: "access.env",
    message:
      'access.env (S2API_KEY) is not set in this process and no API key is configured (this deployment has no tenant secret storage; KEEL_SECRET_KEY is not configured)',
  };
  expect(credentialIssueCopy(noStorage)).toContain("未启用租户密钥存储");

  const refMissing = {
    field: "access.ref",
    message: 'secret reference secret:s2api names the tenant secret "s2api", but this deployment has no tenant secret storage (KEEL_SECRET_KEY is not configured)',
  };
  expect(credentialIssueCopy(refMissing)).toContain("密钥引用");
  expect(credentialIssueCopy(refMissing)).toContain("未启用租户密钥存储");

  // env-shaped refs (`env:FOO` and `${FOO}`) are the same resolver sentence.
  const refEnv = {
    field: "access.ref",
    message:
      'secret reference (env:FOO) names the environment variable "FOO", which is not set in this process',
  };
  expect(credentialIssueCopy(refEnv)).toBe("密钥引用 env:FOO 指向的环境变量 FOO 没有设置。");
  const refBraced = {
    field: "access.ref",
    message:
      'secret reference (${FOO}) names the environment variable "FOO", which is not set in this process',
  };
  expect(credentialIssueCopy(refBraced)).toBe("密钥引用 ${FOO} 指向的环境变量 FOO 没有设置。");
  // The secret kind's other real reason: the tenant never stored the secret.
  expect(
    credentialIssueCopy({
      field: "access.ref",
      message: 'secret reference secret:s2api names the tenant secret "s2api", which is not stored for this tenant',
    }),
  ).toBe("密钥引用 secret:s2api 无法解析：租户没有存储这个密钥。");

  const badRef = {
    field: "access.ref",
    message: "access.ref (S2API) is not a secret reference (want ${NAME}, env:NAME or secret:NAME)",
  };
  expect(credentialIssueCopy(badRef)).toBe("凭据引用格式不对：需要 ${NAME}、env:NAME 或 secret:NAME。");

  const noAccess = {
    field: "access",
    message: "the provider declares no access reference and no API key is configured",
  };
  expect(credentialIssueCopy(noAccess)).toBe("Provider 没有写凭据引用，也没有配置全局 API Key。");
  // The access.type message (resolver.go:582) is the second known shape.
  expect(
    credentialIssueCopy({
      field: "access",
      message: "access environment variable name or secret reference is required",
    }),
  ).toBe("Provider 没有写凭据：需要环境变量名或密钥引用。");
  // `access` is only translated for those known shapes; an invented message
  // passes through, exactly like every other unknown credential message.
  expect(credentialIssueCopy({ field: "access", message: "something the server invented" })).toBe(
    "something the server invented",
  );

  // An unknown credential message is never translated into a guess.
  const unknown = { field: "access.env", message: "something the server invented" };
  expect(credentialIssueCopy(unknown)).toBe("something the server invented");
  // A non-credential issue keeps the server's own sentence.
  expect(issueCopy({ field: "properties.contextWindow", message: "contextWindow must be > 0" })).toBe(
    "contextWindow must be > 0",
  );
});

test("P1-2: 非 access 字段的 api.baseUrl 仍给出中文主行（回归）", () => {
  // The real issue: internal/modelcfg/resolver.go appends
  // `{Field: "api.baseUrl", Message: "base URL is required"}`. The endpoint
  // sentence must not depend on the credential branch (which only runs for
  // access.* fields).
  const endpoint = issueCopy({ field: "api.baseUrl", message: "base URL is required" });
  expect(endpoint).toBe("Provider 的接口地址没有通过校验。");
  // The raw server sentence stays available to the secondary line.
  expect(endpoint).not.toContain("base URL");
  // A credential message keeps its own translation, not the endpoint one.
  expect(issueCopy({ field: "access.env", message: "access.env (X) is set but empty" })).toContain(
    "已设置为空值",
  );
});

test("P1-1: 注册表没有该 Provider 行时是 不可用，不是 已配置（回归）", () => {
  // The settings document can load while /v1/providers fails; the provider
  // card then has no registry row. Base rendered 不可用 here.
  expect(providerAvailability(undefined)).toMatchObject({
    label: "不可用",
    variant: "destructive",
  });
  // An unknown row is not a credential-less row: no reason is invented.
  expect(providerAvailability(undefined).reason).toBe(undefined);
});

test("P1-1/P1-2: 只按字段识别凭据问题，不按英文单词猜", () => {
  expect(credentialIssueOf([{ field: "access.env", message: "x" }])?.field).toBe("access.env");
  expect(credentialIssueOf([{ field: "access.ref", message: "x" }])?.field).toBe("access.ref");
  expect(credentialIssueOf([{ field: "access", message: "x" }])?.field).toBe("access");
  expect(credentialIssueOf([{ field: "providers.anthropic.access", message: "x" }])).toBe(undefined);
  expect(credentialIssueOf([{ field: "model", message: "credential missing" }])).toBe(undefined);
});
