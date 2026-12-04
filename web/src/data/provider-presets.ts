// The Add Provider preset catalog (change keel-provider-add-ux).
//
// This is BUNDLED data: Keel ships this file and never fetches a partner feed
// in this change. The schema follows the behaviour Magpie's add sheet reads
// (commit a436878, MIT): a preset names a service, one or more regions, the
// page where a key is made and the one-line note the sheet shows. No HTML,
// CSS or JS from Magpie is copied.
//
// Boundary: partner/sponsor sync needs an owned data source and a paid-listing
// decision from the Owner; until then the third-party group is labelled
// 第三方中转 and nothing here claims a sponsorship. No preset carries a
// credential value or a credential reference.
//
// The catalog is also the pure-function surface for the add flow: search,
// section grouping, region resolution, endpoint normalization, unique ids and
// pasted-import parsing. It performs no IO and holds no state.
import type { IconName } from "../ui/icons";

/** The document's protocol vocabulary (modelcfg). */
export type PresetApiType =
  | "openai-chat-completions"
  | "openai-responses"
  | "anthropic-messages";

export type PresetKind = "vendor" | "relay" | "local";

/** One endpoint choice of a preset; the first is the default. */
export interface ProviderPresetRegion {
  id: string;
  name: string;
  apiType: PresetApiType;
  baseUrl: string;
  /** Where this region's keys are made, when it differs from the preset. */
  keysUrl?: string;
  /** Where this region's docs/home page is, when it differs. */
  website?: string;
  /** What this region is, in a few words (China/Global/Pay as you go). */
  note?: string;
  /** Model ids this region recommends; the add flow preselects them when the
   * probe returns them (or when the region has no live list). */
  models?: string[];
}

export interface ProviderPreset {
  /** Stable document id; never changes meaning once published. */
  id: string;
  name: string;
  kind: PresetKind;
  /** A monochrome icon from the app's lucide vocabulary. */
  icon: IconName;
  /** One line under the name, in the reader's words. */
  note: string;
  website?: string;
  keysUrl?: string;
  regions: ProviderPresetRegion[];
  /** Recommended model ids for every region that does not override them. */
  models?: string[];
  /** A local server: the document declares `access.type` in ("none"). */
  noKey?: boolean;
  /** The key field's placeholder, when it says more than a generic key. */
  keyHint?: string;
}

export interface PresetGroup {
  kind: PresetKind;
  title: string;
  hint: string;
}

/** The groups the browse step renders, in order. */
export const PRESET_GROUPS: PresetGroup[] = [
  { kind: "vendor", title: "服务商", hint: "模型厂商的官方 API" },
  { kind: "relay", title: "第三方中转", hint: "一把密钥接入多家模型" },
  { kind: "local", title: "本机", hint: "在这台机器上运行的服务" },
];

/** The bundled catalog. Entries are ordered within each group as listed. */
export const PROVIDER_PRESETS: ProviderPreset[] = [
  {
    id: "openai",
    name: "OpenAI",
    kind: "vendor",
    icon: "spark",
    note: "GPT 系列官方 API",
    website: "https://platform.openai.com",
    keysUrl: "https://platform.openai.com/api-keys",
    regions: [
      {
        id: "global",
        name: "Global",
        apiType: "openai-responses",
        baseUrl: "https://api.openai.com/v1",
        models: ["gpt-5.4"],
      },
    ],
    models: ["gpt-5.4"],
  },
  {
    id: "anthropic",
    name: "Anthropic",
    kind: "vendor",
    icon: "brain",
    note: "Claude 官方 Messages API",
    website: "https://www.anthropic.com",
    keysUrl: "https://console.anthropic.com/settings/keys",
    regions: [
      {
        id: "global",
        name: "Global",
        apiType: "anthropic-messages",
        baseUrl: "https://api.anthropic.com",
        models: ["claude-sonnet-5"],
      },
    ],
    models: ["claude-sonnet-5"],
  },
  {
    id: "google",
    name: "Google Gemini",
    kind: "vendor",
    icon: "spark",
    note: "Gemini 的 OpenAI 兼容端点",
    website: "https://ai.google.dev",
    keysUrl: "https://aistudio.google.com/apikey",
    regions: [
      {
        id: "global",
        name: "Global",
        apiType: "openai-chat-completions",
        baseUrl: "https://generativelanguage.googleapis.com/v1beta/openai",
        models: ["gemini-flash-3"],
      },
    ],
    models: ["gemini-flash-3"],
  },
  {
    id: "deepseek",
    name: "DeepSeek",
    kind: "vendor",
    icon: "brain",
    note: "DeepSeek 官方 API",
    website: "https://www.deepseek.com",
    keysUrl: "https://platform.deepseek.com/api_keys",
    regions: [
      {
        id: "global",
        name: "Global",
        apiType: "openai-chat-completions",
        baseUrl: "https://api.deepseek.com/v1",
        models: ["deepseek-v4.1-flash"],
      },
    ],
    models: ["deepseek-v4.1-flash"],
  },
  {
    id: "moonshot",
    name: "Moonshot · Kimi",
    kind: "vendor",
    icon: "moon",
    note: "Kimi 的 OpenAI 兼容 API",
    website: "https://platform.moonshot.cn",
    keysUrl: "https://platform.moonshot.cn/console/api-keys",
    regions: [
      {
        id: "cn",
        name: "China",
        apiType: "openai-chat-completions",
        baseUrl: "https://api.moonshot.cn/v1",
        note: "中国区账号",
        keysUrl: "https://platform.moonshot.cn/console/api-keys",
        models: ["kimi-k3"],
      },
      {
        id: "global",
        name: "Global",
        apiType: "openai-chat-completions",
        baseUrl: "https://api.moonshot.ai/v1",
        note: "全球区账号",
        keysUrl: "https://platform.moonshot.ai/console/api-keys",
        models: ["kimi-k3"],
      },
    ],
    models: ["kimi-k3"],
  },
  {
    id: "zhipu",
    name: "Zhipu · GLM",
    kind: "vendor",
    icon: "spark",
    note: "GLM 系列的官方开放平台",
    website: "https://open.bigmodel.cn",
    keysUrl: "https://open.bigmodel.cn/usercenter/apikeys",
    regions: [
      {
        id: "global",
        name: "Global",
        apiType: "openai-chat-completions",
        baseUrl: "https://open.bigmodel.cn/api/paas/v4",
        models: ["glm-5.4"],
      },
    ],
    models: ["glm-5.4"],
  },
  {
    id: "dashscope",
    name: "Alibaba DashScope",
    kind: "vendor",
    icon: "layers",
    note: "Qwen 系列的通义千问兼容端点",
    website: "https://www.alibabacloud.com/product/model-studio",
    keysUrl: "https://dashscope.console.aliyun.com/apiKey",
    regions: [
      {
        id: "cn",
        name: "北京",
        apiType: "openai-chat-completions",
        baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1",
        note: "中国内地",
        models: ["qwen4-max"],
      },
      {
        id: "intl",
        name: "Singapore",
        apiType: "openai-chat-completions",
        baseUrl: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
        note: "国际站",
        models: ["qwen4-max"],
      },
    ],
    models: ["qwen4-max"],
  },
  {
    id: "volcengine",
    name: "Volcengine Ark",
    kind: "vendor",
    icon: "layers",
    note: "火山方舟的豆包与第三方模型",
    website: "https://www.volcengine.com/product/ark",
    keysUrl: "https://console.volcengine.com/ark",
    regions: [
      {
        id: "cn",
        name: "北京",
        apiType: "openai-chat-completions",
        baseUrl: "https://ark.cn-beijing.volces.com/api/v3",
        models: ["doubao-seed-2.1-pro"],
      },
    ],
    models: ["doubao-seed-2.1-pro"],
  },
  {
    id: "openrouter",
    name: "OpenRouter",
    kind: "relay",
    icon: "layers",
    note: "一把密钥路由到多家模型",
    website: "https://openrouter.ai",
    keysUrl: "https://openrouter.ai/keys",
    regions: [
      {
        id: "global",
        name: "Global",
        apiType: "openai-chat-completions",
        baseUrl: "https://openrouter.ai/api/v1",
        models: ["openrouter/auto"],
      },
    ],
    models: ["openrouter/auto"],
  },
  {
    id: "siliconflow",
    name: "SiliconFlow",
    kind: "relay",
    icon: "activity",
    note: "聚合多家开源与闭源模型",
    website: "https://siliconflow.cn",
    keysUrl: "https://cloud.siliconflow.cn/account/ak",
    regions: [
      {
        id: "cn",
        name: "China",
        apiType: "openai-chat-completions",
        baseUrl: "https://api.siliconflow.cn/v1",
        note: "中国区",
        models: ["deepseek-v4.1-flash"],
      },
      {
        id: "global",
        name: "Global",
        apiType: "openai-chat-completions",
        baseUrl: "https://api.siliconflow.com/v1",
        note: "国际区",
        models: ["deepseek-v4.1-flash"],
      },
    ],
    models: ["deepseek-v4.1-flash"],
  },
  {
    id: "apikeyfan",
    name: "APIKEY.FAN",
    kind: "relay",
    icon: "shield",
    note: "企业级 AI 中转",
    website: "https://apikey.fan",
    keysUrl: "https://apikey.fan",
    regions: [
      {
        id: "main",
        name: "Default",
        apiType: "openai-chat-completions",
        baseUrl: "https://api.apikey.fan/v1",
        models: ["claude-sonnet-5"],
      },
    ],
    models: ["claude-sonnet-5"],
  },
  {
    id: "wandapi",
    name: "WandAPI",
    kind: "relay",
    icon: "wifi",
    note: "企业级 AI 网关",
    website: "https://wandapi.ai",
    keysUrl: "https://wandapi.ai",
    regions: [
      {
        id: "global",
        name: "Global",
        apiType: "openai-chat-completions",
        baseUrl: "https://api.wandapi.ai/v1",
        models: ["gpt-5.4"],
      },
    ],
    models: ["gpt-5.4"],
  },
  {
    id: "ollama",
    name: "Ollama",
    kind: "local",
    icon: "terminal",
    note: "本机运行的 Ollama",
    website: "https://ollama.com",
    noKey: true,
    keyHint: "本机服务通常不需要密钥",
    regions: [
      {
        id: "local",
        name: "本机",
        apiType: "openai-chat-completions",
        baseUrl: "http://localhost:11434/v1",
        models: ["llama3.2"],
      },
    ],
    models: ["llama3.2"],
  },
  {
    id: "lmstudio",
    name: "LM Studio",
    kind: "local",
    icon: "terminal",
    note: "LM Studio 的本地服务",
    website: "https://lmstudio.ai",
    noKey: true,
    keyHint: "本机服务通常不需要密钥",
    regions: [
      {
        id: "local",
        name: "本机",
        apiType: "openai-chat-completions",
        baseUrl: "http://localhost:1234/v1",
        models: ["local-model"],
      },
    ],
    models: ["local-model"],
  },
];

export function presetById(id: string, presets: readonly ProviderPreset[] = PROVIDER_PRESETS): ProviderPreset | undefined {
  const wanted = id.trim();
  return presets.find((preset) => preset.id === wanted);
}

export function defaultRegionOf(preset: ProviderPreset): ProviderPresetRegion {
  return preset.regions[0];
}

export function regionOf(
  preset: ProviderPreset,
  regionId: string,
): ProviderPresetRegion {
  return preset.regions.find((region) => region.id === regionId) ?? preset.regions[0];
}

/** The recommended models of one preset region (region first, then preset). */
export function presetModelsOf(
  preset: ProviderPreset,
  region: ProviderPresetRegion,
): string[] {
  return [...(region.models ?? preset.models ?? [])];
}

/** The page a key is made on: the region's, else the preset's. */
export function presetKeysUrl(
  preset: ProviderPreset,
  region?: ProviderPresetRegion,
): string | undefined {
  return region?.keysUrl ?? preset.keysUrl;
}

export function presetWebsite(
  preset: ProviderPreset,
  region?: ProviderPresetRegion,
): string | undefined {
  return region?.website ?? preset.website;
}

/** The host a tile shows, without a scheme or path. */
export function endpointHost(baseUrl: string): string {
  const text = baseUrl.trim().replace(/^[a-z][a-z0-9+.-]*:\/\//i, "");
  return text.split("/")[0] ?? "";
}

/** Search the catalog. Every whitespace-separated token must appear in the
 * name, id, note, any region name/note/host, a recommended model id, or the
 * website host. Case-insensitive, order preserved. */
export function searchPresets(
  query: string,
  presets: readonly ProviderPreset[] = PROVIDER_PRESETS,
): ProviderPreset[] {
  const tokens = query
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean);
  if (tokens.length === 0) return [...presets];
  return presets.filter((preset) => {
    const haystack = [
      preset.name,
      preset.id,
      preset.note,
      preset.website ?? "",
      ...preset.regions.flatMap((region) => [
        region.name,
        region.note ?? "",
        endpointHost(region.baseUrl),
        region.website ?? "",
      ]),
      ...(preset.models ?? []),
      ...preset.regions.flatMap((region) => region.models ?? []),
    ]
      .join(" ")
      .toLowerCase();
    return tokens.every((token) => haystack.includes(token));
  });
}

export function presetsByKind(
  kind: PresetKind,
  presets: readonly ProviderPreset[] = PROVIDER_PRESETS,
): ProviderPreset[] {
  return presets.filter((preset) => preset.kind === kind);
}

/** The endpoint form used for duplicate detection: scheme + authority +
 * path, with the scheme/authority lower-cased, default ports removed, a
 * trailing slash removed, and query/fragment dropped. An input without a
 * scheme is compared as https. Empty stays empty (not a collision). */
export function normalizeEndpoint(raw: string): string {
  const text = raw.trim();
  if (!text) return "";
  const match = /^([a-z][a-z0-9+.-]*):\/\/?([^/?#]*)([^?#]*)/i.exec(text);
  let scheme: string;
  let authority: string;
  let path: string;
  if (match) {
    scheme = match[1].toLowerCase();
    authority = match[2].toLowerCase();
    path = match[3] ?? "";
  } else {
    scheme = "https";
    const slash = text.search(/[/?#]/);
    authority = (slash >= 0 ? text.slice(0, slash) : text).toLowerCase();
    path = slash >= 0 ? text.slice(slash).split(/[?#]/)[0] : "";
  }
  if (scheme === "https") authority = authority.replace(/:443$/, "");
  if (scheme === "http") authority = authority.replace(/:80$/, "");
  path = path.replace(/\/+$/, "");
  return `${scheme}://${authority}${path}`;
}

export interface EndpointOwner {
  id: string;
  name: string;
}

/** The provider that already declares this endpoint, excluding `exceptId`
 * (the provider being edited or the current draft). */
export function endpointConflict(
  providers: readonly { id: string; name?: string; baseUrl: string }[],
  baseUrl: string,
  exceptId?: string,
): EndpointOwner | null {
  const wanted = normalizeEndpoint(baseUrl);
  if (!wanted) return null;
  for (const provider of providers) {
    if (exceptId !== undefined && provider.id === exceptId) continue;
    if (normalizeEndpoint(provider.baseUrl) === wanted) {
      return { id: provider.id, name: provider.name?.trim() || provider.id };
    }
  }
  return null;
}

/** Turn arbitrary text into a document-safe provider id. */
export function providerIdFromText(raw: string): string {
  const cleaned = raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, "-")
    .replace(/^[^a-z0-9]+/, "")
    .replace(/-+/g, "-")
    .replace(/[-.]+$/, "");
  return cleaned.slice(0, 64);
}

/** A non-colliding id: `base`, else `base-2`, `base-3`, …; a copy asks for
 * `base-copy`, then `base-copy-2`. */
export function uniqueProviderId(
  base: string,
  taken: readonly string[],
  suffix?: string,
): string {
  const set = new Set(taken.map((id) => id.trim()));
  const root = providerIdFromText(base) || "provider";
  const first = suffix ? providerIdFromText(`${root}-${suffix}`) || `${root}-${suffix}` : root;
  if (!set.has(first)) return first;
  for (let index = 2; index < 1000; index += 1) {
    const candidate = `${first}-${index}`;
    if (!set.has(candidate)) return candidate;
  }
  return `${first}-${Date.now()}`;
}

export const PROVIDER_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

export function isProviderIdValid(id: string): boolean {
  return PROVIDER_ID_PATTERN.test(id.trim());
}

// ---- pasted import --------------------------------------------------------

export interface ImportedProviderRow {
  id: string;
  name?: string;
  baseUrl: string;
  apiType: string;
  credential: string;
  modelIds: string[];
  /** The original object, with unknown keys preserved for the document. */
  provider: Record<string, unknown>;
}

export interface ProviderImportResult {
  rows: ImportedProviderRow[];
  errors: string[];
}

const asRecord = (value: unknown): Record<string, unknown> =>
  value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};

const API_TYPES = new Set<string>([
  "openai-chat-completions",
  "openai-responses",
  "anthropic-messages",
]);

/** The shape the document validator accepts for `api.baseUrl`: an absolute
 * http(s) URL without whitespace. Surrounding whitespace is trimmed by the
 * parser, so an id/URL with it cannot slip into preview and fail on save. */
export const PROVIDER_BASE_URL_PATTERN = /^https?:\/\/[^\s]+$/i;

/** Parse pasted provider JSON: one provider object, an array, or a document
 * with `providers`. Only the provider array is read; selection/rules in a
 * pasted document are ignored (this flow appends providers). Validation here
 * is shape-only; the caller also checks ids against the live document. */
export function parseProviderImport(text: string): ProviderImportResult {
  const errors: string[] = [];
  const trimmed = text.trim();
  if (!trimmed) return { rows: [], errors: ["粘贴的 JSON 不能为空"] };
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed) as unknown;
  } catch (error) {
    return {
      rows: [],
      errors: [`不是合法的 JSON：${error instanceof Error ? error.message : String(error)}`],
    };
  }
  let candidates: unknown[];
  if (Array.isArray(parsed)) {
    candidates = parsed;
  } else if (Array.isArray(asRecord(parsed).providers)) {
    candidates = asRecord(parsed).providers as unknown[];
  } else if (typeof asRecord(parsed).id === "string") {
    candidates = [parsed];
  } else {
    return {
      rows: [],
      errors: ["需要一个 provider 对象、一个 provider 数组，或带 providers 数组的文档"],
    };
  }
  if (candidates.length === 0) return { rows: [], errors: ["没有可导入的 provider"] };
  const rows: ImportedProviderRow[] = [];
  const seen = new Set<string>();
  candidates.forEach((candidate, index) => {
    const label = `第 ${index + 1} 个`;
    if (!candidate || typeof candidate !== "object" || Array.isArray(candidate)) {
      errors.push(`${label}不是对象`);
      return;
    }
    const provider = { ...(candidate as Record<string, unknown>) };
    const id = typeof provider.id === "string" ? provider.id.trim() : "";
    if (!id) {
      errors.push(`${label}缺少 id`);
      return;
    }
    if (!isProviderIdValid(id)) {
      errors.push(`${label}的 id「${id}」只能包含字母、数字、点、下划线和连字符`);
      return;
    }
    if (seen.has(id)) {
      errors.push(`${label}的 id「${id}」在导入内容里重复`);
      return;
    }
    const api = asRecord(provider.api);
    const apiType = typeof api.type === "string" ? api.type.trim() : "";
    const baseUrl = typeof api.baseUrl === "string" ? api.baseUrl.trim() : "";
    if (!API_TYPES.has(apiType)) {
      errors.push(`${label}（${id}）的 api.type 必须是 openai-chat-completions、openai-responses 或 anthropic-messages`);
      return;
    }
    if (!baseUrl) {
      errors.push(`${label}（${id}）缺少 api.baseUrl`);
      return;
    }
    if (!PROVIDER_BASE_URL_PATTERN.test(baseUrl)) {
      errors.push(`${label}（${id}）的 api.baseUrl 必须是 http:// 或 https:// 开头且不含空白`);
      return;
    }
    const access = asRecord(provider.access);
    const accessType = typeof access.type === "string" ? access.type.trim() : "";
    const env = typeof access.env === "string" ? access.env.trim() : "";
    const ref = typeof access.ref === "string" ? access.ref.trim() : "";
    if (accessType !== "none" && !env && !ref) {
      errors.push(`${label}（${id}）的 access 需要 env 或 ref（本机无密钥服务用 type: "none"）`);
      return;
    }
    const modelIds = Array.isArray(provider.modelIds)
      ? provider.modelIds.map((model) => String(model).trim()).filter(Boolean)
      : [];
    // The preview's id is the trimmed one, so the saved row must carry the same
    // value: the server rejects surrounding whitespace on identifiers.
    provider.id = id;
    provider.api = { ...api, baseUrl };
    if (Array.isArray(provider.modelIds)) provider.modelIds = modelIds;
    seen.add(id);
    const credential = ref
      ? ref.startsWith("secret:") || ref.startsWith("env:")
        ? ref
        : `secret:${ref}`
      : env
        ? `env:${env}`
        : "";
    rows.push({
      id,
      name: typeof provider.name === "string" && provider.name.trim() ? provider.name.trim() : undefined,
      baseUrl,
      apiType,
      credential,
      modelIds,
      provider,
    });
  });
  return { rows, errors };
}
