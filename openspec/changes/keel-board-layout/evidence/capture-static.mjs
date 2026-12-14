import { createServer } from "node:http";
import { existsSync, readFileSync, statSync, writeFileSync, mkdirSync } from "node:fs";
import { extname, join, normalize, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { execFileSync } from "node:child_process";

const beforeRoot = "/tmp/keel-296-before/Keel/Keel";
const afterRoot = "/tmp/keel-296-after/Keel";
const evidenceRoot = resolve("openspec/changes/keel-board-layout/evidence");
const playwrightModule = "/Users/admin/Development/GitHub/gaubee.com/node_modules/.pnpm/playwright@1.61.1/node_modules/playwright/index.mjs";
const chromium = "/Users/admin/Library/Caches/ms-playwright/chromium-1228/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
for (const path of [join(beforeRoot, "index.html"), join(afterRoot, "index.html"), playwrightModule, chromium]) {
  if (!existsSync(path)) throw new Error(`Missing capture dependency: ${path}`);
}
const { chromium: playwright } = await import(pathToFileURL(playwrightModule));
const servers = [];
function startServer(root, port) {
  const types = { ".html":"text/html; charset=utf-8", ".js":"text/javascript", ".css":"text/css", ".json":"application/json", ".wasm":"application/wasm", ".png":"image/png", ".svg":"image/svg+xml", ".woff2":"font/woff2" };
  const server = createServer((req, res) => {
    const url = new URL(req.url ?? "/", "http://127.0.0.1");
    const path = normalize(decodeURIComponent(url.pathname));
    if (path.includes("..")) return res.writeHead(403).end();
    let file = join(root, path);
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(file, "index.html");
    if (!existsSync(file)) file = join(root, "index.html");
    res.writeHead(200, { "content-type": types[extname(file)] ?? "application/octet-stream", "cache-control":"no-store" });
    res.end(readFileSync(file));
  });
  return new Promise((resolveServer, reject) => {
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => { servers.push(server); resolveServer(server); });
  });
}
await startServer(beforeRoot, 13696);
await startServer(afterRoot, 13697);
const browser = await playwright.launch({ executablePath: chromium, headless: true, args:["--no-sandbox"] });
const results = [];
try {
  for (const [variant, port] of [["before",13696],["after",13697]]) {
    for (const [width,height] of [[1280,900],[390,844]]) {
      for (const theme of ["dark","light"]) {
        const page = await browser.newPage({ viewport:{width,height}, deviceScaleFactor:1 });
        await page.goto(`http://127.0.0.1:${port}/?fixture=1`, { waitUntil:"domcontentloaded" });
        await page.waitForTimeout(1500);
                const nav = page.getByTestId(width <= 767 ? "books-tab-board" : "books-chapter-board");
        if (await nav.count()) await nav.click();
        await page.waitForSelector('[data-testid="board-page"]', { timeout: 15000 });
        await page.waitForTimeout(700);
        const readTokens = () => page.evaluate(() => { const shell=document.querySelector('[data-testid="books-shell"]'); const title=document.querySelector('[data-testid="board-header-title"]'); const root=getComputedStyle(document.documentElement); return { backgroundToken:root.getPropertyValue("--background").trim(), background:shell?getComputedStyle(shell).backgroundColor:"", foreground:title?getComputedStyle(title).color:"" }; });
        const initialTokens = await readTokens();
        const tokenTheme = initialTokens.background === "rgb(25, 29, 27)" ? "dark" : initialTokens.background === "rgb(247, 248, 245)" ? "light" : "unknown";
        if (tokenTheme === "unknown") throw new Error(`Unrecognized rendered background token: ${JSON.stringify(initialTokens)}`);
        const themeButton = page.getByTestId("system-bar-theme");
        if (!(await themeButton.count())) throw new Error("Theme control unavailable");
        if (tokenTheme !== theme) {
          await themeButton.click();
          await page.waitForFunction((expected) => { const shell=document.querySelector('[data-testid="books-shell"]'); return shell && getComputedStyle(shell).backgroundColor===expected; }, theme === "dark" ? "rgb(25, 29, 27)" : "rgb(247, 248, 245)");
        }
        const themeCheck = await readTokens();
        const expected = theme === "dark" ? { background:"rgb(25, 29, 27)", foreground:"rgb(231, 236, 231)" } : { background:"rgb(247, 248, 245)", foreground:"rgb(36, 43, 39)" };
        if (themeCheck.background !== expected.background || themeCheck.foreground !== expected.foreground) throw new Error(`Theme palette mismatch: ${JSON.stringify({ initialTokens, themeCheck, expected, theme })}`);
        const titleNodes = await page.evaluate(() => { const h=document.querySelector('[data-testid="board-header"]'); return [...(h?.querySelectorAll("*")??[])].filter(e => ["Task queue","任务队列"].includes((e.innerText ?? "").trim()) || (e.getAttribute("data-testid")??"").includes("board-header")).map(e => { const s=getComputedStyle(e); return {tag:e.tagName,testid:e.getAttribute("data-testid"),fontSize:s.fontSize,lineHeight:s.lineHeight,innerText:(e.innerText??"").trim().slice(0,100),visible:!!(e.getClientRects().length)}; }); });
        console.log("TITLE-NODES",JSON.stringify(titleNodes));
        const titleStyle = titleNodes.find(n=>(n.tag==="SPAN")&&(n.innerText==="Task queue"||n.innerText==="任务队列")) ?? titleNodes.find(n=>n.testid==="board-header-title");
        if (variant === "after" && (titleStyle?.fontSize !== "28px" || titleStyle?.lineHeight !== "34px")) throw new Error(`Visible board title must be 28/34, got ${JSON.stringify(titleStyle)}`);
        await page.waitForTimeout(100);
        const board = await page.evaluate(() => {
          const box = (id) => { const e=document.querySelector(`[data-testid="${id}"]`); if(!e)return null; const r=e.getBoundingClientRect(); return {x:r.x,y:r.y,width:r.width,height:r.height,bottom:r.bottom,right:r.right,clipped:e.getAttribute("data-clipped")}; };
          const title=[...document.querySelector('[data-testid="board-header"]')?.querySelectorAll("span")??[]].find(e=>["Task queue","任务队列"].includes((e.innerText??"").trim())); const titleStyle=title?getComputedStyle(title):null;
          const page=box("board-page"), header=box("board-header"), queue=box("board-queue"), task=box("board-task-page");
          const context=box("board-context-content"); return { page, header, queue, task, work:queue??task, secondary:context, titleFontSize:titleStyle?.fontSize??null, titleLineHeight:titleStyle?.lineHeight??null, viewport:{width:innerWidth,height:innerHeight}, horizontalOverflow:document.documentElement.scrollWidth>innerWidth };
        });
        const outDir=join(evidenceRoot,variant,"shots"); mkdirSync(outDir,{recursive:true});
        const name=`${width}-${theme}-queue`;
        await page.screenshot({path:join(outDir,`${name}.png`),fullPage:false});
        const chromeHeight=board.work&&board.page ? Math.max(0,board.work.y-board.page.y):null;
        const workShare=board.work&&board.page ? board.work.height/board.page.height:null;
        const metric={variant,width,height,theme,scene:"queue",chromeHeight,chromeShare:chromeHeight===null?null:chromeHeight/height,workHeight:board.work?.height??null,workShare,workAreaPx:board.work?board.work.width*board.work.height:null,secondaryAreaPx:board.secondary?board.secondary.width*board.secondary.height:0,secondaryShare:board.work&&board.secondary?(board.secondary.width*board.secondary.height)/(board.work.width*board.work.height+board.secondary.width*board.secondary.height):0,titleFontSize:titleStyle?.fontSize??null,titleLineHeight:titleStyle?.lineHeight??null,tokens:themeCheck,...board};
        results.push(metric); console.log(JSON.stringify(metric));
        const row=page.getByTestId("board-row-812");
        if(await row.count()) {
          await row.click(); await page.waitForTimeout(500);
          const taskBox=await page.evaluate(()=>{const e=document.querySelector('[data-testid="board-task-page"]');if(!e)return null;const r=e.getBoundingClientRect();const p=document.querySelector('[data-testid="board-page"]')?.getBoundingClientRect();const h=document.querySelector('[data-testid="board-header"]')?.getBoundingClientRect();const c=document.querySelector('[data-testid="board-context-content"]')?.getBoundingClientRect();const title=[...document.querySelector('[data-testid="board-header"]')?.querySelectorAll("span")??[]].find(n=>(n.innerText??"").trim().startsWith("Task #"));const s=title?getComputedStyle(title):null;return {x:r.x,y:r.y,width:r.width,height:r.height,areaPx:r.width*r.height,share:p?r.height/p.height:null,chromeHeight:p&&h?Math.max(0,h.bottom-p.y):null,secondaryAreaPx:c?c.width*c.height:0,secondaryShare:c?(c.width*c.height)/(r.width*r.height+c.width*c.height):0,titleFontSize:s?.fontSize??null,titleLineHeight:s?.lineHeight??null,overflow:document.documentElement.scrollWidth>innerWidth};});
          await page.screenshot({path:join(outDir,`${width}-${theme}-task.png`),fullPage:false});
          results.push({variant,viewport:{width,height},width:taskBox?.width??null,height:taskBox?.height??null,theme,scene:"task",workHeight:taskBox?.height??null,workAreaPx:taskBox?.areaPx??null,workShare:taskBox?.share??null,...(taskBox??{chromeHeight:null,secondaryAreaPx:0,secondaryShare:0,overflow:true})});
        }
        await page.close();
      }
    }
  }
} finally {
  await browser.close();
  await Promise.all(servers.map(server=>new Promise(resolveServer=>server.close(resolveServer))));
  writeFileSync(join(evidenceRoot,"geometry.json"),JSON.stringify(results,null,2));
  const receipts=[];
  for(const port of [13696,13697]) { try { receipts.push({capturePid:process.pid,port,output:execFileSync("lsof",["-nP","-iTCP:"+port,"-sTCP:LISTEN"],{encoding:"utf8"})}); } catch { receipts.push({capturePid:process.pid,port,output:"no listener"}); } }
  writeFileSync(join(evidenceRoot,"ports-after.txt"),JSON.stringify(receipts,null,2));
  const rows=results.map(m=>`<tr><td>${m.variant}</td><td>${m.viewport?.width ?? m.width}×${m.viewport?.height ?? m.height}</td><td>${m.theme}</td><td>${m.scene}</td><td>${m.chromeHeight ?? "UNCOVERED"}</td><td>${m.workHeight ?? m.height ?? "UNCOVERED"}</td><td>${m.workAreaPx ?? m.areaPx ?? "UNCOVERED"}</td><td>${m.secondaryAreaPx ?? "UNCOVERED"}</td><td>${m.secondaryShare ?? "UNCOVERED"}</td><td>${m.horizontalOverflow ?? m.overflow ?? "UNCOVERED"}</td><td>${m.titleFontSize??"—"} / ${m.titleLineHeight??"—"}</td><td>${m.page || m.areaPx ? "measured" : "UNCOVERED"}</td></tr>`).join("");
  const gallery=results.map(m=>`<figure><img src="${m.variant}/shots/${m.viewport?.width??m.width}-${m.theme}-${m.scene}.png"><figcaption>${m.variant} · ${m.viewport?.width??m.width}×${m.viewport?.height??m.height} · ${m.theme} · ${m.scene}</figcaption></figure>`).join("");
  const html=`<!doctype html><meta charset="utf-8"><title>Keel #296 Board layout evidence</title><style>body{font:15px system-ui;max-width:1200px;margin:32px auto;padding:0 20px;background:#f4f2ed;color:#222}table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #bbb;padding:8px;text-align:left}section{margin:32px 0}.gallery{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}img{width:100%;border:1px solid #ccc}figure{margin:0}code{background:#eee;padding:2px 4px}</style><h1>Board layout evidence — #296</h1><p>Static packages launched with <code>?fixture=1</code>; board entered through visible navigation. Theme is verified using rendered background and foreground because no <code>--background</code> custom property is exposed by the web root; the required token positions are recorded in the JSON evidence as empty. Typography is read from the visible title span, not its 16px wrapper.</p><section><h2>Geometry</h2><table><thead><tr><th>Build</th><th>Viewport</th><th>Theme requested</th><th>Scene</th><th>Chrome px</th><th>Work px</th><th>Work area px²</th><th>Secondary area px²</th><th>Secondary share</th><th>Overflow</th><th>Title px/line</th><th>Result</th></tr></thead><tbody>${rows}</tbody></table></section><section><h2>Paired board screenshots</h2><div class="gallery">${gallery}</div></section><section><h2>Whole-app visual walkthrough baseline</h2><ul><li>/board — queue and task scenes captured at 1280×900 and 390×844 in light and dark</li><li>/settings — not exercised in this board-layout capture</li><li>/plugins — not exercised in this board-layout capture</li><li>Device management — not exercised in this board-layout capture</li></ul><p>These routes remain UNCOVERED. See <code>geometry.json</code> for raw measurements and <code>ports-after.txt</code> for post-close listener checks.</p></section>`;
  writeFileSync(join(evidenceRoot,"index.html"),html);
}
