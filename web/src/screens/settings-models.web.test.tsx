// Browser-target geometry for Settings › 模型接入 (change keel-models-390,
// issue #103 batch 3 P0-2).
//
// The TUI host is an in-memory terminal: it wraps instead of clipping, so a
// facts line that runs past a 390 card is still "visible" there and the TUI
// cases cannot tell the clipped layout from the fixed one. These cases run the
// same app in a real browser viewport, where the card's `overflow: hidden`
// cuts what is past its content edge and `layout()` reports the real box:
//
//   cd web && nsh test --target web src/screens/settings-models.web.test.tsx
//
// Other targets return at once: `forward()` rejects with
// ERR_NSH_TEST_UNSUPPORTED outside the browser, and their green is vacuous.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { openSettings } from "./shell-test-helpers";
import { openSettingsSection } from "./settings-test-helpers";

/** Whether these tests run on the browser target. Only it has a forward
 * history; any other rejection is a real error and must fail the case. */
async function browserTarget(view: Awaited<ReturnType<typeof open>>) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

setLocale("zh-CN");
const right = (box: { x: number; width: number }) => box.x + box.width;

/** Scroll the settings content in small steps until `id` is fully on screen.
 * The phone layout's vertical rhythm moved with the settings IA (#145), so a
 * fixed scroll offset would measure the previous layout's position; this walks
 * the reader's own gesture until the target is visible. */
async function scrollIntoView(
  view: Awaited<ReturnType<typeof open>>,
  id: string,
  step = 160,
): Promise<ReturnType<typeof view.layout>> {
  for (let i = 0; i < 60; i += 1) {
    const box = view.layout(`id:${id}`);
    if (box && !box.clipped) return box;
    await view.scroll("id:settings-content", step);
  }
  return view.layout(`id:${id}`);
}

/** The card's content right edge at 390 (390 viewport, 68px rail, 16px page
 * padding, 1px border, 16px card padding). The design asserts `right <= 356`. */
const PHONE_CARD_CONTENT_RIGHT = 356;

/** The 390 default card's two leaf texts: capability, then the price sentence
 * with its unit attached (the unit is never its own orphaned line). */
const PHONE_FACTS = [
  "上下文 128K · 输出上限 8,192",
  "输入价 USD 0.27 · 输出价 USD 1.10 · 每 1M tokens",
];

/** The desktop's wrapping line: three segment boxes, so the unit never breaks
 * between 每 and 1M. */
const DESKTOP_FACTS = [
  "上下文 128K · 输出上限 8,192 ·",
  "输入价 USD 0.27 · 输出价 USD 1.10",
  "· （每 1M tokens）",
];

async function openModels(width: number) {
  // Open the section through the desktop shell, then resize to the target:
  // the browser host's phone More sheet is a separate S2-A interaction whose
  // synthetic press this geometry suite does not need. Resizing also exercises
  // the live reflow into the phone layout the geometry cases assert.
  const startWidth = Math.max(width, 1280);
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: startWidth,
    host: { params: { fixture: true } },
  });
  await openSettings(view);
  await view.waitFor("id:settings-page", { timeout: 30_000 });
  await openSettingsSection(view, "models");
  if (width !== startWidth) {
    // The TUI shard runs this `.web.test` too and vacates it through
    // `browserTarget`; `setViewport` is unsupported there, so return before
    // the geometry steps and let `browserTarget` skip the case.
    try {
      await view.setViewport(width, 844);
    } catch (error) {
      const code = (error as { code?: string }).code;
      const message = error instanceof Error ? error.message : String(error);
      if (code === "ERR_NSH_TEST_UNSUPPORTED" || /terminal viewport/.test(message)) return view;
      throw error;
    }
    await view.waitFor(width <= 767 ? "id:native-mobile-nav" : "id:native-secondary-nav", {
      timeout: 10_000,
    });
  }
  await view.waitFor("id:settings-default-facts", { timeout: 30_000 });
  return view;
}

test("WEB: 390 模型接入——四段事实在卡片内容内，参数/配置命中区 ≥44", async () => {
  const view = await openModels(390);
  if (!(await browserTarget(view))) return;

  // P02-02: the settings scroll view is not wider than the phone.
  const content = view.layout("id:settings-content");
  expect(content).toBeDefined();
  expect(content!.x).toBeGreaterThanOrEqual(0);
  expect(right(content!)).toBeLessThanOrEqual(390.5);

  // P02-01/P02-03: the default card's facts and the first Provider model's
  // facts each end inside the card's content edge (356), unclipped.
  const defaultCard = view.layout("id:settings-current");
  const defaultFacts = view.layout("id:settings-default-facts");
  const providerFacts = view.layout("id:provider-model-facts-s2api-deepseek-v4.1-flash");
  const providerCard = view.layout("id:provider-card-s2api");
  expect(defaultCard).toBeDefined();
  expect(defaultFacts).toBeDefined();
  expect(providerCard).toBeDefined();
  expect(providerFacts).toBeDefined();
  expect(defaultFacts!.clipped).toBe(false);
  expect(providerFacts!.clipped).toBe(false);
  expect(right(defaultFacts!)).toBeLessThanOrEqual(PHONE_CARD_CONTENT_RIGHT + 0.5);
  expect(right(providerFacts!)).toBeLessThanOrEqual(PHONE_CARD_CONTENT_RIGHT + 0.5);
  expect(right(defaultFacts!)).toBeLessThanOrEqual(right(defaultCard!));
  expect(right(providerFacts!)).toBeLessThanOrEqual(right(providerCard!));

  // Each leaf is its own line and none is cut; every one keeps 12px prose.
  for (const text of PHONE_FACTS) {
    const leaf = view.layout(`id:settings-default-facts >> text:${text}`);
    expect(leaf).toBeDefined();
    expect(leaf!.clipped).toBe(false);
    expect(right(leaf!)).toBeLessThanOrEqual(PHONE_CARD_CONTENT_RIGHT + 0.5);
    expect(view.spanStyle(`id:settings-default-facts >> text:${text}`).fontSize).toBeGreaterThanOrEqual(12);
  }
  for (const text of PHONE_FACTS) {
    const leaf = view.layout(`id:provider-model-facts-s2api-deepseek-v4.1-flash >> text:${text}`);
    expect(leaf).toBeDefined();
    expect(leaf!.clipped).toBe(false);
    expect(right(leaf!)).toBeLessThanOrEqual(PHONE_CARD_CONTENT_RIGHT + 0.5);
  }

  // P02-04: the model row's 参数 and the provider's 配置 are 44px targets.
  // The provider footer is below the phone's first viewport; scroll it in so
  // `clipped` measures the layout, not the scroll position.
  const params = await scrollIntoView(view, "provider-model-edit-s2api-deepseek-v4.1-flash");
  const configure = await scrollIntoView(view, "provider-configure-s2api");
  expect(params).toBeDefined();
  expect(configure).toBeDefined();
  expect(params!.width).toBeGreaterThanOrEqual(44);
  expect(params!.height).toBeGreaterThanOrEqual(44);
  expect(configure!.height).toBeGreaterThanOrEqual(44);
  expect(params!.clipped).toBe(false);
  expect(configure!.clipped).toBe(false);

  // P02-10: the new vocabulary is on the page; the old ambiguous sentence is
  // not.
  const text = view.texts().join("\n");
  expect(text).toContain("上下文 128K");
  expect(text).toContain("输出上限 8,192");
  expect(text).toContain("输入价 USD 0.27");
  expect(text).toContain("输出价 USD 1.10");
  expect(text).toContain("每 1M tokens");
  expect(text).not.toContain("8,192 输出");
  expect(text).not.toContain("输入 USD 0.27");

  // The normal path has one action; 重新读取 is failure recovery only.
  expect(view.shows("id:settings-change-default")).toBe(true);
  expect(view.shows("id:settings-refresh-models")).toBe(false);

  // The purpose sentence keeps the card's full width: 更换 moved below it, so
  // the line no longer splits 在飞 under a 44px action column.
  const sentence = view.layout(
    "id:settings-current >> text:配置保存后立即生效，无需重启；在飞的任务继续用旧配置跑完。",
  );
  expect(sentence).toBeDefined();
  expect(sentence!.width).toBeGreaterThan(240);
  expect(sentence!.height).toBeLessThanOrEqual(40);

  // 390 stacks the facts under the name (not beside it).
  const rowName = view.layout("id:provider-model-s2api-deepseek-v4.1-flash");
  const rowFacts = view.layout("id:provider-model-facts-s2api-deepseek-v4.1-flash");
  expect(rowName).toBeDefined();
  expect(rowFacts).toBeDefined();
  expect(rowFacts!.y).toBeGreaterThan(rowName!.y);

  // #126: a complete config with an unresolvable credential must not read
  // 可执行. The Anthropic row carries exactly that shape.
  const anthropicState = await scrollIntoView(view, "provider-model-state-anthropic-claude-sonnet-5");
  expect(anthropicState).toBeDefined();
  expect(anthropicState!.clipped).toBe(false);
  const anthropicTexts = view.texts();
  // The human sentence is the primary line; the server's English stays below.
  expect(anthropicTexts.join("\n")).toContain("不可用：没有找到环境变量 ANTHROPIC_API_KEY");
  expect(anthropicTexts.join("\n")).toContain("access.env (ANTHROPIC_API_KEY) is not set");
}, 120_000);

test("WEB: 390 Provider 页脚——凭据独占一行，复制+配置右对齐同排且 44px", async () => {
  const view = await openModels(390);
  if (!(await browserTarget(view))) return;
  // Anthropic's long env name is the case that used to orphan 配置.
  const card = view.layout("id:provider-card-anthropic");
  const copy = view.layout("id:provider-copy-anthropic");
  const configure = view.layout("id:provider-configure-anthropic");
  const credential = view.layout("id:provider-card-anthropic >> text:env:ANTHROPIC_API_KEY");
  expect(card).toBeDefined();
  expect(copy).toBeDefined();
  expect(configure).toBeDefined();
  expect(credential).toBeDefined();
  const centerY = (box: { y: number; height: number }) => box.y + box.height / 2;
  expect(Math.abs(centerY(copy!) - centerY(configure!))).toBeLessThanOrEqual(2);
  expect(copy!.width).toBeGreaterThanOrEqual(44);
  expect(copy!.height).toBeGreaterThanOrEqual(44);
  expect(configure!.height).toBeGreaterThanOrEqual(44);
  expect(right(copy!)).toBeLessThanOrEqual(configure!.x);
  // The cluster hugs the card's content right edge, and sits below the
  // credential row (not squeezed beside it).
  expect(Math.abs(right(configure!) - (right(card!) - 17))).toBeLessThanOrEqual(2);
  expect(configure!.y).toBeGreaterThan(credential!.y);
}, 120_000);

test("WEB: 390 模型参数——摘要+能力+价格首屏可见，高级默认折叠", async () => {
  const view = await openModels(390);
  if (!(await browserTarget(view))) return;
  await view.press("id:provider-model-edit-s2api-deepseek-v4.1-flash");
  await view.waitFor("id:model-metadata-dialog");
  await view.waitFor("id:model-pricing-input");
  const dialog = view.layout("id:model-metadata-dialog");
  const price = view.layout("id:model-pricing-input");
  expect(dialog).toBeDefined();
  expect(price).toBeDefined();
  expect(price!.clipped).toBe(false);
  expect(price!.y + price!.height).toBeLessThanOrEqual(844);
  expect(view.texts()).toContain("摘要");
  expect(view.shows("id:model-input-image")).toBe(false);
  // P2 (#126): the 高级 trigger is a real 44px touch target at 390 (the kit's
  // fixed 32px button used to keep the hit area at 32). S3 B2 sg fields are
  // 36pt, so scroll the dialog to the trigger before measuring its box.
  for (let i = 0; i < 20; i += 1) {
    const box = view.layout("id:model-advanced");
    if (box && !box.clipped) break;
    await view.scroll("id:model-metadata-dialog-scroll", 160);
  }
  const trigger = view.layout("id:model-advanced");
  expect(trigger).toBeDefined();
  expect(trigger!.height).toBeGreaterThanOrEqual(44);
  expect(trigger!.clipped).toBe(false);
  await view.press("id:model-advanced");
  await view.waitFor("id:model-input-image");
}, 120_000);

test("WEB: 390 诊断触发器——按钮本体 44px", async () => {
  const view = await openModels(390);
  if (!(await browserTarget(view))) return;
  // The same kit trigger on the page's 诊断 disclosure: the 44px floor applies
  // to every touch-host CollapsibleTrigger, not only the dialog's 高级. The
  // diagnostics table sits inside the 高级 disclosure, so open that first.
  const advanced = await scrollIntoView(view, "settings-advanced");
  expect(advanced).toBeDefined();
  expect(advanced!.height).toBeGreaterThanOrEqual(44);
  await view.press("id:settings-advanced");
  await view.waitFor("id:settings-models-diagnostics");
  const trigger = await scrollIntoView(view, "settings-models-diagnostics");
  expect(trigger).toBeDefined();
  expect(trigger!.height).toBeGreaterThanOrEqual(44);
  expect(trigger!.clipped).toBe(false);
  await view.press("id:settings-models-diagnostics");
  await view.waitFor("text:/能力执行门/");
}, 120_000);

for (const width of [640, 767]) {
  test(`WEB: ${width} 模型接入——文字「参数」与「配置」仍是 44px 命中区`, async () => {
    const view = await openModels(width);
    if (!(await browserTarget(view))) return;
    const params = view.layout("id:provider-model-edit-s2api-deepseek-v4.1-flash");
    const configure = view.layout("id:provider-configure-s2api");
    expect(params).toBeDefined();
    expect(configure).toBeDefined();
    // 640 is the icon→text threshold; 767 is the last touch-host width. Both
    // sides of the threshold must keep the 44px floor.
    expect(params!.width).toBeGreaterThanOrEqual(44);
    expect(params!.height).toBeGreaterThanOrEqual(44);
    expect(configure!.height).toBeGreaterThanOrEqual(44);
    expect(params!.clipped).toBe(false);
    expect(configure!.clipped).toBe(false);
  }, 120_000);
}

for (const width of [1024, 1280, 1440]) {
  test(`WEB: ${width} 模型接入——事实行允许换行但不裁切`, async () => {
    const view = await openModels(width);
    if (!(await browserTarget(view))) return;

    const defaultCard = view.layout("id:settings-current");
    const defaultFacts = view.layout("id:settings-default-facts");
    const providerCard = view.layout("id:provider-card-s2api");
    const providerFacts = view.layout("id:provider-model-facts-s2api-deepseek-v4.1-flash");
    expect(defaultCard).toBeDefined();
    expect(defaultFacts).toBeDefined();
    expect(providerCard).toBeDefined();
    expect(providerFacts).toBeDefined();
    expect(defaultFacts!.clipped).toBe(false);
    expect(providerFacts!.clipped).toBe(false);
    expect(right(defaultFacts!)).toBeLessThanOrEqual(right(defaultCard!));
    expect(right(providerFacts!)).toBeLessThanOrEqual(right(providerCard!));

    // The wide line is three segment boxes; every one is unclipped and 12px.
    for (const text of DESKTOP_FACTS) {
      const leaf = view.layout(`id:settings-default-facts >> text:${text}`);
      expect(leaf).toBeDefined();
      expect(leaf!.clipped).toBe(false);
      expect(right(leaf!)).toBeLessThanOrEqual(right(defaultCard!));
      expect(view.spanStyle(`id:settings-default-facts >> text:${text}`).fontSize).toBeGreaterThanOrEqual(12);
      const providerLeaf = view.layout(
        `id:provider-model-facts-s2api-deepseek-v4.1-flash >> text:${text}`,
      );
      expect(providerLeaf).toBeDefined();
      expect(providerLeaf!.clipped).toBe(false);
      expect(right(providerLeaf!)).toBeLessThanOrEqual(right(providerCard!));
    }
    // The unit box stays one line (no 每 / 1M tokens break).
    const unit = view.layout(`id:settings-default-facts >> text:· （每 1M tokens）`);
    expect(unit).toBeDefined();
    expect(unit!.height).toBeLessThanOrEqual(20);

    // §2.4 density: name + facts + 参数 share one row at 1280 (not stacked).
    // Scroll the provider card into the viewport first: `layout` returns null
    // for a view that is entirely off screen.
    await view.scroll("id:settings-content", 400);
    const name = view.layout("id:provider-model-s2api-deepseek-v4.1-flash");
    const facts = view.layout("id:provider-model-facts-s2api-deepseek-v4.1-flash");
    const params = view.layout("id:provider-model-edit-s2api-deepseek-v4.1-flash");
    expect(name).toBeDefined();
    expect(facts).toBeDefined();
    expect(params).toBeDefined();
    const centerY = (box: { y: number; height: number }) => box.y + box.height / 2;
    expect(Math.abs(centerY(facts!) - centerY(params!))).toBeLessThanOrEqual(12);
    expect(Math.abs(centerY(name!) - centerY(params!))).toBeLessThanOrEqual(12);
    expect(name!.x).toBeLessThan(facts!.x);
    expect(right(facts!)).toBeLessThanOrEqual(params!.x + 2);

    const text = view.texts().join("\n");
    expect(text).toContain("输出上限");
    expect(text).toContain("输入价");
    expect(text).toContain("输出价");
    expect(text).toContain("每 1M tokens");
  }, 120_000);
}

test("WEB: 390 权限面——点名 model.read 与租户管理员，不渲染模型卡", async () => {
  const view = await open("./settings-models.harness.tsx", {
    width: 390,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, denyModelRead: true } },
  });
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:settings-models-permission", { timeout: 30_000 });
  const text = view.texts().join("\n");
  expect(text).toContain("没有查看模型配置的权限");
  expect(text).toContain("model.read");
  expect(text).toContain("租户管理员");
  // The server's raw 403 is not the page's copy, and the normal surface is
  // behind the wall.
  expect(view.shows("id:settings-default-model")).toBe(false);
  expect(view.shows("id:provider-card-s2api")).toBe(false);
});
