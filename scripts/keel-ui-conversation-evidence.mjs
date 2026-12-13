#!/usr/bin/env node
// Working conversation #228 · 2026-12-13, selectors refreshed 2026-12-14 for
// the kit approval Buttons (#283). Release-package fixture evidence; never
// drives the live service.
// Usage: node scripts/keel-ui-conversation-evidence.mjs before|after|inspect
//   EVIDENCE_OUT_DIR=<dir>       write evidence somewhere other than the change dir
//   EVIDENCE_BASE=<url>          fixture server (default http://127.0.0.1:13680/?fixture=1&stress=1000)
//   EVIDENCE_VIEWPORT=1280x900   capture only one viewport (default: both)
//   EVIDENCE_THEME=dark          capture only one theme (default: both)
import { spawn } from "node:child_process";
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const phase = process.argv[2] ?? "inspect";
if (!["before", "after", "inspect"].includes(phase)) throw new Error("Expected before, after or inspect");
const OUT = process.env.EVIDENCE_OUT_DIR
  ? path.resolve(process.env.EVIDENCE_OUT_DIR)
  : path.join(ROOT, "openspec/changes/keel-ui-conversation/evidence");
const BASE = process.env.EVIDENCE_BASE ?? "http://127.0.0.1:13680/?fixture=1&stress=1000";
const viewportFilter = process.env.EVIDENCE_VIEWPORT ?? "";
const themeFilter = process.env.EVIDENCE_THEME ?? "";
const port = 9358;
const profile = mkdtempSync(path.join(tmpdir(), "keel-conversation-cdp-"));
const chrome = spawn("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", [
  "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
  `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`, "about:blank",
], { stdio: "ignore" });
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
let ws;
const results = { phase, source: phase === "before" ? "9044fa5315371f3eb320923041cb20964cb2893b" : "working tree", base: BASE, scale: 2, shots: [], checks: [], needs: [], process: { chromePid: chrome.pid, profile } };
function check(name, ok, actual) {
  results.checks.push({ name, ok: !!ok, actual });
  console.log(ok ? "PASS" : "FAIL", name, JSON.stringify(actual));
  if (!ok) throw new Error(`Assertion failed: ${name}: ${JSON.stringify(actual)}`);
}
async function connect() {
  let target;
  for (let i = 0; i < 100; i++) {
    try { target = (await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()).find((t) => t.type === "page"); } catch {}
    if (target) break;
    await pause(100);
  }
  if (!target) throw new Error("Chrome did not start");
  ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => { ws.addEventListener("open", resolve, { once: true }); ws.addEventListener("error", reject, { once: true }); });
  let id = 0;
  const pending = new Map();
  ws.addEventListener("message", (event) => {
    const msg = JSON.parse(event.data);
    const waiter = pending.get(msg.id);
    if (!waiter) return;
    pending.delete(msg.id); clearTimeout(waiter.timer);
    msg.error ? waiter.reject(new Error(JSON.stringify(msg.error))) : waiter.resolve(msg.result);
  });
  return (method, params = {}) => new Promise((resolve, reject) => {
    const seq = ++id;
    const timer = setTimeout(() => { pending.delete(seq); reject(new Error(`CDP timeout: ${method}`)); }, 15000);
    pending.set(seq, { resolve, reject, timer });
    ws.send(JSON.stringify({ id: seq, method, params }));
  });
}

try {
  const send = await connect();
  await send("Page.enable");
  await send("Runtime.enable");
  const evaluate = async (expression) => {
    const value = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (value.exceptionDetails) throw new Error(JSON.stringify(value.exceptionDetails));
    return value.result.value;
  };
  const wait = async (expression, timeout = 15000) => {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
      const value = await evaluate(expression);
      if (value) return value;
      await pause(80);
    }
    throw new Error(`Timed out: ${expression}`);
  };
  const selector = (id) => `[data-testid=${JSON.stringify(id)}]`;
  const exists = (id) => `!!document.querySelector(${JSON.stringify(selector(id))})`;
  const click = async (css) => {
    const point = await evaluate(`(() => { const e = document.querySelector(${JSON.stringify(css)}); if (!e) return null; e.scrollIntoView({block:'center',inline:'nearest'}); const r = e.getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+r.height/2}; })()`);
    if (!point) throw new Error(`Missing control: ${css}`);
    await send("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
  };
  const key = async (key, code, virtual) => {
    await send("Input.dispatchKeyEvent", { type: "keyDown", key, code, windowsVirtualKeyCode: virtual });
    await send("Input.dispatchKeyEvent", { type: "keyUp", key, code, windowsVirtualKeyCode: virtual });
  };
  const ready = async (width, height, theme, extra = "") => {
    await send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 768, screenWidth: width, screenHeight: height });
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
    await send("Page.navigate", { url: BASE + extra });
    await wait("document.readyState === 'complete'");
    await wait(exists("session-row-demo-approval"));
    const next = await evaluate("document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label')");
    // aria-label names the NEXT action: "切换到深色主题" means the app is light.
    const currentLight = next.includes("深色");
    if (currentLight !== (theme === "light")) {
      await click(selector("system-bar-theme"));
      await wait(`document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label').includes(${JSON.stringify(theme === "light" ? "深色" : "浅色")})`);
    }
    await evaluate("document.fonts.ready.then(() => true)");
  };
  const session = async (id) => {
    if (await evaluate("!!document.querySelector('[aria-label=\"返回会话列表\"]')")) await click('[aria-label="返回会话列表"]');
    await wait(exists(`session-row-${id}`));
    await click(selector(`session-row-${id}`));
    await wait(exists("conversation-panel"));
    await pause(350);
  };
  const capture = async (prefix, state) => {
    await evaluate("document.fonts.ready.then(() => true)");
    await pause(120);
    const facts = await evaluate(`(() => { const l=document.querySelector('[data-testid=conversation-list]'); return {w:innerWidth,h:innerHeight,text:document.body.innerText,bodyWidth:document.body.scrollWidth,list:l?{width:l.getBoundingClientRect().width,height:l.getBoundingClientRect().height}:null}; })()`);
    check(`${prefix}/${state}: viewport and readable pixels`, facts.w === Number(prefix.split("x")[0]) && facts.text.length > 50 && facts.bodyWidth <= facts.w + 1, { w: facts.w, h: facts.h, textLength: facts.text.length, bodyWidth: facts.bodyWidth });
    const file = `shots/${phase}/${prefix}-${state}.png`;
    const { data } = await send("Page.captureScreenshot", { format: "png", fromSurface: true, captureBeyondViewport: false });
    mkdirSync(path.dirname(path.join(OUT, file)), { recursive: true });
    writeFileSync(path.join(OUT, file), Buffer.from(data, "base64"));
    writeFileSync(path.join(OUT, file.replace(/\.png$/, ".json")), JSON.stringify(facts, null, 2));
    results.shots.push({ file, state, viewport: `${facts.w}x${facts.h}`, textLength: facts.text.length });
  };
  const wheel = async (deltaY) => {
    const r = await evaluate("(() => {const r=document.querySelector('[data-testid=conversation-list]').getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+r.height/2}})()");
    await send("Input.dispatchMouseEvent", { type: "mouseWheel", ...r, deltaX: 0, deltaY });
    await pause(250);
  };
  const scrollFacts = () => evaluate(`(() => { const list=document.querySelector('[data-testid=conversation-list]'); const nodes=[list,...list.querySelectorAll('*')]; const s=nodes.find(e=>e.scrollHeight>e.clientHeight+50&&['auto','scroll'].includes(getComputedStyle(e).overflowY)); const r=list.getBoundingClientRect(); const visible=[...list.querySelectorAll('[data-testid]')].filter(e=>{const a=e.getBoundingClientRect();return a.top>=r.top&&a.bottom<=r.bottom}).map(e=>({id:e.dataset.testid,y:e.getBoundingClientRect().y})); return {top:s?.scrollTop,height:s?.scrollHeight,client:s?.clientHeight,visible,back:!!document.querySelector('[data-testid=composer-back-to-bottom]')};})()`);

  if (phase === "inspect") {
    await ready(1280, 900, "dark");
    await session("demo-approval");
    console.log(JSON.stringify(await evaluate("({text:document.body.innerText, controls:[...document.querySelectorAll('[data-testid],[aria-label]')].map(e=>({tag:e.tagName,id:e.dataset.testid,role:e.getAttribute('role'),label:e.getAttribute('aria-label')}))})"), null, 2));
  } else {
    const viewports = [[1280, 900], [390, 844]].filter(([width, height]) => !viewportFilter || `${width}x${height}` === viewportFilter);
    const themes = ["dark", "light"].filter((theme) => !themeFilter || theme === themeFilter);
    if (!viewports.length) throw new Error(`No viewport matches EVIDENCE_VIEWPORT=${viewportFilter}; expected 1280x900 or 390x844`);
    if (!themes.length) throw new Error(`No theme matches EVIDENCE_THEME=${themeFilter}; expected dark or light`);
    for (const [width, height] of viewports) for (const theme of themes) {
      const prefix = `${width}x${height}-${theme}`;
      await ready(width,height,theme);
      await session("demo-approval");
      const approval = await evaluate(`(() => {
        const optionIds = ["approve", "hold", "notify"];
        const nodes = optionIds.map((id) => document.querySelector('[data-testid="approval-option-' + id + '"]'));
        const facts = (node) => {
          if (!node) return null;
          const r = node.getBoundingClientRect();
          return {
            label: node.getAttribute("aria-label"),
            role: node.getAttribute("role"),
            width: r.width,
            height: r.height,
            disabled: node.getAttribute("aria-disabled") === "true",
          };
        };
        return {
          question: document.querySelector('[data-testid="approval-question"]')?.innerText ?? "",
          options: nodes.map(facts),
        };
      })()`);
      const options = approval.options;
      const expectedLabels = ["批准发布", "暂缓", "先通知团队"];
      const openAndAnswerable = options.filter(Boolean).length === 3
        && options.every((option, index) => option && option.role === "button" && !option.disabled && option.width > 0 && option.height > 0 && option.label === expectedLabels[index])
        && approval.question.replace(/\s+/g, "").includes("是否在22:00–23:00窗口发布Keel0.1.0？");
      check(`${prefix}: approval is open and answerable`, openAndAnswerable, approval);
      await capture(prefix,"approval-open");
      check(`${prefix}: approval touch targets`, options.filter(Boolean).length === 3 && options.every((option) => option && option.width >= 44 && option.height >= 44), options);
      await click(selector("approval-option-approve"));
      await wait("document.body.innerText.includes('已记录你的选择')");
      check(`${prefix}: approval answer is recorded`, await evaluate("document.body.innerText.includes('批准发布 · 已记录你的选择')"), "批准发布 · 已记录你的选择");
      await capture(prefix,"approval-answered");

      await session("demo-tools");
      await wait("document.body.innerText.includes('api 与 worker 正常')");
      await capture(prefix,"conversation-tools");
      const groupLabel = await evaluate(`document.querySelector('[aria-label="工具调用组"][role=button]')?.getAttribute("aria-label") ?? null`);
      check(`${prefix}: tool group trigger uses current label`, groupLabel === "工具调用组", groupLabel);
      if (phase === "after") {
        await click('[aria-label="工具调用组"][role="button"]');
        await wait(`!!document.querySelector('[aria-label="工具家族 探索"][role="button"]')`);
      }
      const familyLabel = await evaluate(`document.querySelector('[aria-label="工具家族 探索"][role=button]')?.getAttribute("aria-label") ?? null`);
      if (phase === "after") check(`${prefix}: tool family row uses current label`, familyLabel === "工具家族 探索", familyLabel);
      if (familyLabel === "工具家族 探索") await click('[aria-label="工具家族 探索"][role=button]');
      await capture(prefix,"tools-expanded");

      await click(selector("session-model-chip"));
      await wait(exists("session-model-picker"));
      await capture(prefix,"model-picker");
      await key("Escape","Escape",27);
      await wait(`!(${exists("session-model-picker")})`);
      if (width > 767) {
        await click(selector("workspace-header-side-pane"));
        await wait(exists("session-status-pane"));
        await capture(prefix,"status-pane");
        await click(selector("workspace-header-side-pane"));
      } else {
        check(`${prefix}: status pane is desktop-only`, !await evaluate(exists("workspace-header-side-pane")), "App.tsx sidePaneFits excludes single-column; no hidden mobile control");
        results.needs.push(`${prefix}: mobile status pane is not exposed by the workspace; desktop-only visual exemption`);
      }

      await session("stress-1000");
      await wait("document.body.innerText.includes('压测消息')");
      const latest=await scrollFacts();
      await wheel(-520);
      await wait(exists("composer-back-to-bottom"));
      const detached=await scrollFacts();
      check(`${prefix}: real wheel moves detached history`, latest.top - detached.top > 300, {latest,detached});
      await capture(prefix,"long-history-detached");
      await session("demo-chat");
      await session("stress-1000");
      const restored=await scrollFacts();
      check(`${prefix}: session-scoped history restored`, Math.abs(restored.top-detached.top)<=1, {before:detached.top,after:restored.top});
      await click(selector("composer-back-to-bottom"));
      await wait(`!(${exists("composer-back-to-bottom")})`);
      await capture(prefix,"long-history-latest");

      await session("demo-empty");
      await capture(prefix,"empty");
      await session("demo-failed");
      await wait("document.body.innerText.includes('这次运行失败了')");
      await capture(prefix,"error");
      await ready(width,height,theme,"&fixtureRegistryUnavailable=1");
      await session("demo-chat");
      await click(selector("session-model-chip"));
      await wait(exists("model-registry-note"));
      await capture(prefix,"model-unavailable");
      await key("Escape","Escape",27);
      if (phase === "before" && theme === "dark") {
        // The unchanged fixture's 120s deadline is a genuine clock transition.
        await ready(width,height,theme);
        await session("demo-approval");
        await pause(121000);
        await wait("document.body.innerText.includes('已超时')");
        await capture(prefix,"approval-expired");
        await click(selector("system-bar-theme"));
        await wait("document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label').includes('深色')");
        await capture(`${width}x${height}-light`,"approval-expired");
      } else if (phase === "after" && theme === "dark") {
        // The actual time-driven fixture deadline is 120s. Capture both schemes
        // at the same viewport after the honest server-fixture deadline elapses.
        await ready(width,height,theme);
        await session("demo-approval");
        await pause(121000);
        await wait("document.body.innerText.includes('已超时')");
        await capture(prefix,"approval-expired");
        await click(selector("system-bar-theme"));
        await wait("document.querySelector('[data-testid=system-bar-theme]')?.getAttribute('aria-label').includes('深色')");
        await capture(`${width}x${height}-light`,"approval-expired");
      }
      if (phase === "before") results.needs.push(`${prefix}: unchanged fixture does not expose cancellation; expired states use the real 120s local deadline.`);
    }
  }
} catch (error) {
  results.failure = String(error.stack ?? error);
  console.error(error);
  process.exitCode = 1;
} finally {
  ws?.close();
  chrome.kill("SIGTERM");
  await new Promise((resolve) => { if(chrome.exitCode !== null || chrome.signalCode !== null) return resolve(); chrome.once("exit", resolve); setTimeout(()=>{chrome.kill("SIGKILL");resolve();},5000).unref(); });
  results.process.chromeExit = { code: chrome.exitCode, signal: chrome.signalCode };
  mkdirSync(OUT, {recursive:true});
  writeFileSync(path.join(OUT,`${phase}-browser.json`),JSON.stringify(results,null,2));
}
