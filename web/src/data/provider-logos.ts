// The provider brand-logo catalog: one `providerId → asset` mapping for every
// surface that names a provider (the settings provider list, the model cards
// of the picker, the bot model picker). Unknown ids resolve to `undefined`,
// never to another vendor's mark: the component draws one neutral placeholder.
//
// Source: the drawings are normalized from the MIT-licensed SVG files of
// `@lobehub/icons-static-svg@1.107.0` (copyright LobeHub) into
// `web/assets/provider-logos/`: brand marks drop the upstream inline style and
// map the `1em` box to `24`, and the `-mono` entries are the source's single-ink
// mark recoloured to the theme foreground (see docs/PROVIDER-LOGOS.md). The
// brand marks themselves remain the trademarks
// of their owners and are used only to identify the provider the reader is
// configuring; there is no endorsement claim.
//
// Why not re-use zcode's assets: zcode bundles its provider marks as inline
// data URIs (and a few PNGs) inside the proprietary `app.asar`, with no
// redistribution grant in its THIRD-PARTY-NOTICES. Its mapping shape
// (`{light, dark}` per builtin logo key) is the model this file follows; the
// files are not copied.
import type { ImageAsset } from "nsh";
import openai from "../../assets/provider-logos/openai.svg";
import openaiDark from "../../assets/provider-logos/openai-dark.svg";
import anthropic from "../../assets/provider-logos/anthropic.svg";
import anthropicDark from "../../assets/provider-logos/anthropic-dark.svg";
import google from "../../assets/provider-logos/google.svg";
import deepseek from "../../assets/provider-logos/deepseek.svg";
import moonshot from "../../assets/provider-logos/moonshot.svg";
import moonshotDark from "../../assets/provider-logos/moonshot-dark.svg";
import zhipu from "../../assets/provider-logos/zhipu.svg";
import dashscope from "../../assets/provider-logos/dashscope.svg";
import volcengine from "../../assets/provider-logos/volcengine.svg";
import openrouter from "../../assets/provider-logos/openrouter.svg";
import siliconflow from "../../assets/provider-logos/siliconflow.svg";
import ollama from "../../assets/provider-logos/ollama.svg";
import ollamaDark from "../../assets/provider-logos/ollama-dark.svg";
import lmstudio from "../../assets/provider-logos/lmstudio.svg";
import lmstudioDark from "../../assets/provider-logos/lmstudio-dark.svg";

/** The appearance a logo is drawn for. A `mono` entry ships two inks. */
export type ProviderLogoScheme = "light" | "dark";

/** The size role a surface picks; the numbers stay in `ProviderLogo`'s tokens. */
export type ProviderLogoSize = "sm" | "md" | "lg";

export interface ProviderLogoEntry {
  /** The vendor's readable name, for docs and accessibility. */
  readonly name: string;
  /** The light-scheme asset (brand colours, or the mono mark's dark ink). */
  readonly light: ImageAsset;
  /** The dark-scheme asset (`light` itself for brand-coloured marks). */
  readonly dark: ImageAsset;
  /** `brand` keeps the vendor's colours; `mono` is the source's single-ink mark. */
  readonly kind: "brand" | "mono";
  /** The pinned source file the drawing came from. */
  readonly source: string;
  /** The licence the source publishes the drawing under. */
  readonly license: "MIT";
}

/** The catalog. Keys are the document's provider ids, lower case. */
export const PROVIDER_LOGOS: Readonly<Record<string, ProviderLogoEntry>> = {
  openai: {
    name: "OpenAI",
    light: openai,
    dark: openaiDark,
    kind: "mono",
    source: "@lobehub/icons-static-svg@1.107.0/icons/openai.svg",
    license: "MIT",
  },
  anthropic: {
    name: "Anthropic",
    light: anthropic,
    dark: anthropicDark,
    kind: "mono",
    source: "@lobehub/icons-static-svg@1.107.0/icons/anthropic.svg",
    license: "MIT",
  },
  google: {
    name: "Google Gemini",
    light: google,
    dark: google,
    kind: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/gemini-color.svg",
    license: "MIT",
  },
  deepseek: {
    name: "DeepSeek",
    light: deepseek,
    dark: deepseek,
    kind: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/deepseek-color.svg",
    license: "MIT",
  },
  moonshot: {
    name: "Moonshot · Kimi",
    light: moonshot,
    dark: moonshotDark,
    kind: "mono",
    source: "@lobehub/icons-static-svg@1.107.0/icons/moonshot.svg",
    license: "MIT",
  },
  zhipu: {
    name: "Zhipu · GLM",
    light: zhipu,
    dark: zhipu,
    kind: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/zhipu-color.svg",
    license: "MIT",
  },
  dashscope: {
    name: "Alibaba DashScope",
    light: dashscope,
    dark: dashscope,
    kind: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/alibabacloud-color.svg",
    license: "MIT",
  },
  volcengine: {
    name: "Volcengine Ark",
    light: volcengine,
    dark: volcengine,
    kind: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/volcengine-color.svg",
    license: "MIT",
  },
  openrouter: {
    name: "OpenRouter",
    light: openrouter,
    dark: openrouter,
    kind: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/openrouter-color.svg",
    license: "MIT",
  },
  siliconflow: {
    name: "SiliconFlow",
    light: siliconflow,
    dark: siliconflow,
    kind: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/siliconcloud-color.svg",
    license: "MIT",
  },
  ollama: {
    name: "Ollama",
    light: ollama,
    dark: ollamaDark,
    kind: "mono",
    source: "@lobehub/icons-static-svg@1.107.0/icons/ollama.svg",
    license: "MIT",
  },
  lmstudio: {
    name: "LM Studio",
    light: lmstudio,
    dark: lmstudioDark,
    kind: "mono",
    source: "@lobehub/icons-static-svg@1.107.0/icons/lmstudio.svg",
    license: "MIT",
  },
};

/** Ids that are accepted as the same vendor. Exact, lower-case matches only:
 * a provider named after a *protocol* (`openai-compatible`) is not OpenAI. */
export const PROVIDER_LOGO_ALIASES: Readonly<Record<string, string>> = {
  "google-gemini": "google",
  gemini: "google",
  "moonshot-ai": "moonshot",
  "moonshot-kimi": "moonshot",
  kimi: "moonshot",
  zhipuai: "zhipu",
  "zhipu-ai": "zhipu",
  bigmodel: "zhipu",
  glm: "zhipu",
  alibaba: "dashscope",
  "alibaba-cloud": "dashscope",
  alibabacloud: "dashscope",
  "alibaba-model-studio": "dashscope",
  "volcengine-ark": "volcengine",
  ark: "volcengine",
  "open-router": "openrouter",
  "silicon-cloud": "siliconflow",
  siliconcloud: "siliconflow",
  "lm-studio": "lmstudio",
  lm_studio: "lmstudio",
};

/** Presets with no public, licensed mark of their own: a relay's brand is not
 * another vendor's brand, so these keep the neutral placeholder. The list is
 * explicit (and tested) so a new preset cannot silently fall into it. */
export const PROVIDER_LOGOS_UNBRANDED: readonly string[] = ["apikeyfan", "wandapi"];

/** Own-property read: an inherited `Object.prototype` name (`constructor`,
 * `toString`, `__proto__`, …) is not a catalog or alias entry. */
function ownValue<T>(map: Readonly<Record<string, T>>, key: string): T | undefined {
  return Object.hasOwn(map, key) ? map[key] : undefined;
}

/** Resolve an id (or one of its aliases) to the catalog key, lower case. */
export function providerLogoKeyOf(providerId: string | null | undefined): string | undefined {
  const id = providerId?.trim().toLowerCase();
  if (!id) return undefined;
  if (ownValue(PROVIDER_LOGOS, id) !== undefined) return id;
  return ownValue(PROVIDER_LOGO_ALIASES, id);
}

/** The catalog entry for a provider id, or `undefined` (draw the placeholder). */
export function providerLogoEntryOf(providerId: string | null | undefined): ProviderLogoEntry | undefined {
  const key = providerLogoKeyOf(providerId);
  return key === undefined ? undefined : ownValue(PROVIDER_LOGOS, key);
}

/** The asset a surface draws for this provider and appearance. */
export function providerLogoAssetOf(
  providerId: string | null | undefined,
  scheme: ProviderLogoScheme,
): { key: string; entry: ProviderLogoEntry; asset: ImageAsset } | undefined {
  const key = providerLogoKeyOf(providerId);
  if (key === undefined) return undefined;
  const entry = ownValue(PROVIDER_LOGOS, key);
  if (entry === undefined) return undefined;
  return { key, entry, asset: scheme === "dark" ? entry.dark : entry.light };
}
