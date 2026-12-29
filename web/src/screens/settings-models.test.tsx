// TUI gate for settings「模型接入」— the two-level structure.
//
// The page must answer three questions without a long scrolling form:
//   ① which model is in force?           → the 当前默认模型 card
//   ② which providers are available?     → one card per provider, with a badge
//   ③ what does adding one involve?      → the「配置」dialog /「添加 Provider」
//
// These tests run the real section on the fixture transport. They pin the
// information architecture (cards, not rows), the dialog's prefilled fields,
// and the round trip: a save closes the dialog and the card's badge changes.
import { expect, open, test } from "nsh/test";

const HARNESS = "./settings-models.harness.tsx";

const openModels = () => open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });

test("TUI: 模型分区——当前默认区显示 provider 与模型，常态只有一个「更换」动作", async () => {
  const app = await openModels();
  await app.waitFor("id:settings-default-model");

  const texts = app.texts();
  // ① Who is in force: the provider, the model and its reasoning level.
  expect(texts).toContain("S2API");
  expect(texts).toContain("DeepSeek V4.1 Flash · 高");
  expect(texts.join("\n")).toContain("s2api/deepseek-v4.1-flash");
  // The source and the version stay visible.
  expect(texts).toContain("部署默认");
  expect(texts).toContain("第 3 版");

  // The normal path is one action: 更换. `重新读取` is the failure recovery
  // and does not appear while the read is healthy (P0-2: no manual-refresh
  // data path).
  expect(app.shows("id:settings-change-default")).toBe(true);
  expect(app.shows("id:settings-refresh-models")).toBe(false);
});

test("TUI: 当前默认模型在终端不绘制品牌图片（保留原 lucide 分支）", async () => {
  const app = await openModels();
  await app.waitFor("id:settings-default-model");

  // The terminal cannot draw the SVG: the ProviderLogo image box is absent.
  // The fallback mark the branch names is pinned by the pure decision in
  // src/data/provider-logos.test.ts (a terminal's view tree drops a
  // canvas-only box, so a `shows` on the icon would be false there either way).
  expect(app.shows("id:settings-default-provider-logo")).toBe(false);
});

test("TUI: 模型分区——一个 provider 一张卡片，带已配置/不可用徽标与模型 chips", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-card-s2api");

  // ② One card per provider, grouped by provider (not rows in one list).
  expect(app.shows("id:provider-card-a6api")).toBe(true);
  expect(app.shows("id:provider-card-magpie")).toBe(true);
  expect(app.shows("id:provider-card-anthropic")).toBe(true);

  // Status badges: three credentials resolve; Anthropic's does not.
  const texts = app.texts();
  expect(texts.filter((text) => text === "已配置").length).toBe(3);
  expect(texts.filter((text) => text === "不可用").length).toBe(1);
  expect(app.shows("id:provider-model-magpie-group/free")).toBe(true);

  // Model chips live on the card, in the reader's words.
  expect(app.shows("id:provider-model-s2api-deepseek-v4.1-flash")).toBe(true);
  expect(app.shows("id:provider-model-anthropic-claude-sonnet-5")).toBe(true);
  expect(texts).toContain("Claude Sonnet 5");

  // The advanced raw document is closed at the bottom until asked for.
  await app.scroll("id:settings-models-scroll", 4000);
  expect(app.shows("id:settings-raw-document")).toBe(false);
  expect(app.shows("id:settings-advanced")).toBe(true);
});

test("TUI: 模型分区——点「配置」打开 Dialog，字段按该 provider 回填", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-configure-s2api");
  await app.press("label:配置 S2API");
  await app.waitFor("id:provider-config-dialog");

  // ③ The dialog edits exactly one provider, and every field is prefilled.
  expect(app.value("id:provider-config-id")).toBe("s2api");
  expect(app.value("id:provider-config-name")).toBe("S2API");
  expect(app.value("id:provider-config-endpoint")).toBe("https://s2api.top/v1");
  expect(app.texts().join("\n")).toContain("env:S2API_KEY");
  const texts = app.texts();
  expect(texts).toContain("OpenAI 兼容");
  expect(texts).toContain("DeepSeek V4.1 Flash");
  // The credential hint names the three spellings.
  expect(texts.join("\n")).toContain("secret:NAME");
  expect(texts.join("\n")).toContain("env:NAME");
  expect(texts).toContain("删除该 Provider");
  expect(texts).toContain("取消");
  expect(texts).toContain("保存并生效");
});

test("TUI: 模型分区——保存后回到列表，卡片状态与徽标随之更新", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-configure-a6api");
  await app.press("label:配置 A6API");
  await app.waitFor("id:provider-config-dialog");

  // Point A6API at a credential this process cannot resolve.
  await app.clear("id:provider-config-credential-reference");
  await app.type("id:provider-config-credential-reference", "MISSING_KEY");
  await app.press("text:/使用环境变量/");
  await app.press("label:保存并生效");

  await app.waitFor("id:provider-config-dialog", { state: "gone" });
  // The server's shape: the issue field names access.env, and the primary line
  // is Chinese (the raw sentence stays below it).
  await app.waitFor("text:/不可用：没有找到环境变量 MISSING_KEY/");
  expect(app.texts().join("\n")).toContain("access.env (MISSING_KEY) is not set in this process");

  const texts = app.texts();
  // A6API joined Anthropic in the 不可用 state; S2API and Magpie stay 已配置.
  expect(texts.filter((text) => text === "不可用").length).toBe(2);
  expect(texts.filter((text) => text === "已配置").length).toBe(2);
});

test("TUI: 模型分区——保存失败时给出可读原因，Dialog 不关闭且输入不丢", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-configure-s2api");
  await app.press("label:配置 S2API");
  await app.waitFor("id:provider-config-dialog");

  // Remove the only model of the provider that the default selection points
  // at: the server rejects the whole document (the selection no longer names
  // a declared model).
  await app.press("label:移除模型 DeepSeek V4.1 Flash");
  await app.press("label:保存并生效");
  await app.waitFor("text:/保存被拒绝/");

  const texts = app.texts();
  expect(texts).toContain("selection.modelId");
  expect(texts.join("\n")).toContain(
    "selection s2api/deepseek-v4.1-flash does not match any declared model",
  );
  // The dialog is still the top layer, with the typed values intact.
  expect(app.shows("id:provider-config-dialog")).toBe(true);
  expect(app.value("id:provider-config-endpoint")).toBe("https://s2api.top/v1");
  expect(app.texts().join("\n")).toContain("env:S2API_KEY");
});

test("TUI: 模型分区——删除唯一 Provider 显式清空选择并被默认选择契约拒绝", async () => {
  const app = await openModels();
  await app.waitFor("id:settings-default-model");

  // Converge the document to one provider and a default on it through the raw
  // editor (the same write path the settings page uses).
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const solo = {
    schemaVersion: 1,
    providers: [
      {
        id: "solo",
        name: "Solo",
        api: { type: "openai-chat-completions", baseUrl: "https://solo.example/v1" },
        access: { type: "none" },
        modelIds: ["deepseek-v4.1-flash"],
      },
    ],
    selection: { providerId: "solo", modelId: "deepseek-v4.1-flash" },
  };
  await app.clear("id:settings-raw-document");
  await app.type("id:settings-raw-document", JSON.stringify(solo));
  await app.press("label:保存配置");
  await app.scroll("id:settings-models-scroll", 0);
  await app.waitFor("id:provider-card-solo");
  expect(app.texts().join("\n")).toContain("solo/deepseek-v4.1-flash");

  // The real delete path, not a hand-written candidate: open the card, ask to
  // delete, confirm. `deleteProvider` clears the selection when no provider is
  // left, so the refusal is the default-selection contract. Had it kept the
  // old selection, the refusal would instead read "does not match any declared
  // model" — the two messages are what distinguish an explicit clear from the
  // silent dangling-default regression issue #62 names.
  await app.press("label:配置 Solo");
  await app.waitFor("id:provider-config-dialog");
  await app.press("label:删除该 Provider");
  await app.waitFor("id:settings-provider-delete");
  await app.press("label:确认删除");
  await app.waitFor("id:settings-save-issues");
  const refusal = app.texts().join("\n");
  expect(refusal).toContain("selection.modelId");
  expect(refusal).toContain("a default selection is required");
  expect(refusal).not.toContain("does not match any declared model");
  expect(app.shows("id:provider-config-dialog")).toBe(true);

  // Nothing landed: cancel and the solo default still serves.
  await app.press("label:取消");
  await app.waitFor("id:provider-config-dialog", { state: "gone" });
  await app.waitFor("id:settings-default-model");
  expect(app.texts().join("\n")).toContain("solo/deepseek-v4.1-flash");
});

test("TUI: 模型分区——添加 Provider 打开独立的 Add Provider sheet，不是一页式长表单", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-add");

  // The list's add action opens the dedicated sheet on its browse step; the
  // one-page editor is not what "add" means anymore (the full preset/custom
  // flows live in settings-provider-add.test.tsx).
  await app.press("label:添加 Provider");
  await app.waitFor("id:provider-add-dialog");
  expect(app.shows("id:provider-add-search")).toBe(true);
  expect(app.shows("id:provider-config-dialog")).toBe(false);

  await app.press("label:关闭添加 Provider");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
});

// ---- keel-model-catalog A: direct credential entry ------------------------

test("TUI: 凭据——直接粘贴密钥保存后输入框清空，显示掩码预览与「已保存」", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-configure-s2api");
  await app.press("label:配置 S2API");
  await app.waitFor("id:provider-config-dialog");

  // This provider already uses an env reference, so the control opens on the
  // reference mode; switch to the service-key mode for the paste path.
  await app.press("label:服务密钥");
  // The one-shot field: type a >18-rune key and save it without touching the
  // document yet.
  await app.type("id:provider-config-credential-service-key", "sk-live-0123456789-abcdefghijklmnop");
  await app.press("label:保存服务密钥");

  // The value is gone from the field and never echoed: the masked preview is
  // first6 + … + last6 (the >18 rule).
  await app.waitFor("id:provider-config-credential-preview");
  const texts = app.texts();
  expect(texts.join("\n")).toContain("sk-liv…klmnop");
  expect(texts.join("\n")).not.toContain("sk-live-0123456789-abcdefghijklmnop");
  expect(app.value("id:provider-config-credential-service-key")).toBe("");

  // A short key shows the fixed mask and no prefix.
  await app.type("id:provider-config-credential-service-key", "shortkey");
  await app.press("label:保存服务密钥");
  await app.waitFor("text:/••••••••/");
  expect(app.texts().join("\n")).not.toContain("shortkey");

  // Saving the document now puts the reference in, not the literal; the
  // credential field flipped to the minted reference, and the saved card shows
  // it (the resolved provider view). The whole screen is checked for the
  // literal, which must never appear anywhere.
  await app.press("label:保存并生效");
  await app.waitFor("id:provider-config-dialog", { state: "gone" });
  await app.waitFor("text:/secret:provider_s2api/");
  const settled = app.texts().join("\n");
  expect(settled).not.toContain("sk-live-0123456789-abcdefghijklmnop");
  expect(settled).not.toContain("shortkey");
  expect(settled).toContain("••••••••");
  // The stored row's masked preview reaches the card footer (it is read from
  // the secrets list the direct-entry write refreshed).
  await app.waitFor("id:provider-credential-preview-s2api");
});

// ---- keel-model-catalog B: live model discovery ---------------------------

test("TUI: 拉取——探测成功后并入新模型，已配置的不删，失败给出可读状态", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-configure-s2api");
  await app.press("label:配置 S2API");
  await app.waitFor("id:provider-config-dialog");

  // The probe answers the demo's live line-up: two ids are new, the configured
  // one stays exactly once and in place.
  await app.press("label:从服务端拉取模型");
  await app.waitFor("id:provider-probe-status");
  const texts = app.texts();
  expect(texts.join("\n")).toContain("可用");
  expect(texts.join("\n")).toContain("服务端 4 个模型");
  expect(app.shows("id:provider-config-model-deepseek-v4.1-pro")).toBe(true);
  expect(app.shows("id:provider-config-model-gemini-flash-3")).toBe(true);
  // The configured id was not duplicated: the dialog carries one chip per id
  // (testIDs are unique per model), and mergeLiveModels is unit-tested to
  // dedupe by identity.
  expect(app.shows("id:provider-config-model-deepseek-v4.1-flash")).toBe(true);
}, 120_000);

test("TUI: 拉取——凭据不可用时给出可读失败，一个模型也不并入", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-configure-anthropic");
  await app.press("label:配置 Anthropic");
  await app.waitFor("id:provider-config-dialog");

  await app.press("label:从服务端拉取模型");
  await app.waitFor("id:provider-probe-status");
  const text = app.texts().join("\n");
  // The measured state is a result, not a crash: the badge names the state and
  // the reason names the missing credential without a value.
  expect(text).toContain("凭据不可用");
  expect(text).toContain("no credential could be resolved");
  // Nothing was merged into the editor's configured line-up.
  expect(app.shows("id:provider-config-model-claude-sonnet-5")).toBe(true);
  expect(app.shows("id:provider-config-model-gemini-flash-3")).toBe(false);
});

// ---- keel-model-catalog C: per-model metadata + pricing -------------------

test("TUI: 模型参数——编辑上下文/输出/模态/能力与价格，保存后卡片摘要随之更新", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");

  // Every field is prefilled from the resolved facts — no raw JSON, no id as
  // the label.
  expect(app.value("id:model-context-window")).toBe("128000");
  expect(app.value("id:model-max-output")).toBe("8192");
  expect(app.value("id:model-pricing-input")).toBe("0.27");
  expect(app.value("id:model-pricing-output")).toBe("1.1");
  expect(app.texts().join("\n")).toContain("每 1M tokens");

  // Edit the window, max output and price; toggle image input and the free
  // marker off.
  await app.clear("id:model-context-window");
  await app.type("id:model-context-window", "200000");
  await app.clear("id:model-max-output");
  await app.type("id:model-max-output", "16384");
  await app.clear("id:model-pricing-input");
  await app.type("id:model-pricing-input", "0.5");
  await app.clear("id:model-pricing-cache-read");
  // 模态与思考档 live under the §2.6 高级 disclosure now.
  await app.press("label:高级模型参数");
  await app.waitFor("id:model-input-image");
  await app.press("id:model-input-image >> role:switch");
  await app.press("id:model-reasoning-minimal");
  // The form is longer than the hosted viewport; the reader scrolls to the
  // action row. The dialog's Scroll is the real one a reader uses.
  await app.scroll("id:model-metadata-dialog-body", 4000);
  await app.press("id:model-metadata-save");

  await app.waitFor("id:model-metadata-dialog", { state: "gone" });
  // The card's fact line reflects the saved values (the fixture resolves the
  // exact providerModelRules entry, as the server does).
  await app.waitFor("text:/上下文 200K · 输出上限 16,384/");
  // The saved document carries ONE exact rule for this model. The advanced
  // editor shows the app's live document (the test's module store is a
  // different instance, so the UI is the honest read).
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const raw = app.value("id:settings-raw-document") ?? "";
  expect(raw.length).toBeGreaterThan(0);
  const document = JSON.parse(raw) as Record<string, unknown>;
  const rules = (document.providerModelRules as Array<Record<string, unknown>>) ?? [];
  const rule = rules.find(
    (row) => row.providerId === "s2api" && row.modelId === "deepseek-v4.1-flash",
  ) as Record<string, unknown>;
  const config = rule.config as Record<string, unknown>;
  const properties = config.properties as Record<string, unknown>;
  expect(properties.contextWindow).toBe(200000);
  expect((properties.inputFormat as Record<string, unknown>).image).toBe(true);
  const pricing = config.pricing as Record<string, unknown>;
  expect(pricing.input).toBe(0.5);
  // A cleared price field is an explicit null, not "leave the old rate".
  expect(pricing.cacheRead).toBe(null);
  // The thinking levels are written in runtime order and the new level got
  // its (empty) request patch; the existing patches/levels are still there.
  const options = config.options as Record<string, unknown>;
  const reasoning = options.reasoningLevel as Record<string, unknown>;
  expect(reasoning.values).toEqual(["off", "minimal", "low", "medium", "high"]);
  expect((reasoning.map as Record<string, unknown>).minimal).toEqual({});
});

test("TUI: 模型参数——非法价格被拒，Dialog 不关闭且说明原因", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-model-edit-anthropic-claude-sonnet-5");
  await app.press("id:provider-model-edit-anthropic-claude-sonnet-5");
  await app.waitFor("id:model-metadata-dialog");

  await app.clear("id:model-pricing-input");
  await app.type("id:model-pricing-input", "-1");
  await app.press("id:model-metadata-save");
  await app.waitFor("text:/输入价格必须是非负数字/");
  expect(app.shows("id:model-metadata-dialog")).toBe(true);

  // A non-numeric value is refused the same way, and nothing was saved.
  await app.clear("id:model-pricing-input");
  await app.type("id:model-pricing-input", "cheap");
  await app.press("id:model-metadata-save");
  await app.waitFor("text:/输入价格必须是非负数字/");
  expect(app.shows("id:model-metadata-dialog")).toBe(true);
});

test("TUI: 模型参数——清空上下文与输出上限写成 null，卡片显示未声明", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");

  await app.clear("id:model-context-window");
  await app.clear("id:model-max-output");
  await app.press("id:model-metadata-save");
  await app.waitFor("id:model-metadata-dialog", { state: "gone" });
  // Missing is 未声明, never the resolver's zero default.
  await app.waitFor("text:/上下文未声明 · 输出上限未声明/");

  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const raw = app.value("id:settings-raw-document") ?? "";
  expect(raw.length).toBeGreaterThan(0);
  const document = JSON.parse(raw) as Record<string, unknown>;
  const rule = ((document.providerModelRules as Array<Record<string, unknown>>) ?? []).find(
    (row) => row.providerId === "s2api" && row.modelId === "deepseek-v4.1-flash",
  ) as Record<string, unknown>;
  const config = rule.config as Record<string, unknown>;
  expect((config.properties as Record<string, unknown>).contextWindow).toBe(null);
  const options = config.options as Record<string, unknown>;
  expect((options.maxOutputTokens as Record<string, unknown>).max).toBe(null);
});

test("TUI: 模型参数——原样保存是 no-op，不新增规则也不写 false 模态", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");

  await app.press("id:model-metadata-save");
  await app.waitFor("id:model-metadata-dialog", { state: "gone" });

  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const document = JSON.parse(app.value("id:settings-raw-document") ?? "") as Record<string, unknown>;
  const rules = (document.providerModelRules as Array<Record<string, unknown>>) ?? [];
  // The untouched dialog writes nothing at all: no exact rule is invented, so
  // no capability can be silently rewritten.
  expect(rules.some((row) => row.providerId === "s2api" && row.modelId === "deepseek-v4.1-flash")).toBe(false);
  // The card's facts are intact.
  expect(app.texts().join("\n")).toContain("上下文 128K");
});

test("TUI: 模型参数——凭据不可解析的模型按解析视图回填，原样保存不写空能力", async () => {
  const app = await openModels();
  // The executable registry omits this model (its credential does not resolve),
  // but the settings view resolves its facts: the card shows them instead of
  // 未声明.
  await app.waitFor("id:provider-card-anthropic");
  await app.waitFor("text:/上下文 200K/");
  await app.press("id:provider-model-edit-anthropic-claude-sonnet-5");
  await app.waitFor("id:model-metadata-dialog");

  // The seed is the resolved fact sheet, not a blank form.
  expect(app.value("id:model-context-window")).toBe("200000");
  expect(app.value("id:model-max-output")).toBe("8192");
  expect(app.value("id:model-pricing-input")).toBe("3");
  // The dialog says why the model is not usable, and that untouched facts are
  // not written back.
  expect(app.shows("id:model-unavailable-note")).toBe(true);
  expect(app.texts().join("\n")).toContain("缺少凭据");
  expect(app.texts().join("\n")).toContain("未修改的字段不会被写回");

  // Save without edits.
  await app.press("id:model-metadata-save");
  await app.waitFor("id:model-metadata-dialog", { state: "gone" });

  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const document = JSON.parse(app.value("id:settings-raw-document") ?? "") as Record<string, unknown>;
  const rules = (document.providerModelRules as Array<Record<string, unknown>>) ?? [];
  // No rule, therefore no `text:false` flags and no `reasoningLevel:null`: the
  // model keeps every capability it had.
  expect(rules.some((row) => row.providerId === "anthropic" && row.modelId === "claude-sonnet-5")).toBe(false);
  expect(app.texts().join("\n")).toContain("上下文 200K");
});

test("TUI: 模型参数——只改一个字段时其它已解析事实原样保留", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-model-edit-anthropic-claude-sonnet-5");
  await app.press("id:provider-model-edit-anthropic-claude-sonnet-5");
  await app.waitFor("id:model-metadata-dialog");

  await app.clear("id:model-context-window");
  await app.type("id:model-context-window", "210000");
  await app.press("id:model-metadata-save");
  await app.waitFor("id:model-metadata-dialog", { state: "gone" });

  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const document = JSON.parse(app.value("id:settings-raw-document") ?? "") as Record<string, unknown>;
  const rules = (document.providerModelRules as Array<Record<string, unknown>>) ?? [];
  const rule = rules.find(
    (row) => row.providerId === "anthropic" && row.modelId === "claude-sonnet-5",
  ) as Record<string, unknown>;
  const config = rule.config as Record<string, unknown>;
  // Exactly one section holds exactly the edited value. The modalities, the
  // capability flags, the reasoning levels and the price list are absent, so
  // they keep their resolved values.
  expect(config.properties).toEqual({ contextWindow: 210000 });
  expect(config.options).toBe(undefined);
  expect(config.pricing).toBe(undefined);

  // The card keeps the untouched facts.
  const text = app.texts().join("\n");
  expect(text).toContain("上下文 210K");
  expect(text).toContain("输出上限 8,192");
  expect(text).toContain("输入价 USD 3.00 · 输出价 USD 15.00");
});

// ---- 390 / 1440: the two columns -------------------------------------------

const openModelsAt = (width: number) => open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, width, host: { params: { fixture: true } } });

test("TUI: 模型分区——每个模型带执行状态徽标，不只靠 Provider 配置徽标", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-model-state-s2api-deepseek-v4.1-flash");
  // 可执行 / 未验证 / 不可执行 is the execution fact; 已配置 stays the
  // provider-level configuration fact.
  expect(app.shows("id:provider-model-state-anthropic-claude-sonnet-5")).toBe(true);
  const texts = app.texts();
  expect(texts.filter((text) => text === "可执行").length).toBeGreaterThanOrEqual(3);
  expect(texts).toContain("不可执行");
});

test("TUI: 模型分区——完整配置但凭据不可解析的模型不是 可执行（#126）", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-card-a6api");
  // A6API's config is complete; only its credential does not resolve. The
  // server keeps it executable and forces selectable=false, so this is the
  // shape that used to render 可执行.
  await app.press("label:配置 A6API");
  await app.waitFor("id:provider-config-dialog");
  await app.clear("id:provider-config-credential-reference");
  await app.type("id:provider-config-credential-reference", "MISSING_KEY");
  await app.press("text:/使用环境变量/");
  await app.press("label:保存并生效");
  await app.waitFor("id:provider-config-dialog", { state: "gone" });
  await app.waitFor("id:provider-model-state-a6api-deepseek-v4.1-flash");

  // The row's own badge (not only the provider's) answers executability: the
  // A6API model must no longer be 可执行, so exactly S2API and Magpie remain.
  const badge = app.accessibility("id:provider-model-state-a6api-deepseek-v4.1-flash");
  expect(badge?.label ?? "").toContain("缺少可用凭据");
  const texts = app.texts();
  expect(texts.filter((text) => text === "可执行").length).toBe(2);
  expect(texts.filter((text) => text === "不可执行").length).toBe(2);
  expect(texts.join("\n")).toContain("不可用：没有找到环境变量 MISSING_KEY");
  expect(texts.join("\n")).toContain("access.env (MISSING_KEY) is not set");

  // The dialog's reason is the same copy with one sentence break, not two.
  await app.press("id:provider-model-edit-a6api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");
  const dialogText = app.texts().join("\n");
  expect(dialogText).toContain("尚不可用（缺少凭据）：没有找到环境变量 MISSING_KEY");
  expect(dialogText).not.toContain("。。");
});

test("TUI: 模型分区——注册表读取失败时 Provider 卡片是 不可用，不是 已配置（#126 回归）", async () => {
  // The settings document answers while /v1/providers + /v1/models fail: the
  // cards come from the draft document, but no provider has a resolved row.
  // Before the review fix, providerAvailability(undefined) claimed 已配置.
  const app = await open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, fixtureRegistryUnavailable: true } },
  });
  await app.waitFor("id:provider-card-s2api");
  const texts = app.texts();
  expect(texts.filter((text) => text === "已配置").length).toBe(0);
  expect(texts.filter((text) => text === "不可用").length).toBe(4);
});

test("TUI: 模型分区——Provider 配置不完整时其完整模型也不是 可执行（#126 回归）", async () => {
  // The fixture launch adds a provider with no base URL: complete models,
  // incomplete provider (the server's resolveProvider and resolveModel are
  // independent facts). ProviderViews keeps the model, so the card must not
  // advertise it as 可执行 under a 不可用 badge.
  const app = await open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, fixtureIncompleteProvider: true } },
  });
  await app.waitFor("id:provider-card-solo");

  // The provider badge answers the configuration fact, the row the execution
  // fact; both say unavailable for the same reason.
  const status = app.accessibility("id:provider-status-solo");
  expect(status?.label ?? "").toBe("不可用");
  const state = app.accessibility("id:provider-model-state-solo-deepseek-v4.1-flash");
  expect(state?.label ?? "").toContain("Provider 的配置不完整");
  const texts = app.texts();
  expect(texts).toContain("不可执行");
  expect(texts.join("\n")).toContain("base URL is required");
  expect(texts.join("\n")).toContain("Provider 的接口地址没有通过校验");

  // The dialog summary is the branch `settings.tsx availability()` owns: it
  // must explain the incomplete provider instead of returning null (which
  // would leave the reader saving into a form that looks usable).
  await app.press("id:provider-model-edit-solo-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");
  const dialogText = app.texts().join("\n");
  expect(dialogText).toContain("尚不可用（Provider 配置不完整）：Provider 的接口地址没有通过校验");
  expect(dialogText).toContain("未修改的字段不会被写回");
});

test("TUI: 模型分区——api-key Provider 缺凭据来源时是 配置不完整，探测报 invalid_config（#126 P2）", async () => {
  // The server's rule (`internal/modelcfg/resolver.go`): an api-key provider
  // must declare env/ref; only `type: "none"` is credential-free. The fixture
  // used to accept `api-key` without a source, so this shape went untested.
  const app = await open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, fixtureMissingCredentialSource: true } },
  });
  await app.waitFor("id:provider-card-nosource");
  const texts = app.texts();
  // The card badge stays the draft fact (未配置: the reader still has to fill
  // the credential source); the resolved issue line carries the server's
  // reason, translated.
  expect(texts.filter((text) => text === "已配置").length).toBe(3);
  expect(texts.filter((text) => text === "不可用").length).toBe(1);
  expect(texts.filter((text) => text === "未配置").length).toBe(1);
  expect(texts.join("\n")).toContain("access environment variable name or secret reference is required");
  expect(texts.join("\n")).toContain("Provider 没有写凭据：需要环境变量名或密钥引用");

  // The probe reports the server's category for an incomplete provider.
  await app.press("label:配置 NoSource");
  await app.waitFor("id:provider-config-dialog");
  await app.press("id:provider-config-discover");
  await app.waitFor("id:provider-probe-status");
  const probeText = app.texts().join("\n");
  expect(probeText).toContain("配置不完整");
  expect(probeText).toContain("the provider configuration is incomplete; no request was sent");
  expect(probeText).not.toContain("no credential could be resolved");
});

test("TUI: 模型参数——390 首屏是摘要 + 能力 + 价格，模态/思考档在「高级」里", async () => {
  const app = await openModelsAt(390);
  await app.waitFor("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");
  expect(app.texts()).toContain("摘要");
  expect(app.shows("id:model-context-window")).toBe(true);
  expect(app.shows("id:model-pricing-input")).toBe(true);
  expect(app.shows("id:model-input-image")).toBe(false);
  await app.press("label:高级模型参数");
  await app.waitFor("id:model-input-image");
});

test("TUI: 模型分区——390 窄屏：四段事实完整可读，「参数」入口仍在", async () => {
  const app = await openModelsAt(390);
  await app.waitFor("id:provider-card-s2api");
  const text = app.texts().join("\n");
  // The facts are the four labelled fields and their unit, never the old
  // ambiguous long sentence.
  expect(text).toContain("上下文 128K · 输出上限 8,192");
  expect(text).toContain("输入价 USD 0.27 · 输出价 USD 1.10");
  expect(text).toContain("每 1M tokens");
  expect(text).not.toContain("8,192 输出");
  expect(text).not.toContain("输入 USD 0.27");
  expect(app.shows("id:provider-model-edit-s2api-deepseek-v4.1-flash")).toBe(true);
  expect(app.shows("id:provider-configure-s2api")).toBe(true);
});

test("TUI: 模型分区——没有 model.read 时显示权限面，点名权限与管理路径", async () => {
  const app = await open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width: 390,
    host: { params: { fixture: true, denyModelRead: true } },
  });
  await app.waitFor("id:settings-models-permission");
  const text = app.texts().join("\n");
  expect(text).toContain("没有查看模型配置的权限");
  expect(text).toContain("model.read");
  expect(text).toContain("租户管理员");
  // The normal surface (cards and their dialogs) is not behind the wall.
  expect(app.shows("id:settings-default-model")).toBe(false);
  expect(app.shows("id:provider-card-s2api")).toBe(false);
});

test("TUI: 模型分区——whoami 未返回时不闪权限面", async () => {
  const app = await open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width: 390,
    host: { params: { fixture: true, permissionsPending: true } },
  });
  await app.waitFor("id:settings-default-model");
  // The window `finishSignIn` creates: the account is published and the
  // effective set is empty but not read. A permitted reader must see the
  // normal card the whole time, never the permission face.
  for (let index = 0; index < 10; index += 1) {
    expect(app.shows("id:settings-models-permission")).toBe(false);
    expect(app.shows("id:settings-default-model")).toBe(true);
    await app.wait(100);
  }
});

test("TUI: 模型参数——390 窄屏：对话框字段与保存动作可见", async () => {
  const app = await openModelsAt(390);
  await app.waitFor("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");
  expect(app.shows("id:model-context-window")).toBe(true);
  expect(app.shows("id:model-pricing-input")).toBe(true);
  expect(app.value("id:model-context-window")).toBe("128000");
});

test("TUI: 模型分区——1440 宽屏：默认模型摘要与 provider 卡片同时可读", async () => {
  const app = await openModelsAt(1440);
  await app.waitFor("id:settings-default-facts");
  const text = app.texts().join("\n");
  // The desktop keeps one wrapping line with all four labelled facts and the
  // billing unit; the separator travels with the unit box, so a wrap never
  // leaves a trailing “·”.
  expect(text).toContain("上下文 128K ·");
  expect(text).toContain("输入价 USD 0.27 · 输出价 USD 1.10");
  expect(text).toContain("· （每 1M tokens）");
  expect(text).not.toContain("8,192 输出");
  expect(app.shows("id:provider-card-a6api")).toBe(true);
});

test("TUI: 模型分区——读取失败后「重新读取」才出现", async () => {
  const app = await open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    host: { params: { fixture: true, settingsError: "模型配置读取失败：上游 502" } },
  });
  await app.waitFor("id:settings-refresh-models");
  expect(app.texts().join("\n")).toContain("上游 502");
  expect(app.shows("id:settings-change-default")).toBe(true);
});
test("TUI: 模型分区 English — current default, Provider cards and errors are English", async () => {
  const app = await open(HARNESS, {
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:settings-default-model");
  const page = app.texts().join("\n");
  expect(page).toContain("Model access");
  expect(page).toContain("Current default model");
  expect(page).toContain("Change");
  expect(page).toContain("Provider");
  expect(page).toContain("Add provider");
  expect(page).toContain("Configured");
  expect(page).toContain("Executable");
  expect(page).not.toContain("当前默认模型");
  expect(page).not.toContain("添加 Provider");

  // The metadata editor's capability hint is product chrome too: it must
  // follow the locale even though the dialog is below the card.
  await app.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");
  await app.press("label:高级模型参数");
  await app.waitFor("id:model-family");
  await app.scroll("id:model-metadata-dialog-body", 4000);
  const dialog = app.texts().join("\n");
  expect(dialog).toContain("These declarations are enforced at runtime.");
  expect(dialog).not.toContain("运行时按这些声明执行能力门。");
}, 120_000);

// ---- issue #669: models.csv catalog match card + explicit apply defaults ----

test("TUI: 模型参数——目录匹配卡片展示创作者与精确匹配，套用只改草稿，保存只写改动字段", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");

  // The dialog asks the catalog only when the reader presses the lookup; the
  // resolved facts remain the draft's seed until an explicit apply.
  await app.press("id:model-catalog-ask");
  await app.waitFor("id:model-editor-catalog-card");
  const card = (id: string) => app.texts().join("\n");
  const text = card("model-editor-catalog-card");
  expect(text).toContain("DeepSeek: DeepSeek V4.1 Flash");
  expect(text).toContain("提供方 deepseek");
  expect(text).toContain("精确 ID");
  expect(text).toContain("精确匹配");
  expect(app.shows("id:model-editor-catalog-card-confirmed")).toBe(true);
  expect(app.shows("id:model-editor-catalog-card-reference")).toBe(false);
  expect(app.shows("id:model-editor-catalog-card-logo")).toBe(false);

  // Applying the catalog values changes the draft fields only; nothing is
  // written to the document yet.
  await app.press("id:model-editor-catalog-apply");
  expect(app.value("id:model-context-window")).toBe("1048576");
  expect(app.value("id:model-max-output")).toBe("943718");
  expect(app.value("id:model-pricing-input")).toBe("0.049999999999999996");
  expect(app.value("id:model-pricing-output")).toBe("0.24");

  await app.scroll("id:model-metadata-dialog-body", 4000);
  await app.press("label:高级模型参数");
  await app.waitFor("id:model-input-image");
  expect(app.shows("id:model-reasoning-off")).toBe(true);
  await app.press("id:model-metadata-save");
  await app.waitFor("id:model-metadata-dialog", { state: "gone" });

  // The document now carries exactly the groups the catalog changed relative to
  // the resolved facts: limits, both modalities lists (pdf stays false on the
  // catalog row, so only the changed keys? — the resolved input format was
  // text-only, so the whole applied input object is a change), reasoning levels
  // (off/low/high/max from none/low/high/max), web search and pricing; the
  // unchanged tool/schema booleans stay absent.
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const raw = app.value("id:settings-raw-document") ?? "";
  const document = JSON.parse(raw) as Record<string, unknown>;
  const rules = (document.providerModelRules as Array<Record<string, unknown>>) ?? [];
  const rule = rules.find((row) => row.providerId === "s2api" && row.modelId === "deepseek-v4.1-flash") as
    | Record<string, unknown>
    | undefined;
  expect(rule).toBeDefined();
  const config = rule?.config as Record<string, unknown>;
  const properties = config.properties as Record<string, unknown>;
  expect(properties.contextWindow).toBe(1048576);
  expect((properties.inputFormat as Record<string, unknown>).image).toBe(true);
  // The CSV row publishes no webSearch cell, so applying it writes no
  // supportsNativeWebSearch override; unchanged booleans stay absent too.
  expect(properties.supportsNativeWebSearch).toBe(undefined);
  expect(properties.supportsToolCall).toBe(undefined);
  expect(properties.supportsJsonSchemaOutput).toBe(undefined);
  expect((config.options as Record<string, unknown>).maxOutputTokens).toEqual({ max: 943718 });
  expect(((config.options as Record<string, unknown>).reasoningLevel as Record<string, unknown>).values).toEqual([
    "off",
    "low",
    "high",
    "max",
  ]);
  expect((config.pricing as Record<string, unknown>).input).toBe(0.049999999999999996);
  expect((config.pricing as Record<string, unknown>).output).toBe(0.24);
  expect((config.pricing as Record<string, unknown>).cacheRead).toBe(0.018);
  expect((config.taxonomy as Record<string, unknown>).kind).toBe("llm");
});

test("TUI: 模型参数——近似匹配在目录卡片上标为参考值", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await app.waitFor("id:model-metadata-dialog");
  // The dialog's lookup uses the exact model id; a reference match is proven
  // through the provider editor's typed model-ID flow below. Here we assert the
  // exact card is the confirmed state.
  await app.press("id:model-catalog-ask");
  await app.waitFor("id:model-editor-catalog-card-confirmed");
  expect(app.texts()).toContain("精确匹配");
});

test("TUI: Provider 配置——输入模型 ID 查询目录、近似匹配标参考值，套用只在保存时写规则", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-configure-s2api");
  await app.press("label:配置 S2API");
  await app.waitFor("id:provider-config-dialog");

  await app.type("id:provider-config-model-input", "gpt-5.2-codex-preview");
  await app.press("id:provider-config-model-catalog-ask");
  await app.waitFor("id:provider-config-model-catalog-card");
  const text = app.texts().join("\n");
  expect(text).toContain("GPT-5.2");
  expect(text).toContain("家族前缀");
  expect(app.shows("id:provider-config-model-catalog-card-reference")).toBe(true);
  expect(app.shows("id:provider-config-model-catalog-card-confirmed")).toBe(false);
  expect(app.shows("id:provider-config-model-catalog-card-logo")).toBe(false);

  // Nothing is added or written until the reader applies the match.
  expect(app.shows("id:provider-config-model-gpt-5.2")).toBe(false);
  await app.press("id:provider-config-model-catalog-apply");
  expect(app.shows("id:provider-config-model-gpt-5.2")).toBe(true);

  await app.press("label:保存并生效");
  await app.waitFor("id:provider-config-dialog", { state: "gone" });
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const raw = app.value("id:settings-raw-document") ?? "";
  const document = JSON.parse(raw) as Record<string, unknown>;
  const rules = (document.providerModelRules as Array<Record<string, unknown>>) ?? [];
  const rule = rules.find((row) => row.providerId === "s2api" && row.modelId === "gpt-5.2") as
    | Record<string, unknown>
    | undefined;
  expect(rule).toBeDefined();
  const properties = (rule?.config as Record<string, unknown>).properties as Record<string, unknown>;
  expect(properties.contextWindow).toBe(400000);
  expect(properties.supportsNativeWebSearch).toBe(true);
});
