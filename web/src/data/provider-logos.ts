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
// creator marks added for the models-json catalog (bytedance, cohere, meta,
// minimax, mistral, perplexity, stepfun, tencent, xai) were fetched from
// `https://models.jixoai.com/icons/<iconName>/vector.svg` (the models-json icon
// service), verified against the icon manifest's `sourceSha256`, and normalized
// the same way; the manifest records their LobeHub MIT provenance. Issue #710
// bundles the models-json icon pack (release v2026.12.29): `alibaba` becomes
// its own entry (it used to alias `dashscope`) and the 25 agent marks
// (claudecode, codex, geminicli, cursor, opencode, githubcopilot, cline,
// devin, windsurf, amp, antigravity, kimi, kilocode, kiro, qoder, qwen,
// roocode, trae, junie, commandcode, codebuddy, hermesagent, pi, zai, grok)
// are added from the same pack. The brand marks remain the trademarks of their
// owners and are used only to identify the provider the reader is configuring;
// there is no endorsement claim.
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
import bytedance from "../../assets/provider-logos/bytedance.svg";
import cohere from "../../assets/provider-logos/cohere.svg";
import meta from "../../assets/provider-logos/meta.svg";
import minimax from "../../assets/provider-logos/minimax.svg";
import mistral from "../../assets/provider-logos/mistral.svg";
import perplexity from "../../assets/provider-logos/perplexity.svg";
import stepfun from "../../assets/provider-logos/stepfun.svg";
import tencent from "../../assets/provider-logos/tencent.svg";
import xai from "../../assets/provider-logos/xai.svg";
import xaiDark from "../../assets/provider-logos/xai-dark.svg";
import claudecode from "../../assets/provider-logos/claudecode.svg";
import codex from "../../assets/provider-logos/codex.svg";
import geminicli from "../../assets/provider-logos/geminicli.svg";
import cursor from "../../assets/provider-logos/cursor.svg";
import cursorDark from "../../assets/provider-logos/cursor-dark.svg";
import opencode from "../../assets/provider-logos/opencode.svg";
import opencodeDark from "../../assets/provider-logos/opencode-dark.svg";
import githubcopilot from "../../assets/provider-logos/githubcopilot.svg";
import githubcopilotDark from "../../assets/provider-logos/githubcopilot-dark.svg";
import cline from "../../assets/provider-logos/cline.svg";
import clineDark from "../../assets/provider-logos/cline-dark.svg";
import devin from "../../assets/provider-logos/devin.svg";
import windsurf from "../../assets/provider-logos/windsurf.svg";
import windsurfDark from "../../assets/provider-logos/windsurf-dark.svg";
import amp from "../../assets/provider-logos/amp.svg";
import antigravity from "../../assets/provider-logos/antigravity.svg";
import antigravityDark from "../../assets/provider-logos/antigravity-dark.svg";
import kimi from "../../assets/provider-logos/kimi.svg";
import kilocode from "../../assets/provider-logos/kilocode.svg";
import kilocodeDark from "../../assets/provider-logos/kilocode-dark.svg";
import kiro from "../../assets/provider-logos/kiro.svg";
import qoder from "../../assets/provider-logos/qoder.svg";
import qwen from "../../assets/provider-logos/qwen.svg";
import roocode from "../../assets/provider-logos/roocode.svg";
import roocodeDark from "../../assets/provider-logos/roocode-dark.svg";
import trae from "../../assets/provider-logos/trae.svg";
import junie from "../../assets/provider-logos/junie.svg";
import commandcode from "../../assets/provider-logos/commandcode.svg";
import commandcodeDark from "../../assets/provider-logos/commandcode-dark.svg";
import codebuddy from "../../assets/provider-logos/codebuddy.svg";
import hermesagent from "../../assets/provider-logos/hermesagent.svg";
import hermesagentDark from "../../assets/provider-logos/hermesagent-dark.svg";
import pi from "../../assets/provider-logos/pi.svg";
import piDark from "../../assets/provider-logos/pi-dark.svg";
import zai from "../../assets/provider-logos/zai.svg";
import zaiDark from "../../assets/provider-logos/zai-dark.svg";
import grok from "../../assets/provider-logos/grok.svg";
import grokDark from "../../assets/provider-logos/grok-dark.svg";
import alibaba from "../../assets/provider-logos/alibaba.svg";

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
  /** Whether the mark is a brand creator mark or an agent mark (icon pack). */
  readonly mark: "brand" | "agent";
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
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/openai.svg",
    license: "MIT",
  },
  anthropic: {
    name: "Anthropic",
    light: anthropic,
    dark: anthropicDark,
    kind: "mono",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/anthropic.svg",
    license: "MIT",
  },
  google: {
    name: "Google Gemini",
    light: google,
    dark: google,
    kind: "brand",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/gemini-color.svg",
    license: "MIT",
  },
  deepseek: {
    name: "DeepSeek",
    light: deepseek,
    dark: deepseek,
    kind: "brand",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/deepseek-color.svg",
    license: "MIT",
  },
  moonshot: {
    name: "Moonshot · Kimi",
    light: moonshot,
    dark: moonshotDark,
    kind: "mono",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/moonshot.svg",
    license: "MIT",
  },
  zhipu: {
    name: "Zhipu · GLM",
    light: zhipu,
    dark: zhipu,
    kind: "brand",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/zhipu-color.svg",
    license: "MIT",
  },
  dashscope: {
    name: "Alibaba DashScope",
    light: dashscope,
    dark: dashscope,
    kind: "brand",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/alibabacloud-color.svg",
    license: "MIT",
  },
  volcengine: {
    name: "Volcengine Ark",
    light: volcengine,
    dark: volcengine,
    kind: "brand",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/volcengine-color.svg",
    license: "MIT",
  },
  openrouter: {
    name: "OpenRouter",
    light: openrouter,
    dark: openrouter,
    kind: "brand",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/openrouter-color.svg",
    license: "MIT",
  },
  siliconflow: {
    name: "SiliconFlow",
    light: siliconflow,
    dark: siliconflow,
    kind: "brand",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/siliconcloud-color.svg",
    license: "MIT",
  },
  ollama: {
    name: "Ollama",
    light: ollama,
    dark: ollamaDark,
    kind: "mono",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/ollama.svg",
    license: "MIT",
  },
  lmstudio: {
    name: "LM Studio",
    light: lmstudio,
    dark: lmstudioDark,
    kind: "mono",
    mark: "brand",
    source: "@lobehub/icons-static-svg@1.107.0/icons/lmstudio.svg",
    license: "MIT",
  },
  // Creator marks from the models-json icon registry (issue #669). Their
  // provenance is the manifest entry (iconName + sourceSha256); the source
  // drawings are LobeHub Icons (MIT), fetched through the models.jixoai.com
  // stable alias and normalized like the entries above.
  bytedance: {
    name: "ByteDance",
    light: bytedance,
    dark: bytedance,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com/icons/bytedance/vector.svg (sourceSha256 5648e57fa16326c99910c6e03b9c3cd29e8c18c4050636c2b2a2b024f182d706)",
    license: "MIT",
  },
  cohere: {
    name: "Cohere",
    light: cohere,
    dark: cohere,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com/icons/cohere/vector.svg (sourceSha256 b9bc7e93adcfd062a74abd3b76f8396ccc35e183d566953d8c24775a5f7cc65b)",
    license: "MIT",
  },
  meta: {
    name: "Meta",
    light: meta,
    dark: meta,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com/icons/meta/vector.svg (sourceSha256 df44c87aff6f05a1e89cdeb2248954391c654fae3710b13c354e51c5e4b36803)",
    license: "MIT",
  },
  minimax: {
    name: "MiniMax",
    light: minimax,
    dark: minimax,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com/icons/minimax/vector.svg (sourceSha256 4362e5af283b6a2b015fa3d08f39464303d846c274aad24bdf14ffca220dbdbe)",
    license: "MIT",
  },
  mistral: {
    name: "Mistral",
    light: mistral,
    dark: mistral,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com/icons/mistral/vector.svg (sourceSha256 4ab21d14a355a3740c00d86d465b235a8697ed8f347efac7f7a89c62e49c0f10)",
    license: "MIT",
  },
  perplexity: {
    name: "Perplexity",
    light: perplexity,
    dark: perplexity,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com/icons/perplexity/vector.svg (sourceSha256 30ee11d0203c3628d49e0cec9b29dfd1451a419680628874830e91fa27fa61fa)",
    license: "MIT",
  },
  stepfun: {
    name: "StepFun",
    light: stepfun,
    dark: stepfun,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com/icons/stepfun/vector.svg (sourceSha256 e2596ba2d84079b7474b81c20991b7ee0bd19edf387ea08879875af4f1d252d1)",
    license: "MIT",
  },
  tencent: {
    name: "Tencent",
    light: tencent,
    dark: tencent,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com/icons/tencent/vector.svg (sourceSha256 9b8c6accc564ff5edd8acfca853bb4f58682e32b016c7a3391d9c992f2da547d)",
    license: "MIT",
  },
  xai: {
    name: "xAI",
    light: xai,
    dark: xaiDark,
    kind: "mono",
    mark: "brand",
    source: "models.jixoai.com/icons/xai/vector.svg (sourceSha256 f722e3c673d0581a081ab240f0e70b30bff32ed86eb694c2b00ba1fee029e237)",
    license: "MIT",
  },
  // The pack's own Alibaba brand mark (release v2026.12.29), distinct from
  // the existing Alibaba Cloud `dashscope` asset: bundled so the builtin picker
  // lists all 41 manifest icons without an alias.
  alibaba: {
    name: "Alibaba",
    light: alibaba,
    dark: alibaba,
    kind: "brand",
    mark: "brand",
    source: "models.jixoai.com icons pack v2026.12.29 alibaba/vector.svg (sourceSha256 47d801c39062debc75a4042bfcc4aef1b68f00669f9779030b0287925efa03e5)",
    license: "MIT",
  },
  // Agent marks from the same models-json icon pack (release v2026.12.29,
  // issue #710): Claude Code, Codex CLI, Cursor, … They are NOT creator marks;
  // the builtin picker and the provider auto-match read them directly.
  claudecode: {
    name: "Claude Code",
    light: claudecode,
    dark: claudecode,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 claudecode/vector.svg (sourceSha256 9e12dd953f784502699ca7f9c6b0c3734efa1e80d15e9439d282c2c0ead44a93)",
    license: "MIT",
  },
  codex: {
    name: "Codex CLI",
    light: codex,
    dark: codex,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 codex/vector.svg (sourceSha256 b33b6c002ecdcad81cb70882732ba024926912185de2aa2bd3a5d50467010784)",
    license: "MIT",
  },
  geminicli: {
    name: "Gemini CLI",
    light: geminicli,
    dark: geminicli,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 geminicli/vector.svg (sourceSha256 5cf64ca3dfbc6cb403f374765417a9dc3249c6b099e825943b65923b04520801)",
    license: "MIT",
  },
  cursor: {
    name: "Cursor",
    light: cursor,
    dark: cursorDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 cursor/vector.svg (sourceSha256 1122dfe59df8122541fa326ecdb8f080fdb226153f05d2744452ed381b3280de)",
    license: "MIT",
  },
  opencode: {
    name: "OpenCode",
    light: opencode,
    dark: opencodeDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 opencode/vector.svg (sourceSha256 85147dcec9b62195bb2dd69e9f8e83798e0e0d1d3b495ea5dd4585ec247f795e)",
    license: "MIT",
  },
  githubcopilot: {
    name: "GitHub Copilot",
    light: githubcopilot,
    dark: githubcopilotDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 githubcopilot/vector.svg (sourceSha256 ea0e7526b9e2924d9bc2152f6d31cec355a65f6df2e2f7228cb6ce90e902d6bf)",
    license: "MIT",
  },
  cline: {
    name: "Cline",
    light: cline,
    dark: clineDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 cline/vector.svg (sourceSha256 00e9ff82c32468fe79b3db4467de0747a39bb923449bef1f99f1a0c6f86101b5)",
    license: "MIT",
  },
  devin: {
    name: "Devin",
    light: devin,
    dark: devin,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 devin/vector.svg (sourceSha256 1b605ca21e4cc9759b6844ca10c7a594a66c2668050808ae233355b88cf3125c)",
    license: "MIT",
  },
  windsurf: {
    name: "Windsurf",
    light: windsurf,
    dark: windsurfDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 windsurf/vector.svg (sourceSha256 54ca939511b005a0fb6b872e0fd66407e676a56922eb1af48661411707b2a7b9)",
    license: "MIT",
  },
  amp: {
    name: "Amp",
    light: amp,
    dark: amp,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 amp/vector.svg (sourceSha256 8d39eb14ab6ba4a471c2e8c37cc3db12527b1ee420e83ba1af31236ed86c6e06)",
    license: "MIT",
  },
  antigravity: {
    name: "Antigravity",
    light: antigravity,
    dark: antigravityDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 antigravity/vector.svg (sourceSha256 5f36c4240a42c1d9df333b1b8dfa3d056941a3a327a495663a80bb4925f505e3)",
    license: "MIT",
  },
  kimi: {
    name: "Kimi Code",
    light: kimi,
    dark: kimi,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 kimi/vector.svg (sourceSha256 f342a642ba5f4a34bd29d2866609117999650d62d6a97b1f0575754235c13e50)",
    license: "MIT",
  },
  kilocode: {
    name: "Kilo Code",
    light: kilocode,
    dark: kilocodeDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 kilocode/vector.svg (sourceSha256 c98e7979b649ff9fee25ce9070493d57892af2c29c44257318c8a6e592cc5ac2)",
    license: "MIT",
  },
  kiro: {
    name: "Kiro",
    light: kiro,
    dark: kiro,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 kiro/vector.svg (sourceSha256 f32f8b0851adabc224ac4c127b6a08468a2625698e87113ab0dd716964c29e6e)",
    license: "MIT",
  },
  qoder: {
    name: "Qoder",
    light: qoder,
    dark: qoder,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 qoder/vector.svg (sourceSha256 0a685096db07b500a8bed9863e6eb61634b23fb65e0dfec6b8b92ff955dd75a6)",
    license: "MIT",
  },
  qwen: {
    name: "Qwen Code",
    light: qwen,
    dark: qwen,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 qwen/vector.svg (sourceSha256 8547684107120230b671627b702043ad7ef51cb332b154de3149d06ac1737f29)",
    license: "MIT",
  },
  roocode: {
    name: "Zoo Code",
    light: roocode,
    dark: roocodeDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 roocode/vector.svg (sourceSha256 6b28640575efcbdc7f0020f49a88a7280c56ce0f783f1b589b03bb0cb7385fc0)",
    license: "MIT",
  },
  trae: {
    name: "Trae",
    light: trae,
    dark: trae,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 trae/vector.svg (sourceSha256 c34f6790bf880f822d532b06b8ab0e0279a89568491697d7d296317b21f0cbb7)",
    license: "MIT",
  },
  junie: {
    name: "Junie",
    light: junie,
    dark: junie,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 junie/vector.svg (sourceSha256 8e777f7101357cc3e510b95acc4a0b9b80bc1db407e66960b7d05cdcaf98d953)",
    license: "MIT",
  },
  commandcode: {
    name: "Command Code",
    light: commandcode,
    dark: commandcodeDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 commandcode/vector.svg (sourceSha256 9da8cdb42c530937ae977903d3cd7d85c49df37a42fc3ac5e17193dae6906255)",
    license: "MIT",
  },
  codebuddy: {
    name: "CodeBuddy",
    light: codebuddy,
    dark: codebuddy,
    kind: "brand",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 codebuddy/vector.svg (sourceSha256 a07994a173bf0ed03cc0e55d5f9bc6e9727587e5e83a1841e6d849e84f6f4a6b)",
    license: "MIT",
  },
  hermesagent: {
    name: "Hermes Agent",
    light: hermesagent,
    dark: hermesagentDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 hermesagent/vector.svg (sourceSha256 4763287e7ba4d4949384dc4aff3cf6a59d2a3ed758b87257531ad08958ada23b)",
    license: "MIT",
  },
  pi: {
    name: "Pi",
    light: pi,
    dark: piDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 pi/vector.svg (sourceSha256 e5d729b3703232e9dcfbe75d2b643c86df12d039725340eed6e98083f5774c9e)",
    license: "MIT",
  },
  zai: {
    name: "Z.ai / ZCode",
    light: zai,
    dark: zaiDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 zai/vector.svg (sourceSha256 bacaf89455597adc50ed0117456c1f75af3868c6045f3a15cc966a173eea8419)",
    license: "MIT",
  },
  grok: {
    name: "Grok Build",
    light: grok,
    dark: grokDark,
    kind: "mono",
    mark: "agent",
    source: "models.jixoai.com icons pack v2026.12.29 grok/vector.svg (sourceSha256 322f7e7628bdcfcf177bdd5bd1708d23ba062217d946707efd78baac943188f1)",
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
  zhipuai: "zhipu",
  "zhipu-ai": "zhipu",
  bigmodel: "zhipu",
  glm: "zhipu",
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
  // models.csv creator-provider spellings that name the same brand as a
  // bundled mark (manifest vendorIds are the authority; these aliases only
  // fold variant spellings within one creator, never a different vendor).
  "x-ai": "xai",
  mistralai: "mistral",
  "stepfun-ai": "stepfun",
  moonshotai: "moonshot",
  "alibaba-cn": "dashscope",
  "tencent-tokenhub": "tencent",
  // Agent-provider spellings (models.json icons pack agent vendorIds; issue
  // #710). `kimi` is now its own agent mark entry (Kimi Code), so the old
  // alias to `moonshot` is gone; `gemini` stays on the Google brand alias
  // (no catalog key `gemini`); `xai` stays the xAI brand mark.
  "claude-code": "claudecode",
  claude: "claudecode",
  "gemini-cli": "geminicli",
  "github-copilot": "githubcopilot",
  "command-code": "commandcode",
  hermes: "hermesagent",
  zcode: "zai",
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
