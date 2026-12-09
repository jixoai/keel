// The settings surface's availability vocabulary, as pure functions: which
// issues mean "this provider cannot authenticate", whether a model executes,
// and the reader's words for a server issue.
//
// Why it lives here and not in the screen: the server's shapes are the fact.
// `internal/servicehost/models.go` keeps a complete provider `Executable: true`
// when its credential cannot be resolved; it appends an issue on
// `access.env`/`access.ref`/`access` and forces `Selectable: false` on the
// provider and its models. Reading only `Executable` therefore calls a model
// "可执行" while the server would refuse it. These rules are pinned by tests
// built from the server's own message samples.
import type { ModelView, ProviderView, SettingsIssue } from "./contract";

/** Fields the server uses for a credential-resolution failure. `access` is
 * the "no reference at all" case; `access.env`/`access.ref` name a declared
 * reference that failed. */
const CREDENTIAL_FIELD = /^access(\.(env|ref))?$/;

/** Whether a resolved row belongs to a family the picker offers. `decision`
 * endpoints execute but open no session, which is why their `selectable` is
 * false without any credential problem. */
const SESSION_FAMILIES = new Set(["llm", "realtime", "image", "video", "tts", "stt", ""]);

export function isSessionFamily(providerType: string | undefined): boolean {
  return SESSION_FAMILIES.has(providerType ?? "");
}

/** The first credential-resolution issue among the lists, or undefined. */
export function credentialIssueOf(
  ...lists: Array<readonly SettingsIssue[] | undefined>
): SettingsIssue | undefined {
  for (const issues of lists) {
    for (const issue of issues ?? []) {
      if (CREDENTIAL_FIELD.test(issue.field ?? "")) return issue;
    }
  }
  return undefined;
}

/** The reference/name a credential issue names, from the server's spellings:
 * `access.env (NAME) …`, `access.ref (NAME) …`, `secret reference (NAME) …`
 * (the fixture/old shape) and the server's normalized `secret reference
 * <ref> names the tenant secret "NAME" …` (models.go credentialIssue). */
const credentialNameOf = (issue: SettingsIssue): string => {
  const message = issue.message ?? "";
  const env = /access\.env \(([^)]+)\)/.exec(message);
  if (env) return env[1];
  const paren = /(?:access\.ref|secret reference) \(([^)]+)\)/.exec(message);
  if (paren) return paren[1];
  const normalized = /secret reference ([^ ]+) names the tenant secret "([^"]+)"/.exec(message);
  if (normalized) return normalized[1];
  const ref = /access\.ref ([^)]+) /i.exec(message);
  return ref ? ref[1].trim() : "";
};

/** The reader's words for a credential issue. Branches on the server's field
 * first (the real messages are `access.env (NAME) is not set …`,
 * `access.env (NAME) is set but empty`, `secret reference (…) …`), then falls
 * back to the raw text rather than inventing a guess. */
export function credentialIssueCopy(issue: SettingsIssue): string {
  const field = issue.field ?? "";
  const message = issue.message ?? "";
  const name = credentialNameOf(issue);
  if (field === "access.env") {
    if (/is set but empty/i.test(message)) {
      return name
        ? `环境变量 ${name} 已设置为空值；空值不会被其它来源替代。`
        : "凭据环境变量已设置为空值；空值不会被其它来源替代。";
    }
    // Only the missing-variable sentence is translated; an unrecognised
    // message keeps the server's own text.
    if (!/is not set/i.test(message)) return message;
    if (/no tenant secret storage/i.test(message)) {
      return name
        ? `没有找到环境变量 ${name}；本部署未启用租户密钥存储，也没有配置全局 API Key。`
        : "本部署未启用租户密钥存储，也没有配置全局 API Key。";
    }
    return name
      ? `没有找到环境变量 ${name}；也没有同名租户密钥或全局 API Key。`
      : "没有找到凭据环境变量；也没有同名租户密钥或全局 API Key。";
  }
  if (field === "access.ref") {
    if (/not a secret reference/i.test(message)) {
      return "凭据引用格式不对：需要 ${NAME}、env:NAME 或 secret:NAME。";
    }
    // The env-shaped reference kinds (`env:FOO`, `${FOO}`) fail with the same
    // sentence: the reference names an environment variable, not a secret.
    const unresolvedEnv = /names the environment variable "([^"]+)", which is not set in this process/.exec(message);
    if (unresolvedEnv) {
      return name
        ? `密钥引用 ${name} 指向的环境变量 ${unresolvedEnv[1]} 没有设置。`
        : `凭据引用指向的环境变量 ${unresolvedEnv[1]} 没有设置。`;
    }
    // The reference kinds fail with "names the tenant secret …" (no storage,
    // not stored) or a resolver reason naming the reference; anything else is
    // passed through untouched.
    if (
      !/names the tenant secret|no tenant secret storage|not found|not stored|does not exist|cannot be resolved/i.test(
        message,
      )
    ) {
      return message;
    }
    if (/no tenant secret storage/i.test(message)) {
      return name
        ? `密钥引用 ${name} 无法解析：本部署未启用租户密钥存储。`
        : "密钥引用无法解析：本部署未启用租户密钥存储。";
    }
    if (/not stored/i.test(message)) {
      return name
        ? `密钥引用 ${name} 无法解析：租户没有存储这个密钥。`
        : "密钥引用无法解析：租户没有存储这个密钥。";
    }
    return name ? `密钥引用 ${name} 无法解析。` : "密钥引用无法解析。";
  }
  if (field === "access") {
    // Only the two known server reasons are translated; an unknown `access`
    // message keeps the server's own text.
    if (/the provider declares no access reference and no API key is configured/i.test(message)) {
      return "Provider 没有写凭据引用，也没有配置全局 API Key。";
    }
    if (/access environment variable name or secret reference is required/i.test(message)) {
      return "Provider 没有写凭据：需要环境变量名或密钥引用。";
    }
    return message;
  }
  // An unknown credential message keeps its raw form: never a fabricated
  // translation.
  return message;
}

/** The endpoint issue's copy, independent of the credential fields: the server
 * reports `api.baseUrl` "base URL is required" (resolver.go), and this sentence
 * was translated before the credential branch moved the endpoint case away
 * from non-access fields. */
export function endpointIssueCopy(issue: SettingsIssue): string | null {
  return /base[ _-]?url|endpoint/i.test(issue.message ?? "")
    ? "Provider 的接口地址没有通过校验。"
    : null;
}

/** Text for any settings issue: a credential issue is translated, an endpoint
 * issue gets its own sentence, and everything else keeps the server's own
 * text (validation issues are already specific field paths). */
export function issueCopy(issue: SettingsIssue): string {
  if (CREDENTIAL_FIELD.test(issue.field ?? "")) return credentialIssueCopy(issue);
  return endpointIssueCopy(issue) ?? issue.message ?? "";
}

export type ModelAvailability = {
  label: "可执行" | "未验证" | "不可执行";
  variant: "success" | "secondary" | "warning";
  /** Why it is not executable, in the reader's words; absent otherwise. */
  reason?: string;
};

/** One model's execution fact, from the server's flags and issues.
 *
 * Order matters:
 *  1. disabled / incomplete model config → 不可执行;
 *  2. the provider itself is incomplete (`provider.executable === false`:
 *     a missing API base URL or an unusable access declaration) → 不可执行.
 *     The server computes provider and model completeness independently, so a
 *     fully-described model can carry `executable: true` under an incomplete
 *     provider; `ProviderViews()` keeps the model, and the card must not
 *     advertise it while the provider badge says 不可用;
 *  3. a credential-resolution issue (provider or row) → 不可执行 — the server
 *     leaves `Executable` true here, so this branch is what keeps an
 *     unauthenticated model out of 可执行;
 *  4. complete + enabled → 可执行 (a decision endpoint is executable but not
 *     selectable by design, so `selectable` is not the test);
 *  5. no execution fact → 未验证.
 */
export function modelAvailability(
  model: ModelView | undefined,
  provider?: ProviderView | undefined,
): ModelAvailability {
  if (!model) return { label: "未验证", variant: "secondary" };
  if (model.enabled === false || model.executable === false) {
    return { label: "不可执行", variant: "warning" };
  }
  const credential = credentialIssueOf(provider?.issues, model.issues);
  if (credential) {
    return {
      label: "不可执行",
      variant: "warning",
      reason: `缺少可用凭据：${credentialIssueCopy(credential)}`,
    };
  }
  // The provider and its models are resolved independently: an incomplete
  // provider (`api.baseUrl` missing, an unusable access declaration) keeps a
  // fully-described model `executable: true` in `ProviderViews`, so this check
  // is what stops the row from claiming 可执行 under a 不可用 provider badge.
  if (provider?.executable === false) {
    return {
      label: "不可执行",
      variant: "warning",
      reason: "Provider 的配置不完整（接口地址或凭据声明没有通过校验）。",
    };
  }
  if (model.enabled === true && model.executable === true) {
    return { label: "可执行", variant: "success" };
  }
  return { label: "未验证", variant: "secondary" };
}

/** A provider's status from the same facts: `已配置` means complete *and*
 * authenticatable here (the server's `ProvidersExecutable` rule); a credential
 * issue is `不可用` however complete the rest of the config is. A provider the
 * registry does not return is `不可用` too: the settings document can load
 * while `/v1/providers` fails, and the cards must not claim a row the server
 * never resolved. */
export function providerAvailability(provider: ProviderView | undefined): {
  label: "已配置" | "不可用";
  variant: "success" | "destructive";
  reason?: string;
} {
  if (!provider) return { label: "不可用", variant: "destructive" };
  const credential = credentialIssueOf(provider.issues);
  if (credential) {
    return {
      label: "不可用",
      variant: "destructive",
      reason: credentialIssueCopy(credential),
    };
  }
  return provider.executable === false
    ? { label: "不可用", variant: "destructive" }
    : { label: "已配置", variant: "success" };
}
