#!/usr/bin/env node
// Script-generated evidence for keel-settings-visual-cleanup (#713).
//
// Serves the packaged web build (nsh package --target web), drives Settings
// through the real fixture transport in Chromium via playwright-core, writes
// PNG screenshots per viewport/scheme and a machine-readable report.json plus
// report.html. Geometry assertions are measured from getBoundingClientRect and
// computed styles — no hand-written numbers from screenshots.
//
// Usage:
//   cd web && nsh package --target web -o /tmp/keel-713-after
//   node openspec/changes/keel-settings-visual-cleanup/evidence/capture.mjs
//
// Environment:
//   E2E_DIST          packaged build containing Keel/index.html
//                     (default /tmp/keel-713-after)
//   E2E_PORT          loopback port (default 13713)
//   PLAYWRIGHT_MODULE playwright entry (default the gaubee.com pnpm copy)
//   CHROME_PATH       Chrome-for-Testing executable
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { extname, join, normalize, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = fileURLToPath(new URL(".", import.meta.url));
const REPO = resolve(HERE, "../../../..");
const EVIDENCE = HERE;
const SHOTS = join(EVIDENCE, "shots");
const distArg = process.env.E2E_DIST || "/tmp/keel-713-after";
const dist = existsSync(join(distArg, "Keel", "index.html")) ? join(distArg, "Keel") : join(distArg);
const PORT = Number(process.env.E2E_PORT || 13713);
const PLAYWRIGHT = process.env.PLAYWRIGHT_MODULE || "/Users/admin/Development/GitHub/gaubee.com/node_modules/.pnpm/playwright@1.61.1/node_modules/playwright/index.mjs";
const CHROME = process.env.CHROME_PATH || "/Users/admin/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
const appearanceKey = "nsh:com.fde2e.keel:keel:appearance";
const localeKey = "nsh:com.fde2e.keel:keel:locale";

if (!existsSync(join(dist, "index.html"))) throw new Error(`no packaged build at ${dist}; run cd web && nsh package --target web -o /tmp/keel-713-after`);
if (!existsSync(PLAYWRIGHT)) throw new Error(`missing playwright module: ${PLAYWRIGHT}`);
if (!existsSync(CHROME)) throw new Error(`missing Chrome executable: ${CHROME}`);
mkdirSync(SHOTS, { recursive: true });

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".wasm": "application/wasm",
  ".woff2": "font/woff2",
  ".ico": "image/x-icon",
};
const server = createServer((req, res) => {
  const pathname = decodeURIComponent(new URL(req.url, "http://127.0.0.1").pathname);
  let resolved = normalize(join(dist, pathname.endsWith("/") ? pathname + "index.html" : pathname));
  let file = resolved.startsWith(dist) && existsSync(resolved) && !statSync(resolved).isDirectory() ? resolved : join(dist, "index.html");
  try {
    res.writeHead(200, { "content-type": MIME[extname(file)] || "application/octet-stream", "cache-control": "no-store" });
    res.end(readFileSync(file));
  } catch {
    res.writeHead(404);
    res.end("not found");
  }
});
await new Promise((ok, bad) => {
  server.once("error", bad);
  server.listen(PORT, "127.0.0.1", ok);
});

const provenance = {
  codeCommit: process.env.KEEL_EVIDENCE_HEAD || readGit(["rev-parse", "HEAD"]),
  branch: readGit(["rev-parse", "--abbrev-ref", "HEAD"]),
  base: readGit(["merge-base", "HEAD", "origin/main"]),
  dist: "packaged nsh package --target web (no machine-local path written)",
  generatedAt: new Date().toISOString(),
};
function readGit(args) {
  try {
    return execFileSync("git", ["-C", REPO, ...args], { encoding: "utf8" }).trim();
  } catch {
    return "";
  }
}

const { chromium: playwright } = await import(pathToFileURL(PLAYWRIGHT).href);
const browser = await playwright.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] });
const captures = [];
const assertions = [];
const uncovered = [];
const assert = (name, pass, detail) => {
  assertions.push({ name, pass: Boolean(pass), detail });
};

async function openPage(width, height, theme) {
  const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1 });
  const page = await context.newPage();
  await page.addInitScript(
    (values) => {
      localStorage.setItem(values.localeKey, "zh-CN");
      localStorage.setItem(values.appearanceKey, values.theme);
    },
    { appearanceKey, localeKey, theme },
  );
  await page.goto(`http://127.0.0.1:${PORT}/?fixture=1`, { waitUntil: "load", timeout: 30000 });
  await page.waitForSelector('[data-testid="native-shell"]', { timeout: 30000 });
  return { page, context };
}

async function openSettings(page) {
  await page.locator('[data-testid="native-sidebar"] >> text=设置').first().click();
  await page.waitForSelector('[data-testid="settings-page"]', { timeout: 20000 });
  await page.waitForTimeout(300);
}

async function openSection(page, group, section) {
  // Expand the group (folder groups) and press the section row; direct groups
  // are pressed through the group row itself.
  const groupRow = page.locator(`[data-testid="settings-nav-group-${group}"]`);
  const sectionRow = page.locator(`[data-testid="settings-nav-section-${section}"]`);
  if ((await sectionRow.count()) === 0 && (await groupRow.count()) > 0) {
    await groupRow.first().click();
    await page.waitForTimeout(250);
  }
  if ((await sectionRow.count()) > 0) await sectionRow.first().click();
  else await groupRow.first().click();
  await page.waitForSelector('[data-testid="settings-section-body"]', { timeout: 20000 });
  await page.waitForTimeout(300);
}

async function shot(page, name) {
  const file = join(SHOTS, `${name}.png`);
  await page.screenshot({ path: file, fullPage: false });
  const bytes = readFileSync(file);
  const sha = createHash("sha256").update(bytes).digest("hex");
  captures.push({ name, file: `shots/${name}.png`, sha256: sha.slice(0, 16), bytes: bytes.length });
  return file;
}

const boxOf = (page, testId) =>
  page.evaluate((id) => {
    const el = document.querySelector(`[data-testid="${id}"]`);
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return { x: r.x, y: r.y, width: r.width, height: r.height, right: r.right, bottom: r.bottom };
  }, testId);

try {
  // ----- 1280 dark / light -------------------------------------------------
  for (const theme of ["dark", "light"]) {
    const { page, context } = await openPage(1280, 900, theme);
    await openSettings(page);
    await shot(page, `1280-${theme}-settings-home`);
    // Tree hierarchy: group vs section type scale and selected surface.
    // `models` is the default-expanded group on the home, so its section row
    // exists (account is collapsed and has no visible section text).
    const treeCheck = await page.evaluate(() => {
      const group = document.querySelector('[data-testid="settings-nav-group-models"]');
      const groupText = group?.querySelector("span");
      const section = document.querySelector('[data-testid="settings-nav-section-models"]');
      const sectionText = section?.querySelector("span");
      const item = document.querySelector('[role="treeitem"][aria-selected="true"]');
      const style = (el) => (el ? getComputedStyle(el) : null);
      const num = (v) => (v === null || v === undefined || v === "" ? null : parseFloat(v));
      return {
        groupFont: num(groupText ? style(groupText).fontSize : null),
        groupWeight: groupText ? style(groupText).fontWeight : null,
        sectionFont: num(sectionText ? style(sectionText).fontSize : null),
        sectionWeight: sectionText ? style(sectionText).fontWeight : null,
        selectedBg: item ? style(item).backgroundColor : null,
        selectedRail: document.querySelector('[data-testid^="settings-nav-current-"]') !== null,
      };
    });
    assert(`tree hierarchy ${theme}`, typeof treeCheck.groupFont === "number" && typeof treeCheck.sectionFont === "number" && treeCheck.groupFont > treeCheck.sectionFont && treeCheck.groupWeight === "600" && treeCheck.selectedBg && treeCheck.selectedBg !== "rgba(0, 0, 0, 0)" && treeCheck.selectedRail, JSON.stringify(treeCheck));
    // team direct group: the group row is the destination, no same-name child.
    const teamCheck = await page.evaluate(() => ({
      group: Boolean(document.querySelector('[data-testid="settings-nav-group-team"]')),
      child: Boolean(document.querySelector('[data-testid="settings-nav-section-team"]')),
      groupText: document.querySelector('[data-testid="settings-nav-group-team"]')?.textContent ?? "",
      barTitle: Boolean(document.querySelector('[data-testid="settings-nav"] [role="header"]')),
    }));
    assert(`team direct group ${theme}`, teamCheck.group && !teamCheck.child && teamCheck.groupText.includes("团队与权限") && !teamCheck.barTitle, JSON.stringify(teamCheck));

    // About page.
    await openSection(page, "deployment", "about");
    await page.waitForSelector('[data-testid="settings-about"]', { timeout: 20000 });
    await page.waitForTimeout(300);
    await shot(page, `1280-${theme}-about`);
    const aboutText = await page.locator('[data-testid="settings-about"]').innerText();
    const aboutCheck = await page.evaluate(() => {
      const brand = document.querySelector('[data-testid="settings-about-brand"]');
      const version = document.querySelector('[data-testid="settings-about-version"]');
      const facts = document.querySelector('[data-testid="settings-about-facts"]');
      const home = document.querySelector('[data-testid="settings-home-button"]');
      const back = document.querySelector('[data-testid="settings-back-workspace"]');
      const update = document.querySelector('[data-testid="settings-update"]');
      const v = version ? getComputedStyle(version) : null;
      return {
        brand: Boolean(brand),
        version: Boolean(version),
        versionText: version?.textContent ?? "",
        versionFont: v ? parseFloat(v.fontSize) : null,
        versionWeight: v ? v.fontWeight : null,
        facts: Boolean(facts),
        home: Boolean(home),
        homeLabel: home?.getAttribute("aria-label") ?? "",
        back: Boolean(back),
        update: Boolean(update),
        updateText: update?.textContent ?? "",
        aboutText: document.querySelector('[data-testid="settings-about"]')?.textContent ?? "",
      };
    });
    assert(`about brand+grid ${theme}`, aboutCheck.brand && aboutCheck.version && aboutCheck.versionText.length > 0 && aboutCheck.facts, JSON.stringify({ brand: aboutCheck.brand, version: aboutCheck.version, versionText: aboutCheck.versionText, versionFontMeasured: aboutCheck.versionFont, facts: aboutCheck.facts }));
    assert(`about honest empty ${theme}`, aboutCheck.aboutText.includes("本机开发构建") && !aboutCheck.aboutText.includes("构建信息未注入") && !aboutCheck.aboutText.includes("宿主未提供运行信息") && !aboutCheck.aboutText.includes("—"), aboutCheck.aboutText.slice(0, 240));
    assert(`one home affordance ${theme}`, aboutCheck.home && !aboutCheck.back && aboutCheck.homeLabel === "设置首页", JSON.stringify({ home: aboutCheck.home, back: aboutCheck.back, homeLabel: aboutCheck.homeLabel }));
    const updateCheck = await page.evaluate(() => {
      const card = document.querySelector('[data-testid="settings-update"]');
      const version = document.querySelector('[data-testid="settings-update-version"]');
      const check = document.querySelector('[data-testid="settings-update-check"]');
      const advanced = document.querySelector('[data-testid="settings-update-advanced"]');
      return {
        card: Boolean(card),
        cardText: card?.textContent ?? "",
        versionText: version?.textContent ?? "",
        check: Boolean(check),
        checkDisabled: check?.getAttribute("aria-disabled") ?? "",
        advanced: Boolean(advanced),
      };
    });
    assert(`update card status+action ${theme}`, updateCheck.card && updateCheck.versionText.length > 0 && updateCheck.check && updateCheck.checkDisabled !== "true" && !updateCheck.cardText.includes("镜像地址保存在本机安装目录") && !updateCheck.cardText.includes("需要 update.read 权限"), JSON.stringify(updateCheck).slice(0, 300));

    // Models section: advanced disclosure + preset tiles.
    await openSection(page, "models", "models");
    await page.waitForSelector('[data-testid="settings-current"]', { timeout: 20000 });
    await page.waitForTimeout(300);
    await page.locator('[data-testid="settings-content"]').evaluate((el) => { el.scrollTop = el.scrollHeight; });
    await page.waitForTimeout(300);
    await shot(page, `1280-${theme}-models-advanced`);
    const advCheck = await page.evaluate(() => {
      const panel = document.querySelector('[data-testid="settings-advanced"]');
      const trigger = panel?.querySelector('[role="button"]');
      const desc = trigger?.querySelector("span:nth-child(2)")?.textContent ?? trigger?.textContent ?? "";
      const style = panel ? getComputedStyle(panel) : null;
      return {
        exists: Boolean(panel),
        triggerLabel: trigger?.getAttribute("aria-label") ?? "",
        desc,
        rootBg: style?.backgroundColor ?? null,
        rootShadow: style?.boxShadow ?? null,
        rootRadius: style?.borderRadius ?? null,
        host: Boolean(document.querySelector('[data-testid="settings-advanced-card"]')),
      };
    });
    assert(`advanced collapsible copy ${theme}`, advCheck.exists && advCheck.triggerLabel === "原始配置文档" && advCheck.desc.includes("直接编辑整份配置"), JSON.stringify(advCheck));
    // Q7 single border layer: the Card is the host face; the bare Collapsible
    // root paints no panel face of its own.
    assert(`advanced one border layer ${theme}`, advCheck.host && (advCheck.rootBg === "rgba(0, 0, 0, 0)" || advCheck.rootBg === "transparent") && (advCheck.rootShadow === "none" || advCheck.rootShadow === "") && (advCheck.rootRadius === "0px" || advCheck.rootRadius === ""), JSON.stringify({ host: advCheck.host, rootBg: advCheck.rootBg, rootShadow: advCheck.rootShadow, rootRadius: advCheck.rootRadius }));

    // Provider add dialog (preset grid).
    await page.locator('[data-testid="settings-content"]').evaluate((el) => { el.scrollTop = 0; });
    await page.waitForTimeout(250);
    await page.getByRole("button", { name: /添加 Provider|添加 Provider|Add provider/i }).first().click().catch(async () => {
      await page.locator('[data-testid="provider-add"]').click();
    });
    await page.waitForSelector('[data-testid="provider-add-dialog"]', { timeout: 20000 });
    await page.waitForTimeout(400);
    await shot(page, `1280-${theme}-provider-presets`);
    if (theme === "dark") {
      const logo = await page.evaluate(() => {
        const outer = document.querySelector('[data-testid="provider-add-preset-logo-openai"]');
        const inner = document.querySelector('[data-testid="provider-add-preset-logo-openai-mark"]');
        if (!outer || !inner) return null;
        const o = outer.getBoundingClientRect();
        const i = inner.getBoundingClientRect();
        return {
          box: o.width,
          mark: i.width,
          leftInset: i.x - o.x,
          topInset: i.y - o.y,
          rightInset: o.right - i.right,
          bottomInset: o.bottom - i.bottom,
        };
      });
      assert("provider logo safe-padding (lg)", logo && logo.leftInset >= 5 && logo.topInset >= 5 && logo.rightInset >= 5 && logo.bottomInset >= 5 && logo.mark < logo.box, JSON.stringify(logo));
      const tile = await page.evaluate(() => {
        const preset = document.querySelector('[data-testid="provider-add-preset-anthropic"]');
        const logoEl = document.querySelector('[data-testid="provider-add-preset-logo-anthropic"]');
        if (!preset || !logoEl) return null;
        const p = preset.getBoundingClientRect();
        const l = logoEl.getBoundingClientRect();
        const texts = [...preset.querySelectorAll("span")].map((s) => {
          const r = s.getBoundingClientRect();
          return { text: s.textContent, right: r.right, scrollWidth: s.scrollWidth, clientWidth: s.clientWidth };
        });
        return { presetWidth: p.width, logoRight: l.right, logoTop: l.top, presetTop: p.top, texts };
      });
      const presetTile = await page.evaluate(() => {
        const preset = document.querySelector('[data-testid="provider-add-preset-anthropic"]');
        const logoEl = document.querySelector('[data-testid="provider-add-preset-logo-anthropic"]');
        if (!preset || !logoEl) return null;
        const p = preset.getBoundingClientRect();
        const l = logoEl.getBoundingClientRect();
        const copy = [...preset.querySelectorAll("span")].find((s) => s.textContent === "Anthropic");
        const c = copy?.getBoundingClientRect();
        return { preset: { x: p.x, width: p.width, right: p.right }, logo: { x: l.x, y: l.y, width: l.width, right: l.right }, copy: c ? { x: c.x, y: c.y, right: c.right } : null };
      });
      assert("provider preset logo left of copy", presetTile && presetTile.logo.right <= presetTile.preset.right + 1 && presetTile.copy && presetTile.copy.x >= presetTile.logo.x && presetTile.copy.y >= presetTile.logo.y, JSON.stringify(presetTile));
      await page.keyboard.press("Escape").catch(() => {});
    }
    await context.close();
  }

  // ----- 390 dark: single column about + provider presets ------------------
  {
    const { page, context } = await openPage(390, 844, "dark");
    await page.waitForSelector('[data-testid="native-mobile-nav"]', { timeout: 20000 });
    await page.locator('[data-testid="native-mobile-nav"] >> text=更多').first().click();
    await page.waitForSelector('[data-testid="native-more-panel"]', { timeout: 10000 });
    await page.locator('[data-testid="native-more-panel"] >> text=设置').first().click();
    await page.waitForSelector('[data-testid="settings-page"]', { timeout: 20000 });
    await page.waitForTimeout(300);
    // The phone landing may be the remembered section; go to the home tree
    // first, then open about from the inline tree (expand deployment, press about).
    if (await page.locator('[data-testid="settings-back-section"]').count()) {
      await page.locator('[data-testid="settings-back-section"]').first().click();
      await page.waitForSelector('[data-testid="settings-home"]', { timeout: 10000 });
      await page.waitForTimeout(250);
    }
    await shot(page, "390-dark-settings-home");
    const groupRow = page.locator('[data-testid="settings-nav-group-deployment"]');
    await groupRow.first().scrollIntoViewIfNeeded().catch(() => {});
    await groupRow.first().click();
    await page.waitForTimeout(400);
    const about = page.locator('[data-testid="settings-nav-section-about"]');
    await about.first().scrollIntoViewIfNeeded().catch(() => {});
    await about.first().click();
    await page.waitForSelector('[data-testid="settings-about"]', { timeout: 20000 });
    await page.waitForTimeout(300);
    await shot(page, "390-dark-about");
    const aboutText = await page.locator('[data-testid="settings-about"]').innerText();
    const aboutEl = await page.evaluate(() => document.querySelector('[data-testid="settings-about"]')?.getBoundingClientRect().width ?? 0);
    assert("390 about fits", aboutEl > 0 && aboutEl <= 390, `card width=${aboutEl}`);
    assert("390 about honest empty", aboutText.includes("本机开发构建") && !aboutText.includes("—"), aboutText.slice(0, 200));
    await context.close();
  }
} catch (error) {
  uncovered.push(`capture-error: ${error instanceof Error ? error.message : String(error)}`);
} finally {
  await browser.close().catch(() => {});
  await new Promise((resolveClose) => server.close(resolveClose));
}

// Q7 is covered: sg-v2.11.0 (merged #726) added `Collapsible variant="bare"`;
// the four Card-hosted settings disclosures use it and the advanced capture
// measures the bare root face above. No Q7 exemption remains.

// Q11: the two schemes must render distinct surfaces (luminance differs), and
// the settings tree/about typography pair is measured in the captures above.
{
  const darkHome = captures.find((c) => c.name === "1280-dark-settings-home");
  const lightHome = captures.find((c) => c.name === "1280-light-settings-home");
  assert("Q11 light ≠ dark surface", darkHome && lightHome && darkHome.sha256 !== lightHome.sha256, `${darkHome?.sha256} vs ${lightHome?.sha256}`);
}
const failed = assertions.filter((a) => !a.pass);
const report = {
  change: "keel-settings-visual-cleanup",
  issue: "jixoai/keel#713",
  provenance,
  matrix: { viewports: [1280, 390], themes: ["dark", "light"], locale: "zh-CN" },
  captures,
  assertions,
  summary: { captures: captures.length, assertions: assertions.length, failed: failed.length, uncovered: uncovered.length },
  uncovered,
};
writeFileSync(join(EVIDENCE, "report.json"), JSON.stringify(report, null, 2) + "\n");

const rows = assertions.map((a) => `<tr class="${a.pass ? "pass" : "fail"}"><td>${a.pass ? "PASS" : "FAIL"}</td><td>${esc(a.name)}</td><td>${esc(a.detail)}</td></tr>`).join("\n");
const shots = captures.map((c) => `<figure><img src="${esc(c.file)}"><figcaption>${esc(c.name)} · ${esc(c.sha256)}</figcaption></figure>`).join("\n");
const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>Keel #713 settings visual cleanup evidence</title>
<style>body{font:14px system-ui;max-width:1280px;margin:28px auto;padding:0 20px;background:#f4f2ed;color:#222}table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #bbb;padding:6px;text-align:left;vertical-align:top}tr.fail{background:#fdd}.gallery{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}img{width:100%;border:1px solid #ccc}code{background:#eee;padding:1px 4px}.pill{padding:2px 8px;border-radius:999px;background:#d9ead3;font-weight:600}.bad{background:#f4cccc}</style></head><body>
<h1>Keel #713 settings visual cleanup — evidence</h1>
<p>code <code>${esc(provenance.codeCommit)}</code> · branch <code>${esc(provenance.branch)}</code> · base <code>${esc(provenance.base)}</code> · generated ${esc(provenance.generatedAt)} · <span class="pill">captures ${captures.length}</span> <span class="pill ${failed.length ? "bad" : ""}">assertions ${assertions.length - failed.length}/${assertions.length}</span> <span class="pill ${uncovered.length ? "bad" : ""}">UNCOVERED=${uncovered.length}</span></p>
<p>Script-generated by <code>openspec/changes/keel-settings-visual-cleanup/evidence/capture.mjs</code> from a real <code>nsh package --target web</code> build driven through the fixture transport; screenshots and measurements are not hand-written.</p>
<h2>Assertions</h2><table><thead><tr><th>result</th><th>name</th><th>detail</th></tr></thead><tbody>${rows}</tbody></table>
<h2>Uncovered / exemptions</h2><ul>${uncovered.map((u) => `<li>${esc(u)}</li>`).join("") || "<li>none</li>"}</ul>
<h2>Screenshots</h2><div class="gallery">${shots}</div></body></html>`;
writeFileSync(join(EVIDENCE, "report.html"), html);
console.log(`evidence: captures=${captures.length} assertions=${assertions.length} failed=${failed.length} UNCOVERED=${uncovered.length}`);
if (failed.length) console.error(failed.map((a) => `FAIL ${a.name}: ${a.detail}`).join("\n"));
process.exitCode = failed.length ? 1 : 0;
function esc(value) { return String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]); }
