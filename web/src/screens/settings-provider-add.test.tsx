// TUI gate for the Add Provider sheet (change keel-provider-add-ux): the
// searchable preset grid, region/endpoint choice, credential step, draft
// probe, model selection, duplicate validation, copy and pasted import.
//
// These run the real ModelsSection and the fixture transport. The probe is the
// fixture's measured answer; the flow's draft save is visible in the document,
// so a cancel test would see the draft removed (covered by the pure writer
// rules in the screen code, not a second fake client).
import { expect, open, test } from "nsh/test";

const HARNESS = "./settings-models.harness.tsx";

const openModels = () => open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });
const openModelsWithoutSecrets = () =>
  open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true, secretsUnavailable: true } } });
/** The fresh-deployment shape of issue #55: providers but no default selection. */
const openModelsNoSelection = () =>
  open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true, fixtureNoSelection: true } } });

/** Write a providerId-only selection through the advanced raw editor (the one
 * reader-facing path that can spell it) and pin the refusal. The minimal
 * document keeps the case fast: an empty providers array is legal, so the
 * verdict under test is the malformed selection, not a provider list error. */
const expectProviderIdOnlyRefused = async (app: Awaited<ReturnType<typeof openModels>>) => {
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  await app.clear("id:settings-raw-document");
  await app.type(
    "id:settings-raw-document",
    JSON.stringify({ schemaVersion: 1, providers: [], selection: { providerId: "s2api", modelId: "" } }),
  );
  await app.press("label:保存配置");
  await app.waitFor("id:settings-save-issues");
  const text = app.texts().join("\n");
  expect(text).toContain("selection.modelId");
  expect(text).toContain("model id is required");
  // The failed save did not become the serving document.
  const still = JSON.parse(app.value("id:settings-raw-document") ?? "") as Record<string, unknown>;
  expect((still.selection as Record<string, unknown>).providerId).toBe("s2api");
  expect((still.selection as Record<string, unknown>).modelId).toBe("");
};

const openAddSheet = async (app: Awaited<ReturnType<typeof openModels>>) => {
  await app.waitFor("id:provider-add");
  await app.press("label:添加 Provider");
  await app.waitFor("id:provider-add-dialog");
};

const startCustom = async (app: Awaited<ReturnType<typeof openModels>>) => {
  await openAddSheet(app);
  await app.press("id:provider-add-custom");
  await app.waitFor("id:provider-add-endpoint");
};

const continueToCredential = async (
  app: Awaited<ReturnType<typeof openModels>>,
  endpoint: string,
) => {
  await app.type("id:provider-add-endpoint", endpoint);
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
};

test("TUI: 添加 Provider——首屏是可搜索的预设网格，含自定义/导入入口", async () => {
  const app = await openModels();
  await openAddSheet(app);

  // The first screen is browse: search + grouped presets + the two tools.
  expect(app.shows("id:provider-add-search")).toBe(true);
  expect(app.shows("id:provider-add-preset-openai")).toBe(true);
  expect(app.shows("id:provider-add-preset-ollama")).toBe(true);
  // Terminal: the preset tile keeps its previous lucide mark and draws no
  // provider image (the pure terminal decision is tested with the mapping).
  expect(app.shows("id:provider-add-preset-logo-openai")).toBe(false);
  expect(app.shows("id:provider-add-custom")).toBe(true);
  expect(app.shows("id:provider-add-import")).toBe(true);
  expect(app.texts()).toContain("服务商");
  expect(app.texts()).toContain("第三方中转");
  expect(app.texts()).toContain("本机");

  // Search narrows the grid by name/host/model; a no-match query offers the
  // custom path instead of a fabricated tile.
  await app.type("id:provider-add-search", "kimi");
  await app.waitFor("id:provider-add-preset-moonshot");
  expect(app.shows("id:provider-add-preset-openai")).toBe(false);
  await app.clear("id:provider-add-search");
  await app.type("id:provider-add-search", "no-such-vendor");
  await app.waitFor("text:/没有找到/");
  expect(app.shows("id:provider-add-preset-openai")).toBe(false);

  // The custom tool opens the endpoint step with a protocol choice.
  await app.press("id:provider-add-custom");
  await app.waitFor("id:provider-add-endpoint");
  expect(app.shows("id:provider-add-protocol")).toBe(true);
  // The stored token is never the reader's label: the select must show the
  // localized protocol name, not `settings.models.protocol.*`.
  expect(app.texts().join("\n")).toContain("OpenAI 兼容");
  expect(app.texts().join("\n")).not.toContain("settings.models.protocol.");
  expect(app.value("id:provider-add-endpoint")).toBe("");
});

test("TUI: 添加 Provider——预设区域切换后地址跟随，自定义无密钥路径可完成", async () => {
  const app = await openModels();
  await openAddSheet(app);

  // A preset with two regions: the first is the default; picking Global swaps
  // the endpoint and the keys link target.
  await app.press("id:provider-add-preset-moonshot");
  await app.waitFor("id:provider-add-endpoint");
  expect(app.value("id:provider-add-endpoint")).toBe("https://api.moonshot.cn/v1");
  await app.press("id:provider-add-region-global");
  expect(app.value("id:provider-add-endpoint")).toBe("https://api.moonshot.ai/v1");

  // Back to browse, then the custom path: protocol, endpoint, id, no-key.
  await app.press("label:返回预设列表");
  await app.waitFor("id:provider-add-search");
  await app.press("id:provider-add-custom");
  await app.waitFor("id:provider-add-endpoint");
  await app.type("id:provider-add-endpoint", "http://localhost:9999/v1");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.type("id:provider-add-id", "local-test");
  await app.type("id:provider-add-name", "Local Test");
  await app.press("id:provider-add-no-key >> role:checkbox");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.type("id:provider-add-seed-model", "local-model");
  await app.press("id:provider-add-probe");

  // The fixture probe answers the live line-up; the models step selects one.
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");
  await app.press("id:provider-add-model-deepseek-v4.1-pro >> role:checkbox");
  expect(app.texts().join("\n")).toContain("已选 1 / 4");
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  expect(app.texts()).toContain("已添加 Local Test");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.scroll("id:settings-models-scroll", 4000);
  await app.waitFor("id:provider-card-local-test");
  expect(app.texts()).toContain("Local Test");
});

test("TUI: 添加 Provider——重复 id 与重复地址就地报错，不进入下一步", async () => {
  const app = await openModels();
  await openAddSheet(app);

  // Duplicate id: an existing provider's id is refused at the credential step.
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.clear("id:provider-add-id");
  await app.type("id:provider-add-id", "s2api");
  await app.press("id:provider-add-continue");
  await app.waitFor("text:/已被 S2API 使用/");
  expect(app.shows("id:provider-add-id")).toBe(true);
  expect(app.shows("id:provider-add-seed-model")).toBe(false);

  // Duplicate endpoint: back to the endpoint step, point it at S2API's address.
  await app.press("label:返回区域与地址");
  await app.waitFor("id:provider-add-endpoint");
  await app.clear("id:provider-add-endpoint");
  await app.type("id:provider-add-endpoint", "https://s2api.top/v1");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-endpoint-conflict");
  expect(app.texts().join("\n")).toContain("这个地址已被 S2API 使用");
  expect(app.shows("id:provider-add-endpoint-ack")).toBe(true);

  // Acknowledging the collision lets the flow continue (the same-service,
  // different-key case).
  await app.press("id:provider-add-endpoint-ack >> role:checkbox");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
});

test("TUI: 添加 Provider——复制保留地址/协议/引用，id 不冲突且完成新卡片", async () => {
  const app = await openModels();
  await app.waitFor("id:provider-copy-s2api");
  await app.press("label:复制 S2API");
  await app.waitFor("id:provider-add-dialog");

  // Copy mode opens on the endpoint step with a fresh id and the copy note.
  expect(app.value("id:provider-add-endpoint")).toBe("https://s2api.top/v1");
  expect(app.texts().join("\n")).toContain("复制自 S2API");
  expect(app.texts().join("\n")).toContain("共用这个地址");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  expect(app.value("id:provider-add-id")).toBe("s2api-copy");
  expect(app.texts().join("\n")).toContain("env:S2API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-flash");
  // The copied model is still selected (the probe answered it).
  expect(app.texts().join("\n")).toContain("已选 1 / 4");
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  await app.press("label:完成添加");
  await app.scroll("id:settings-models-scroll", 4000);
  await app.waitFor("id:provider-card-s2api-copy");
});

test("TUI: 添加 Provider——探测失败给出可读原因，可转手动模型并保存", async () => {
  const app = await openModels();
  await startCustom(app);
  await continueToCredential(app, "https://missing.example.com/v1");
  await app.type("id:provider-add-id", "missing-gw");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "MISSING_KEY");
  await app.press("text:/使用环境变量/");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.type("id:provider-add-seed-model", "manual-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-error");
  expect(app.texts().join("\n")).toContain("凭据不可用");

  // The manual path keeps the seed selected and allows finishing.
  await app.press("id:provider-add-manual-models");
  await app.waitFor("id:provider-add-manual-note");
  expect(app.texts().join("\n")).toContain("已选 1 / 1");
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  await app.press("label:完成添加");
  await app.scroll("id:settings-models-scroll", 4000);
  await app.waitFor("id:provider-card-missing-gw");
  expect(app.texts()).toContain("不可用");
});

test("TUI: 添加 Provider——探测后切到自定义再取消，草稿被移除不留半成品", async () => {
  const app = await openModels();
  await openAddSheet(app);

  // Probe a preset so the flow writes its temporary draft.
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-gemini-flash-3");

  // Walk back to browse and start a custom provider; the draft's id/secret
  // tracking must survive the mode switch.
  await app.press("label:返回连接测试");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("label:返回凭据");
  await app.waitFor("id:provider-add-id");
  await app.press("label:返回区域与地址");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("label:返回预设列表");
  await app.waitFor("id:provider-add-search");
  await app.press("id:provider-add-custom");
  await app.waitFor("id:provider-add-endpoint");

  // Cancel: the draft provider written for openai is removed again.
  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.waitFor("id:provider-card-openai", { state: "gone", timeout: 10_000 });
  await app.scroll("id:settings-models-scroll", 4000);
  expect(app.shows("id:provider-card-openai")).toBe(false);
});

test("TUI: 添加 Provider——粘贴导入两个 Provider，一次保存并显示成功摘要", async () => {
  const app = await openModels();
  await openAddSheet(app);
  await app.press("id:provider-add-import");
  await app.waitFor("id:provider-add-import-text");
  const payload = JSON.stringify([
    {
      id: "import-one",
      name: "Import One",
      api: { type: "openai-chat-completions", baseUrl: "https://import-one.example/v1" },
      access: { type: "none" },
      modelIds: ["deepseek-v4.1-flash"],
    },
    {
      id: "import-two",
      api: { type: "openai-chat-completions", baseUrl: "https://import-two.example/v1" },
      access: { type: "none" },
      modelIds: [],
    },
  ]);
  await app.type("id:provider-add-import-text", payload);
  await app.press("id:provider-add-import-parse");
  await app.waitFor("id:provider-add-import-preview");
  expect(app.texts().join("\n")).toContain("2 个可导入");
  await app.press("id:provider-add-import-save");
  await app.waitFor("id:provider-add-success-title");
  expect(app.texts()).toContain("已导入 2 个 Provider");
  await app.press("label:完成添加");
  await app.scroll("id:settings-models-scroll", 4000);
  await app.waitFor("id:provider-card-import-one");
  expect(app.shows("id:provider-card-import-two")).toBe(true);
});

test("TUI: 添加 Provider——密钥库禁用时凭据默认引用模式，不展示内部配置键", async () => {
  const app = await openModelsWithoutSecrets();
  await startCustom(app);
  await continueToCredential(app, "https://local.example.com/v1");
  await app.type("id:provider-add-id", "local-ref");
  await app.waitFor("id:provider-add-credential-reference");

  // With no secret box the service-key mode cannot save; the reference mode is
  // usable and the internal configuration key is never echoed.
  expect(app.shows("id:provider-add-credential-service-key")).toBe(false);
  expect(app.texts().join("\n")).toContain("服务端尚未启用密钥存储");
  expect(app.texts().join("\n")).not.toContain("KEEL_SECRET_KEY");
});

test("TUI: 添加 Provider——服务密钥模式不会保存隐藏的引用草稿", async () => {
  const app = await openModels();
  await startCustom(app);
  await continueToCredential(app, "https://stale.example.com/v1");
  await app.type("id:provider-add-id", "stale-ref");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("label:服务密钥");
  await app.press("id:provider-add-continue");
  await app.waitFor("text:/请粘贴服务密钥/");
  expect(app.shows("id:provider-add-id")).toBe(true);
  expect(app.shows("id:provider-add-seed-model")).toBe(false);
});

test("TUI: 添加 Provider——配置读取被拒时显示无权限状态与重试", async () => {
  const app = await open(HARNESS, {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: {
      params: {
        fixture: true,
        settingsError: "403 forbidden: model settings are not readable for this account",
      },
    },
  });
  await app.waitFor("id:provider-add");
  await app.press("label:添加 Provider");
  await app.waitFor("id:provider-add-settings-error");
  const text = app.texts().join("\n");
  expect(text).toContain("没有权限读取模型配置");
  expect(text).toContain("403 forbidden");
  expect(app.shows("id:provider-add-preset-openai")).toBe(false);
});

// ---- independent review fixes (head b2df4c6f) -----------------------------

const openModelsWithSecrets = (extra: Record<string, unknown> = {}) =>
  open(HARNESS, { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true, secretsHarness: true, ...extra } } });

const saveAddServiceKey = async (app: Awaited<ReturnType<typeof openModels>>, key: string) => {
  await app.type("id:provider-add-credential-service-key", key);
  await app.press("id:provider-add-credential-save");
  await app.waitFor("id:provider-add-credential-preview");
};

const scrollToSecrets = async (app: Awaited<ReturnType<typeof openModels>>) => {
  await app.scroll("id:settings-models-scroll", 8000);
};

test("TUI: 添加 Provider——取消成功时草稿与本次新建的密钥一起清理", async () => {
  const app = await openModelsWithSecrets();
  await openAddSheet(app);

  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await saveAddServiceKey(app, "sk-first-0123456789-aaaaaa");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");

  // Cancel after the draft exists: the provider row AND the secret this flow
  // wrote must both be gone (the old bug left a card pointing at no key).
  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.scroll("id:settings-models-scroll", 0);
  await app.waitFor("id:provider-card-openai", { state: "gone", timeout: 10_000 });
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai", { state: "gone", timeout: 10_000 });
  expect(app.shows("id:secret-preview-provider_openai")).toBe(false);
  expect(app.texts()).not.toContain("provider_openai");
});

test("TUI: 添加 Provider——草稿删除失败时保留密钥并可从列表重试", async () => {
  // The probe's draft save is settings save #1; the cancel cleanup is #2 and
  // is rejected with a 409, so the draft row stays. The retry is save #3.
  const app = await openModelsWithSecrets({ fixtureFailSettingsSaveNumber: 2 });
  await openAddSheet(app);

  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await saveAddServiceKey(app, "sk-first-0123456789-aaaaaa");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");

  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.waitFor("id:provider-add-cleanup-notice");
  // The failed cleanup kept BOTH halves: the draft card remains and the secret
  // is not deleted (no "card in, key gone" state).
  await app.scroll("id:settings-models-scroll", 0);
  await app.waitFor("id:provider-card-openai");
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai");
  expect(app.texts()).toContain("provider_openai");

  // Retry: delete the draft first, then its secret, and clear the notice.
  await app.scroll("id:settings-models-scroll", -8000);
  await app.press("id:provider-add-cleanup-retry");
  await app.waitFor("id:provider-add-cleanup-notice", { state: "gone", timeout: 10_000 });
  await app.waitFor("id:provider-card-openai", { state: "gone", timeout: 10_000 });
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai", { state: "gone", timeout: 10_000 });
});

test("TUI: 添加 Provider——遗留草稿保存为正式 Provider 后重试清理不会删除", async () => {
  // Save #1 is the probe draft, #2 is the rejected cleanup, #3 is the reader
  // saving the leftover card as a formal provider.
  const app = await openModelsWithSecrets({ fixtureFailSettingsSaveNumber: 2 });
  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await saveAddServiceKey(app, "sk-first-0123456789-aaaaaa");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");

  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.waitFor("id:provider-add-cleanup-notice");

  // The leftover card is a normal provider: open it, rename it and save. It is
  // now a formal Provider, not an abandoned draft.
  await app.scroll("id:settings-models-scroll", 8000);
  await app.press("label:配置 OpenAI");
  await app.waitFor("id:provider-config-dialog");
  await app.clear("id:provider-config-name");
  await app.type("id:provider-config-name", "Formal OpenAI");
  await app.press("label:保存并生效");
  await app.waitFor("id:provider-config-dialog", { state: "gone" });
  await app.waitFor("text:/Formal OpenAI/");

  // Retry must detect the changed row, stop, and delete neither the provider
  // nor its secret.
  await app.scroll("id:settings-models-scroll", -8000);
  await app.press("id:provider-add-cleanup-retry");
  await app.waitFor("id:provider-add-cleanup-notice", { state: "gone", timeout: 10_000 });
  await app.scroll("id:settings-models-scroll", 8000);
  await app.waitFor("id:provider-card-openai");
  expect(app.texts()).toContain("Formal OpenAI");
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai");
  expect(app.texts()).toContain("provider_openai");
}, 60_000);

test("TUI: 添加 Provider——改 ID 后重新保存密钥，取消不会留下旧密钥", async () => {
  const app = await openModelsWithSecrets();
  await openAddSheet(app);

  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await saveAddServiceKey(app, "sk-first-0123456789-aaaaaa");

  // Change the candidate id, then save a second key: both writes were made by
  // this flow and both must be tracked.
  await app.clear("id:provider-add-id");
  await app.type("id:provider-add-id", "openai-two");
  await saveAddServiceKey(app, "sk-second-0123456789-bbbbbb");
  await app.waitFor("text:/sk-sec…bbbbbb/");

  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai", { state: "gone", timeout: 10_000 });
  await app.waitFor("id:secret-preview-provider_openai_two", { state: "gone", timeout: 10_000 });
});

test("TUI: 添加 Provider——覆盖已有同名密钥后取消不会删掉原密钥", async () => {
  const app = await openModelsWithSecrets();
  // Pre-create the exact secret name the direct-credential route derives.
  await scrollToSecrets(app);
  await app.type("id:secret-name", "provider_openai");
  await app.type("id:secret-value", "preexisting-tenant-key");
  await app.press("id:settings-secret-save");
  await app.waitFor("id:secret-preview-provider_openai");
  await app.scroll("id:settings-models-scroll", -8000);

  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await saveAddServiceKey(app, "sk-first-0123456789-aaaaaa");

  // The write overwrote a pre-existing tenant row, so cancel must NOT delete
  // it: only secrets this flow created are its to remove.
  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai");
  expect(app.texts()).toContain("provider_openai");
}, 60_000);

test("TUI: 添加 Provider——保存密钥在途时取消被禁用，完成后取消无孤儿", async () => {
  const app = await openModelsWithSecrets({ fixtureCredentialDelayMs: 1200 });
  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.type("id:provider-add-credential-service-key", "sk-first-0123456789-aaaaaa");
  await app.press("id:provider-add-credential-save");

  // While the write is in flight every exit is refused: a close now would
  // reset the flow and the settling write would attach its secret to nobody.
  expect(app.enabled("label:取消添加")).toBe(false);
  expect(app.enabled("id:provider-add-credential-save")).toBe(false);

  await app.waitFor("id:provider-add-credential-preview", { timeout: 20_000 });
  expect(app.enabled("label:取消添加")).toBe(true);
  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai", { state: "gone", timeout: 10_000 });
}, 40_000);

test("TUI: 添加 Provider——保存密钥在途时关闭控件不丢弹层，流程最终成功", async () => {
  // A long in-flight credential write leaves room to press the sg close
  // control while providerAddFlowBusy() is true.
  const app = await openModelsWithSecrets({ fixtureCredentialDelayMs: 6000 });
  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.type("id:provider-add-credential-service-key", "sk-first-0123456789-aaaaaa");
  await app.press("id:provider-add-credential-save");
  expect(app.enabled("label:取消添加")).toBe(false);
  // In flight: the sg close control must not dismiss the dialog. Its click
  // reaches closeProviderAdd's early return (not the guard); the native Escape
  // path that pins closeGuard={providerAddFlowBusy} is the test below.
  await app.press("label:关闭");
  await app.wait(250);
  expect(app.shows("id:provider-add-dialog")).toBe(true);
  expect(app.texts()).toContain("服务密钥");
  expect(app.enabled("label:取消添加")).toBe(false);

  // Once the write settles the flow continues to success with no orphan key.
  await app.waitFor("id:provider-add-credential-preview", { timeout: 20_000 });
  expect(app.enabled("label:取消添加")).toBe(true);
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");
  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai", { state: "gone", timeout: 10_000 });
}, 60_000);

test("TUI: 添加 Provider——保存密钥在途时原生 Escape 不关闭弹层，busy 结束后 Escape 正常关闭", async () => {
  // The close control goes through onOpenChange(false) and is refused by
  // closeProviderAdd's early return even without closeGuard; native Escape
  // dismisses the dialog layer itself, so only closeGuard={providerAddFlowBusy}
  // keeps the dialog and the flow alive while the write is in flight.
  const app = await openModelsWithSecrets({ fixtureCredentialDelayMs: 6000 });
  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.type("id:provider-add-credential-service-key", "sk-first-0123456789-aaaaaa");
  await app.press("id:provider-add-credential-save");
  expect(app.enabled("label:取消添加")).toBe(false);

  // In flight: native Escape must not dismiss the dialog.
  await app.keyboard.press("escape");
  await app.wait(250);
  expect(app.shows("id:provider-add-dialog")).toBe(true);
  expect(app.texts()).toContain("服务密钥");
  expect(app.enabled("label:取消添加")).toBe(false);

  // Once the write settles the flow is no longer busy; Escape now closes.
  await app.waitFor("id:provider-add-credential-preview", { timeout: 20_000 });
  expect(app.enabled("label:取消添加")).toBe(true);
  await app.keyboard.press("escape");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await scrollToSecrets(app);
  await app.waitFor("id:secret-preview-provider_openai", { state: "gone", timeout: 10_000 });
}, 60_000);

test("TUI: 添加 Provider——不在途时关闭控件正常关闭弹层", async () => {
  const app = await openModels();
  await openAddSheet(app);
  expect(app.shows("id:provider-add-dialog")).toBe(true);
  await app.press("label:关闭");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  expect(app.shows("id:provider-add-dialog")).toBe(false);
});

test("TUI: 添加 Provider——探测草稿不算已添加，点同一预设继续新流程", async () => {
  const app = await openModels();
  await openAddSheet(app);

  // Probe openai so the flow writes its temporary draft.
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");

  // Back to browse. The openai tile is the flow's own draft, not an added
  // provider: it must not offer "open the existing configuration".
  await app.press("label:返回连接测试");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("label:返回凭据");
  await app.waitFor("id:provider-add-id");
  await app.press("label:返回区域与地址");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("label:返回预设列表");
  await app.waitFor("id:provider-add-search");
  expect(app.accessibility("id:provider-add-preset-openai")?.label).toBe("添加 OpenAI");
  expect(app.texts().filter((text) => text === "已添加").length).toBe(1);

  // Selecting the same preset starts a NEW flow; it must not close the sheet
  // and asynchronously delete the draft while opening the editor.
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  expect(app.shows("id:provider-config-dialog")).toBe(false);
  expect(app.shows("id:provider-add-dialog")).toBe(true);
  expect(app.value("id:provider-add-endpoint")).toBe("https://api.openai.com/v1");

  // Cancel from the new flow removes the draft written by the first one.
  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.waitFor("id:provider-card-openai", { state: "gone", timeout: 10_000 });
});

test("TUI: 添加 Provider——本机 no-key 预设卡片已配置，配置对话框可保存", async () => {
  const app = await openModels();
  await openAddSheet(app);
  await app.press("id:provider-add-preset-ollama");
  await app.waitFor("id:provider-add-endpoint");
  expect(app.value("id:provider-add-endpoint")).toBe("http://localhost:11434/v1");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  expect(app.accessibility("role:checkbox[本机服务，无需密钥]")?.checked).toBeTruthy();
  expect(app.shows("id:provider-add-credential")).toBe(false);
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");
  await app.press("id:provider-add-model-deepseek-v4.1-pro >> role:checkbox");
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });

  // The server treats access.type:none as credential-free; the card says so
  // instead of 「凭据未设置」/「未配置」.
  await app.scroll("id:settings-models-scroll", 8000);
  await app.waitFor("id:provider-card-ollama");
  expect(app.texts().filter((text) => text === "已配置").length).toBe(4);
  expect(app.texts()).toContain("无需密钥");
  expect(app.texts()).not.toContain("凭据未设置");

  // The editor must be able to save this provider without inventing a key.
  await app.press("label:配置 Ollama");
  await app.waitFor("id:provider-config-dialog");
  expect(app.accessibility("role:checkbox[本机服务，无需密钥]")?.checked).toBeTruthy();
  expect(app.shows("id:provider-config-credential")).toBe(false);
  await app.press("label:保存并生效");
  await app.waitFor("id:provider-config-dialog", { state: "gone" });
  expect(app.texts().join("\n")).not.toContain("请粘贴服务密钥");
});

test("TUI: 添加 Provider——凭据引用只收名字，粘入密钥值会被拒绝且不回显", async () => {
  const app = await openModels();
  await startCustom(app);
  await continueToCredential(app, "https://ref-check.example.com/v1");
  await app.type("id:provider-add-id", "ref-check");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "sk-live-0123456789-abcdefghijklmnop");
  // The inline check names the mistake the moment the value is typed; the
  // pasted value itself is never echoed (summary, title or derived line).
  await app.waitFor("id:provider-add-credential-query-error");
  expect(app.texts().join("\n")).toContain("不要把密钥值粘贴到这里");
  const whileTyping = app.texts().join("\n");
  expect(whileTyping).not.toContain("sk-live-0123456789-abcdefghijklmnop");
  expect(app.shows("id:provider-add-seed-model")).toBe(false);

  // A real name still works.
  await app.clear("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "REF_CHECK_KEY");
  await app.waitFor("text:/使用环境变量/");
  await app.press("text:/使用环境变量/");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
});

test("TUI: 添加 Provider——导入时本流程草稿不算已存在，导入替换草稿", async () => {
  const app = await openModels();
  await openAddSheet(app);

  // Write the draft first.
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");

  // Browse → import with the draft's own id: it is replaced, not a duplicate.
  await app.press("label:返回连接测试");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("label:返回凭据");
  await app.waitFor("id:provider-add-id");
  await app.press("label:返回区域与地址");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("label:返回预设列表");
  await app.waitFor("id:provider-add-search");
  await app.press("id:provider-add-import");
  await app.waitFor("id:provider-add-import-text");
  await app.type(
    "id:provider-add-import-text",
    JSON.stringify({
      id: "openai",
      name: "Imported OpenAI",
      api: { type: "openai-responses", baseUrl: "https://api.openai.com/v1" },
      access: { type: "none" },
      modelIds: ["gpt-5.4"],
    }),
  );
  await app.press("id:provider-add-import-parse");
  await app.waitFor("id:provider-add-import-preview");
  expect(app.texts().join("\n")).toContain("1 个可导入");
  expect(app.texts().join("\n")).not.toContain("已经存在");
  await app.press("id:provider-add-import-save");
  await app.waitFor("id:provider-add-success-title");
  expect(app.texts()).toContain("已导入 1 个 Provider");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.waitFor("id:provider-card-openai");
  expect(app.count("id:provider-card-openai")).toBe(1);
});

// ---- file import (change keel-provider-file-import, issue #39) -------------
//
// A file pick is scripted on the headless engine (`app.onPick`); the terminal
// and the web target run a real host without a scripted picker, so those faces
// assert their own intake instead: the terminal keeps the paste path and says
// file selection is unavailable; the web build shows the same file entry.

const encoder = new TextEncoder();

/** The host the opened app runs as, carried on the harness scroll's
 * accessible name (idiom:os). */
const harnessTarget = async (app: Awaited<ReturnType<typeof openModels>>) => {
  const label = app.accessibility("id:settings-models-scroll")?.label ?? "";
  const line = label.startsWith("target=") ? label : "";
  const [idiom = "", os = ""] = line.slice("target=".length).split(":");
  return { idiom, os };
};

const pickerTestsRun = (target: { idiom: string; os: string }) =>
  target.idiom !== "terminal" && target.os !== "web";

/** The terminal face: no fake button, an explicit reason, the paste path. */
const assertTerminalImportFace = (app: Awaited<ReturnType<typeof openModels>>) => {
  expect(app.shows("id:provider-add-import-file")).toBe(false);
  expect(app.shows("id:provider-add-import-file-unsupported")).toBe(true);
  expect(app.texts().join("\n")).toContain("终端宿主不支持系统文件选择");
  expect(app.shows("id:provider-add-import-text")).toBe(true);
};

const jsonPick = (name: string, value: unknown) => ({
  name,
  type: "application/json",
  data: encoder.encode(JSON.stringify(value)),
});
const rawPick = (name: string, text: string) => ({
  name,
  type: "application/json",
  data: encoder.encode(text),
});

const openImportStep = async (app: Awaited<ReturnType<typeof openModels>>) => {
  await openAddSheet(app);
  await app.press("id:provider-add-import");
  await app.waitFor("id:provider-add-import-text");
};

const providerPayload = (id: string, host: string) => ({
  id,
  name: id,
  api: { type: "openai-chat-completions", baseUrl: `https://${host}/v1` },
  access: { type: "none" },
  modelIds: ["deepseek-v4.1-flash"],
});

test("TUI: 添加 Provider——导入步骤选择 JSON 文件后自动解析并可保存", async () => {
  const app = await openModels();
  await openImportStep(app);
  const target = await harnessTarget(app);
  if (target.idiom === "terminal") {
    assertTerminalImportFace(app);
    return;
  }
  if (!pickerTestsRun(target)) {
    // The web build keeps the same entry; a real browser picker is not
    // scripted by the test runtime, so this asserts the information arch.
    expect(app.shows("id:provider-add-import-file")).toBe(true);
    expect(app.texts().join("\n")).toContain("选择 JSON 文件");
    return;
  }
  app.onPick(() => [
    jsonPick("providers.json", [
      providerPayload("file-one", "file-one.example"),
      providerPayload("file-two", "file-two.example"),
    ]),
  ]);
  await app.press("id:provider-add-import-file");
  await app.waitFor("id:provider-add-import-preview");
  expect(app.texts().join("\n")).toContain("2 个可导入");
  expect(app.texts().join("\n")).toContain("providers.json");
  expect(app.value("id:provider-add-import-text")).toContain('"file-one"');
  await app.press("id:provider-add-import-save");
  await app.waitFor("id:provider-add-success-title");
  expect(app.texts()).toContain("已导入 2 个 Provider");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.scroll("id:settings-models-scroll", 4000);
  await app.waitFor("id:provider-card-file-one");
  expect(app.shows("id:provider-card-file-two")).toBe(true);
});

test("TUI: 添加 Provider——取消文件选择是正常态，不改内容不报错", async () => {
  const app = await openModels();
  await openImportStep(app);
  const target = await harnessTarget(app);
  if (!pickerTestsRun(target)) {
    if (target.idiom === "terminal") assertTerminalImportFace(app);
    return;
  }
  await app.type("id:provider-add-import-text", "kept text");
  app.onPick(() => null);
  await app.press("id:provider-add-import-file");
  await app.waitUntil(() => app.picks().length === 1);
  await app.wait(20);
  expect(app.shows("id:provider-add-import-file-error")).toBe(false);
  expect(app.value("id:provider-add-import-text")).toBe("kept text");
  expect(app.shows("id:provider-add-import-preview")).toBe(false);
});

test("TUI: 添加 Provider——文件内容不是 JSON 时可见报错，不写文档", async () => {
  const app = await openModels();
  await openImportStep(app);
  const target = await harnessTarget(app);
  if (!pickerTestsRun(target)) {
    if (target.idiom === "terminal") assertTerminalImportFace(app);
    return;
  }
  app.onPick(() => [rawPick("broken.json", "{not json")]);
  await app.press("id:provider-add-import-file");
  await app.waitFor("id:provider-add-import-errors");
  const text = app.texts().join("\n");
  expect(text).toContain("不是合法的 JSON");
  expect(text).toContain("broken.json");
  expect(app.enabled("id:provider-add-import-save")).toBe(false);
});

test("TUI: 添加 Provider——文件导入复用重复 id 校验，保存被禁用", async () => {
  const app = await openModels();
  await openImportStep(app);
  const target = await harnessTarget(app);
  if (!pickerTestsRun(target)) {
    if (target.idiom === "terminal") assertTerminalImportFace(app);
    return;
  }
  app.onPick(() => [jsonPick("dupes.json", [providerPayload("s2api", "s2api.top")])]);
  await app.press("id:provider-add-import-file");
  await app.waitFor("id:provider-add-import-errors");
  expect(app.texts().join("\n")).toContain("已经存在");
  expect(app.enabled("id:provider-add-import-save")).toBe(false);
});

test("TUI: 添加 Provider——没有文件选择权限时可见报错，粘贴路径仍可用", async () => {
  const probe = await openModels();
  await openImportStep(probe);
  const target = await harnessTarget(probe);
  if (!pickerTestsRun(target)) {
    if (target.idiom === "terminal") assertTerminalImportFace(probe);
    return;
  }
  const app = await open(HARNESS, {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
    modules: {
      nsh: {
        "Picker.pickFiles": () => {
          throw Object.assign(
            new Error('the picker is not granted: add "picker": true to capabilities in nsh.json'),
            { code: "ERR_ACCESS_DENIED" },
          );
        },
      },
    },
  });
  await openImportStep(app);
  await app.press("id:provider-add-import-file");
  await app.waitFor("id:provider-add-import-file-error");
  const text = app.texts().join("\n");
  expect(text).toContain("没有文件选择权限");
  expect(text).toContain("仍可粘贴 JSON");

  // The step is not dead: pasting the same payload still parses.
  await app.type(
    "id:provider-add-import-text",
    JSON.stringify(providerPayload("after-denial", "after-denial.example")),
  );
  await app.press("id:provider-add-import-parse");
  await app.waitFor("id:provider-add-import-preview");
  expect(app.texts().join("\n")).toContain("1 个可导入");
});

test("TUI: 添加 Provider——原生拖放只有路径时给出可见指引，不静默", async () => {
  const probe = await openModels();
  await openImportStep(probe);
  const target = await harnessTarget(probe);
  if (!pickerTestsRun(target)) {
    if (target.idiom === "terminal") assertTerminalImportFace(probe);
    return;
  }
  // NSH's native desktops report a drop as `file:` URIs with no bytes; a
  // headless macOS app is the platform that behaves that way. The step must
  // name the action that does work, never do nothing.
  const app = await open(HARNESS, {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
    platform: "macos",
  });
  await openImportStep(app);
  await app.dropFiles("id:provider-add-import-text", ["file:///tmp/keel-provider-drag.json"]);
  await app.waitFor("id:provider-add-import-file-error");
  const text = app.texts().join("\n");
  expect(text).toContain("拖放只提供文件路径");
  expect(text).toContain("选择 JSON 文件");
  expect(app.value("id:provider-add-import-text")).toBe("");
  // The native hint never promises a drop it cannot read.
  expect(text).not.toContain("把文件拖到这里");
});


// ---- fresh deployment: no default selection (issue #55) -------------------

test("TUI: 添加 Provider——无默认选择的新部署可保存草稿探测并完成首个默认模型", async () => {
  const app = await openModelsNoSelection();
  await app.waitFor("id:settings-current");
  await app.waitFor("text:/还没有默认模型/");

  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");

  // The draft save is accepted (the flow reaches the models step). Before the
  // fix this stopped at the server's selection.modelId rejection.
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");
  expect(app.texts().join("\n")).not.toContain("a default selection is required");

  // Pick the first model and finish: the final save writes the default.
  await app.press("id:provider-add-model-deepseek-v4.1-pro >> role:checkbox");
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.waitFor("id:settings-default-model");
  const settled = app.texts().join("\n");
  expect(settled).toContain("openai/deepseek-v4.1-pro");
  expect(settled).not.toContain("还没有默认模型");
});

test("TUI: 添加 Provider——无默认选择时取消草稿回到无 selection 原状", async () => {
  const app = await openModelsNoSelection();
  await app.waitFor("id:settings-current");
  await app.waitFor("text:/还没有默认模型/");

  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");

  // Cancel removes the draft row and leaves the document without a selection.
  await app.press("label:取消添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.waitFor("id:provider-card-openai", { state: "gone", timeout: 10_000 });
  await app.scroll("id:settings-models-scroll", 0);
  await app.waitFor("text:/还没有默认模型/");
  expect(app.texts().join("\n")).not.toContain("openai/");
});

test("TUI: 高级文档——无默认部署拒绝 providerId-only 选择", async () => {
  // The raw editor is the one reader-facing path that can spell an arbitrary
  // selection, so it pins the fixture/server verdict the add flow relies on:
  // a providerId with no modelId is refused with selection.modelId even while
  // no serving default exists — it must not fall into the "no default yet"
  // allowance.
  const app = await openModelsNoSelection();
  await app.waitFor("text:/还没有默认模型/");
  await expectProviderIdOnlyRefused(app);
});

test("TUI: 高级文档——已有默认时同样拒绝 providerId-only 选择", async () => {
  // The same candidate on a serving-default deployment: same field path and
  // message, not the "clearing the default" refusal.
  const app = await openModels();
  await app.waitFor("id:settings-default-model");
  await expectProviderIdOnlyRefused(app);
});

test("TUI: 添加 Provider——第 4 步显示每个模型探测到的参数与来源", async () => {
  const app = await openModels();
  await openAddSheet(app);
  // A preset the fixture can authenticate, so the probe answers the live
  // line-up and the models step is reachable.
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-flash");

  // Every discovered model carries its facts and a source badge in the
  // reader's words: catalog facts for the built-in ids, the upstream's
  // published facts for one, and the conservative default labeled 未识别 for
  // the rest.
  const text = () => app.texts().join("\n");
  expect(text()).toContain("128K 上下文 · 8,192 输出 · 工具 · 思考 off/low/medium/high");
  expect(app.shows("id:provider-add-model-source-deepseek-v4.1-flash")).toBe(true);
  expect(text()).toContain("内置目录");
  expect(text()).toContain("上游探测");
  expect(text()).toContain("262,144 上下文 · 16,384 输出");
  expect(text()).toContain("未识别");
  expect(text()).toContain("上游与内置目录都没有这个模型的参数");

  // The parameters are editable: the panel pre-fills from the probe row, and a
  // change is visible in the preview before saving.
  await app.press("id:provider-add-model-capability-deepseek-v4.1-flash");
  await app.waitFor("id:provider-add-capability-panel");
  expect(app.value("id:provider-add-capability-context")).toBe("128000");
  expect(app.value("id:provider-add-capability-max-output")).toBe("8192");
  expect(text()).toContain("预览：128K 上下文 · 8,192 输出 · 工具 · 思考 off/low/medium/high");
  await app.clear("id:provider-add-capability-context");
  await app.type("id:provider-add-capability-context", "200000");
  expect(text()).toContain("预览：200K 上下文 · 8,192 输出 · 工具 · 思考 off/low/medium/high");
  // The edit lives in the draft, so it survives reopening the panel.
  await app.press("id:provider-add-capability-close");
  await app.press("id:provider-add-model-capability-deepseek-v4.1-flash");
  await app.waitFor("id:provider-add-capability-panel");
  expect(app.value("id:provider-add-capability-context")).toBe("200000");

  // Finishing writes exactly the group the reader changed as one exact
  // providerModelRules entry; untouched groups are not restated.
  await app.press("id:provider-add-model-deepseek-v4.1-flash >> role:checkbox");
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const document = JSON.parse(app.value("id:settings-raw-document") ?? "") as Record<string, unknown>;
  const rules = (document.providerModelRules as Array<Record<string, unknown>>) ?? [];
  const rule = rules.find(
    (row) => row.providerId === "openai" && row.modelId === "deepseek-v4.1-flash",
  ) as Record<string, unknown>;
  expect(rule).toBeDefined();
  const properties = (rule.config as Record<string, unknown>).properties as Record<string, unknown>;
  expect(properties.contextWindow).toBe(200000);
  // Only the changed group is restated: no fabricated image/tools/reasoning.
  expect(Object.keys(properties)).toEqual(["contextWindow"]);
});

test("TUI: 添加 Provider——探测失败后手动模型没有参数时给明确空态，不伪造", async () => {
  const app = await openModels();
  await startCustom(app);
  await continueToCredential(app, "https://missing.example.com/v1");
  await app.type("id:provider-add-id", "manual-params");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "MISSING_KEY");
  await app.press("text:/使用环境变量/");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.type("id:provider-add-seed-model", "manual-only-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-manual-models");
  await app.press("id:provider-add-manual-models");
  await app.waitFor("id:provider-add-manual-note");

  // The manually added id was never in a probe answer, so its parameter panel
  // is an explicit empty state, not a fabricated capability.
  await app.press("id:provider-add-model-capability-manual-only-model");
  await app.waitFor("id:provider-add-capability-empty");
  expect(app.texts().join("\n")).toContain("没有探测到这个模型的参数");
  expect(app.value("id:provider-add-capability-context")).toBe("");
  expect(app.value("id:provider-add-capability-max-output")).toBe("");
});

test("TUI: 添加 Provider——探测用模型填上游显示名时归一成 wire id，保存只写 id", async () => {
  const app = await openModels();
  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");

  // The fixture's upstream-published row carries a label that differs from its
  // id (`DeepSeek V4.1 Pro Preview` for `deepseek-v4.1-pro`). Typing the label
  // must select the wire id the request will carry (issue #82).
  await app.clear("id:provider-add-seed-model");
  await app.type("id:provider-add-seed-model", "DeepSeek V4.1 Pro Preview");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");
  const text = () => app.texts().join("\n");
  // The label resolved to the wire id: exactly that row is selected (the box
  // renders beside its own label), not the id the reader never typed.
  expect(text()).toContain("已选 1 /");
  // The row shows the published label and keeps the wire id beside it.
  expect(app.shows("id:provider-add-model-id-deepseek-v4.1-pro")).toBe(true);
  expect(text()).toContain("DeepSeek V4.1 Pro Preview");

  // The label search rule is pinned by the pure test
  // (probe-capabilities.test.ts: probeModelMatchesQuery); the fixture answers
  // four models, so this screen has no search field to type into.

  // Saving the selection writes the wire id, never the label.
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const document = JSON.parse(app.value("id:settings-raw-document") ?? "") as Record<string, unknown>;
  const providers = (document.providers as Array<Record<string, unknown>>) ?? [];
  const openai = providers.find((row) => row.id === "openai") as Record<string, unknown>;
  expect(openai.modelIds as string[]).toEqual(["deepseek-v4.1-pro"]);
});

test("TUI: 添加 Provider——探测用模型填大小写不同的 wire id 仍归一并选中", async () => {
  // The old code only pushed a resolved id when matchedBy was display_name, so
  // a case-insensitive id match (GROUP/FREE for group/free) resolved to the
  // exact wire id but was never selected. The resolved id must be pushed
  // whenever it is in the live set.
  const app = await openModels();
  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "A6API_KEY");
  await app.press("label:A6API_KEY");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");

  await app.clear("id:provider-add-seed-model");
  await app.type("id:provider-add-seed-model", "DEEPSEEK-V4.1-PRO");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-pro");
  const text = () => app.texts().join("\n");
  expect(text()).toContain("已选 1 /");
  // The exact wire id is selected; the toast path is shared with the display
  // name test above (a TUI run does not render the flash line in its text).

  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const document = JSON.parse(app.value("id:settings-raw-document") ?? "") as Record<string, unknown>;
  const providers = (document.providers as Array<Record<string, unknown>>) ?? [];
  const openai = providers.find((row) => row.id === "openai") as Record<string, unknown>;
  expect(openai.modelIds as string[]).toEqual(["deepseek-v4.1-pro"]);
});

// ---- issue #669: catalog match defaults in the provider-add models step ----

test("TUI: 添加 Provider——手动模型自动查询目录，套用后在保存时写成精确规则", async () => {
  const app = await openModels();
  await startCustom(app);
  await continueToCredential(app, "https://catalog-add.example.com/v1");
  await app.type("id:provider-add-id", "catalog-add");
  await app.press("label:凭据引用");
  await app.waitFor("id:provider-add-credential-reference");
  await app.type("id:provider-add-credential-reference", "MISSING_KEY");
  await app.press("text:/使用环境变量/");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.type("id:provider-add-seed-model", "gpt-5.2");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-manual-models");
  await app.press("id:provider-add-manual-models");
  await app.waitFor("id:provider-add-manual-note");

  // The seed model had no probe row, so the models step asked the catalog on
  // its own: the card shows the creator mark and exact match, and the facts
  // render in the reader's words.
  await app.waitFor("id:provider-add-model-catalog-card-gpt-5.2");
  const text = () => app.texts().join("\n");
  expect(text()).toContain("GPT-5.2");
  expect(text()).toContain("提供方 openai");
  expect(app.shows("id:provider-add-model-catalog-card-gpt-5.2-confirmed")).toBe(true);

  // Apply the catalog defaults: the draft panel opens prefilled from the
  // catalog row, and the preview reflects it.
  await app.press("id:provider-add-model-catalog-apply-gpt-5.2");
  await app.waitFor("id:provider-add-capability-panel");
  expect(app.value("id:provider-add-capability-context")).toBe("400000");
  expect(app.value("id:provider-add-capability-max-output")).toBe("128000");
  expect(text()).toContain("预览：400K 上下文 · 128K 输出 · 工具 · 图片 · 思考 off/low/medium/high/xhigh");

  // A later reader edit on the panel is additive: save writes the applied
  // catalog config plus only that edited field.
  await app.clear("id:provider-add-capability-context");
  await app.type("id:provider-add-capability-context", "512000");
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  await app.press("label:完成添加");
  await app.waitFor("id:provider-add-dialog", { state: "gone" });
  await app.scroll("id:settings-models-scroll", 4000);
  await app.press("label:原始配置文档");
  const document = JSON.parse(app.value("id:settings-raw-document") ?? "") as Record<string, unknown>;
  const rules = (document.providerModelRules as Array<Record<string, unknown>>) ?? [];
  const rule = rules.find((row) => row.providerId === "catalog-add" && row.modelId === "gpt-5.2") as
    | Record<string, unknown>
    | undefined;
  expect(rule).toBeDefined();
  const properties = (rule?.config as Record<string, unknown>).properties as Record<string, unknown>;
  expect(properties.contextWindow).toBe(512000);
  expect(properties.supportsNativeWebSearch).toBe(true);
  expect((properties.inputFormat as Record<string, unknown>).image).toBe(true);
  expect(((rule?.config as Record<string, unknown>).options as Record<string, unknown>).maxOutputTokens).toEqual({ max: 128000 });
});
