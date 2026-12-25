// Historical generator for the 2026-12-13 (#228) before/after slice. It pairs
// 12aa23c9 with 98ec1aa6; current HEAD uses kit approval Buttons and the
// post-#238 queue copy, so read README.md before re-running it.
// Paths are repo-relative; override the repo, bases or Chrome with --root=,
// --before=, --after=, --chrome= (or KEEL_ROOT / VISUAL_BASE_* / CHROME_PATH).
import { spawn, execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync, openSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const arg = (name) => {
  const prefix = `--${name}=`;
  const hit = process.argv.slice(2).find((value) => value.startsWith(prefix));
  return hit?.slice(prefix.length);
};
const ROOT = resolve(arg('root') ?? process.env.KEEL_ROOT ?? join(HERE, '../../../../..'));
const OUT = HERE;
const CHROME = arg('chrome') ?? process.env.CHROME_PATH ?? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const CDP_PORT = Number(arg('cdp-port') ?? process.env.VISUAL_CDP_PORT ?? 9382);
const CDP_URL = `http://127.0.0.1:${CDP_PORT}`;
const PROFILE_ROOT = mkdtempSync(join(tmpdir(), 'keel-visual-slice-chrome-'));
const PROFILE = join(PROFILE_ROOT, 'profile');
const CHROME_LOG = join(PROFILE_ROOT, 'chrome.log');
const BASES = {
  before: arg('before') ?? process.env.VISUAL_BASE_BEFORE ?? 'http://127.0.0.1:13681',
  after: arg('after') ?? process.env.VISUAL_BASE_AFTER ?? 'http://127.0.0.1:13682',
};
const COMMITS = {
  before: '12aa23c9bef3caee604183146969443a31b08688',
  after: '98ec1aa6',
};
const VIEWPORTS = [
  { width: 1280, height: 900 },
  { width: 390, height: 844 },
];
const THEMES = ['dark', 'light'];
const QUEUE_TEXT = 'queue preview boundary check';
const QUEUE_NOTE = '本地乐观队列；服务端真值待 pendingInputs[] 接入';

const scenes = [
  {
    id: 'session-index',
    name: '会话索引：选中态、搜索聚焦与新建入口',
    query: '?fixture=1',
    mode: 'session-index',
    action: '打开 demo-approval 后返回索引，选中行并聚焦搜索框；同一 fixture、主题和视口分别运行于 before/after。',
    expect: '会话列表、新建入口、选中态与搜索焦点均可见；After 呈现侧边强调与轻底色，Before 保留真实旧基线。',
  },
  {
    id: 'systembar-plugin',
    name: '系统栏与真实插件顶部区',
    query: '?fixture=1&plugins=1',
    mode: 'systembar-plugin',
    action: '加载仓库自带 W12 插件 fixture，打开 demo-chat，并读取系统栏、面包屑与插件 top-band。',
    expect: '系统栏与真实 W12 插件条可见；V2 当前会话面包屑在 after 出现、before 基线缺少；连接提示只在连接状态非 open 时出现，本轮在线 fixture 不触发该状态。',
  },
  {
    id: 'welcome-empty',
    name: '欢迎空态：左对齐编辑式布局',
    query: '?fixture=1',
    mode: 'welcome',
    action: '打开 demo-empty，在空会话欢迎区采集完整视口。',
    expect: '欢迎标题、说明、建议项和 composer 可见；Before/After 的品牌标记与布局差异按真实源码呈现。',
  },
  {
    id: 'queue-preview',
    name: 'Composer 乐观队列预览',
    query: '?fixture=1',
    mode: 'queue',
    action: `打开 demo-guide，在 composer 输入并发送「${QUEUE_TEXT}」，等待队列项实际出现。`,
    expect: `两版都显示待发送的本地队列项；After 明确显示「${QUEUE_NOTE}」，不把本地乐观队列冒充服务端真值。`,
  },
  {
    id: 'conversation-reading',
    name: '进行中对话：阅读列、用户消息与 Markdown 字阶',
    query: '?fixture=1&headings=1',
    mode: 'reading',
    action: '打开 headings fixture 会话并等待 Markdown 标题与 composer 稳定。',
    expect: '会话阅读列、用户/助手内容、Markdown heading 和底部 composer 均在真实视口内。',
  },
  {
    id: 'conversation-tools',
    name: '进行中对话：工具活动分组（默认态）',
    query: '?fixture=1',
    mode: 'tools-collapsed',
    action: '打开 demo-tools，保持工具调用组默认状态，采集活动摘要与 composer。',
    expect: '工具活动组及状态摘要可见；保留默认折叠状态以对照分组表面。',
  },
  {
    id: 'conversation-tools-expanded',
    name: '进行中对话：工具活动分组（展开态）',
    query: '?fixture=1',
    mode: 'tools-expanded',
    action: '打开 demo-tools，展开工具调用组，采集分组内容与详情层级。',
    expect: '工具调用组进入展开态，组内活动/工具行可见，且不遮挡 composer。',
  },
  {
    id: 'conversation-approval',
    name: '进行中对话：开放审批选项',
    query: '?fixture=1',
    mode: 'approval',
    action: '打开 demo-approval，保持开放审批状态，不重复提交答案。',
    expect: '审批问题和可操作选项可见；Before 与 After 的选项表面按各自真实实现呈现。',
  },
  {
    id: 'route-settings',
    name: '共享令牌抽样：设置路由',
    query: '?fixture=1',
    mode: 'settings',
    action: '使用工作台原生导航打开设置，等待首屏内容稳定后采集。',
    expect: '设置页与首屏渲染内容可见；与视觉切片无关的共享令牌变化需由截图判断。',
  },
  {
    id: 'route-board',
    name: '共享令牌抽样：看板路由',
    query: '?fixture=1',
    mode: 'board',
    action: '使用工作台原生导航打开看板，等待页头、视图切换和实时状态稳定。',
    expect: '看板真实路由内容可见；与视觉切片无关的共享令牌变化需由截图判断。',
  },
];

const visualCoverage = {
  'web/src/screens/books/plugin-top-panels.tsx': ['systembar-plugin'],
  'web/src/screens/composer.tsx': ['queue-preview', 'conversation-reading', 'conversation-tools', 'conversation-approval'],
  'web/src/screens/message-markdown.tsx': ['conversation-reading'],
  'web/src/screens/messages.tsx': ['welcome-empty', 'conversation-reading', 'conversation-tools', 'conversation-tools-expanded', 'conversation-approval'],
  'web/src/screens/session-list.tsx': ['session-index'],
  'web/src/screens/system-bar.tsx': ['systembar-plugin', 'route-settings', 'route-board'],
  'web/src/ui/kit/components/breadcrumb.tsx': ['systembar-plugin', 'route-settings', 'route-board'],
  'web/src/ui/kit/components/input.tsx': ['session-index', 'queue-preview', 'route-settings', 'route-board'],
  'web/src/ui/kit/layout/composer-dock.tsx': ['queue-preview', 'conversation-reading', 'conversation-tools', 'conversation-approval'],
  'web/src/ui/kit/layout/conversation-column.tsx': ['conversation-reading', 'conversation-tools', 'conversation-approval'],
  'web/src/ui/kit/tokens.ts': ['session-index', 'systembar-plugin', 'welcome-empty', 'queue-preview', 'conversation-reading', 'conversation-tools', 'conversation-approval', 'route-settings', 'route-board'],
};
const exemptions = {
  'openspec/changes/keel-ui-conversation/tasks.md': 'EXEMPT-1 · OpenSpec 任务/证据状态文档，无独立渲染面。',
  'web/src/screens/approval-layout.test.tsx': 'EXEMPT-1 · 布局测试，无独立生产渲染面。',
  'web/src/screens/composer-queue-preview.tui.test.tsx': 'EXEMPT-1 · TUI 测试，无独立生产渲染面。',
  'web/src/screens/conversation-welcome.harness.tsx': 'EXEMPT-1 · 欢迎态测试 harness，无独立生产路由。',
  'web/src/screens/conversation-welcome.layout.test.tsx': 'EXEMPT-1 · 布局测试，无独立生产渲染面。',
  'web/src/screens/conversation.tui.test.tsx': 'EXEMPT-1 · TUI 测试，无独立生产渲染面。',
  'web/src/screens/session-index-layout.test.tsx': 'EXEMPT-1 · 布局测试，无独立生产渲染面。',
  'web/src/screens/system-bar.test.tsx': 'EXEMPT-1 · 单元测试，无独立生产渲染面。',
  'web/src/screens/system-bar.tui.test.tsx': 'EXEMPT-1 · TUI 测试，无独立生产渲染面。',
};

function ensureOutputDirs() {
  mkdirSync(join(OUT, 'shots', 'before'), { recursive: true });
  mkdirSync(join(OUT, 'shots', 'after'), { recursive: true });
}

function wait(ms) {
  return new Promise((resolveWait) => setTimeout(resolveWait, ms));
}

async function retry(fn, label, timeoutMs = 20_000) {
  const deadline = Date.now() + timeoutMs;
  let last;
  while (Date.now() < deadline) {
    try {
      last = await fn();
      if (last) return last;
    } catch (error) {
      last = error;
    }
    await wait(100);
  }
  throw new Error(`${label} timeout: ${last instanceof Error ? last.message : JSON.stringify(last)}`);
}

class CDPClient {
  constructor(url) {
    this.socket = new WebSocket(url);
    this.nextId = 0;
    this.pending = new Map();
    this.events = [];
    this.ready = new Promise((resolveReady, rejectReady) => {
      this.socket.addEventListener('open', resolveReady, { once: true });
      this.socket.addEventListener('error', rejectReady, { once: true });
    });
    this.socket.addEventListener('message', (event) => {
      const message = JSON.parse(String(event.data));
      if (message.id && this.pending.has(message.id)) {
        const pending = this.pending.get(message.id);
        this.pending.delete(message.id);
        clearTimeout(pending.timer);
        if (message.error) pending.reject(new Error(`${message.error.message} (${message.error.code})`));
        else pending.resolve(message.result ?? {});
        return;
      }
      if (message.method) this.events.push(message);
    });
  }

  async send(method, params = {}) {
    await this.ready;
    const id = ++this.nextId;
    return new Promise((resolveSend, rejectSend) => {
      const timer = setTimeout(() => {
        this.pending.delete(id);
        rejectSend(new Error(`CDP ${method} timed out`));
      }, 20_000);
      this.pending.set(id, { resolve: resolveSend, reject: rejectSend, timer });
      this.socket.send(JSON.stringify({ id, method, params }));
    });
  }

  async evaluate(fn, ...args) {
    const source = typeof fn === 'string' ? fn : `(${fn.toString()})(...${JSON.stringify(args)})`;
    const response = await this.send('Runtime.evaluate', {
      expression: source,
      awaitPromise: true,
      returnByValue: true,
      userGesture: false,
    });
    if (response.exceptionDetails) {
      throw new Error(response.exceptionDetails.exception?.description ?? response.exceptionDetails.text ?? 'page evaluation failed');
    }
    return response.result?.value;
  }

  close() {
    try { this.socket.close(); } catch {}
  }
}

let chromeProcess;
let cdp;
const allPairs = [];
const allSteps = [];
const captureEvents = [];

async function waitForPage(predicate, label, timeoutMs = 25_000) {
  return retry(async () => {
    const value = await cdp.evaluate(predicate);
    return value ? value : null;
  }, label, timeoutMs);
}
const waitFor = waitForPage;

async function selectorInfo(selector) {
  return cdp.evaluate((sel) => {
    const node = document.querySelector(sel);
    if (!node) return null;
    node.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    const r = node.getBoundingClientRect();
    const s = getComputedStyle(node);
    const visible = r.width > 0 && r.height > 0 && s.display !== 'none' && s.visibility !== 'hidden' && Number(s.opacity || 1) > 0;
    return {
      x: r.left + r.width / 2,
      y: r.top + r.height / 2,
      width: r.width,
      height: r.height,
      visible,
      disabled: Boolean(node.disabled),
      text: (node.innerText || node.getAttribute('aria-label') || '').trim().slice(0, 240),
    };
  }, selector);
}

async function clickSelector(selector) {
  let info = await selectorInfo(selector);
  if (!info || !info.visible) {
    await wait(120);
    info = await selectorInfo(selector);
  }
  if (!info || !info.visible) throw new Error(`Selector not visible: ${selector}`);
  await cdp.evaluate((sel) => document.querySelector(sel)?.click(), selector);
  await wait(120);
  return info;
}

async function clickByTestId(id) {
  return clickSelector(`[data-testid="${id}"]`);
}

async function ensureTheme(theme) {
  const expectedNext = theme === 'dark' ? '切换到浅色主题' : '切换到深色主题';
  const selector = '[data-testid="system-bar-theme"]';
  let label = await cdp.evaluate((sel) => document.querySelector(sel)?.getAttribute('aria-label') ?? null, selector);
  if (!label) throw new Error('系统栏主题切换控件不可见');
  if (label !== expectedNext) {
    await clickSelector(selector);
    await waitFor(
      `document.querySelector('[data-testid="system-bar-theme"]')?.getAttribute('aria-label') === ${JSON.stringify(expectedNext)}`,
      `切换到 ${theme}`,
      5000,
    );
  }
}

async function clickSessionRow(sessionId) {
  const selector = `[data-testid="session-row-${sessionId}"]`;
  let info = await selectorInfo(selector);
  if (!info || !info.visible) {
    await wait(120);
    info = await selectorInfo(selector);
  }
  if (!info || !info.visible || info.disabled) throw new Error(`Session row is not interactable: ${sessionId}`);
  await cdp.send('Input.dispatchMouseEvent', { type: 'mouseMoved', x: info.x, y: info.y });
  await cdp.send('Input.dispatchMouseEvent', { type: 'mousePressed', x: info.x, y: info.y, button: 'left', buttons: 1, clickCount: 1 });
  await wait(80);
  await cdp.send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: info.x, y: info.y, button: 'left', buttons: 0, clickCount: 1 });
  await wait(240);
  return info;
}

async function openSession(sessionId) {
  await waitFor(`Boolean(document.querySelector('[data-testid="session-row-${sessionId}"]'))`, `会话行 ${sessionId}`);
  await clickSessionRow(sessionId);
  await waitFor(() => Boolean(document.querySelector('[data-testid="composer-input"]')), `会话 ${sessionId} 的 composer`);
  await wait(180);
}

async function goBackToSessionIndex() {
  const back = await selectorInfo('[data-testid="workspace-header-back"]');
  if (back?.visible) {
    await clickByTestId('workspace-header-back');
    await waitFor(() => Boolean(document.querySelector('[data-testid="session-list"]')), '返回会话索引');
  }
}

async function toolGroupInfo() {
  return cdp.evaluate(() => {
    const isVisible = (node) => {
      if (!node) return false;
      const r = node.getBoundingClientRect();
      const s = getComputedStyle(node);
      return r.width > 0 && r.height > 0 && s.display !== 'none' && s.visibility !== 'hidden';
    };
    const candidates = [...document.querySelectorAll('button,[role="button"]')].filter((node) =>
      isVisible(node) && (node.innerText || '').includes('个工具'),
    );
    const trigger = candidates[0];
    if (!trigger) return null;
    const r = trigger.getBoundingClientRect();
    const container = trigger.parentElement?.parentElement ?? trigger;
    return {
      count: candidates.length,
      x: r.left + r.width / 2,
      y: r.top + r.height / 2,
      text: (container.innerText || trigger.innerText || '').trim().slice(0, 600),
      triggerText: (trigger.innerText || '').trim().slice(0, 180),
      expanded: trigger.parentElement?.getAttribute('aria-expanded') ?? trigger.getAttribute('aria-expanded') ?? null,
    };
  });
}

async function clickToolGroup() {
  const info = await toolGroupInfo();
  if (!info || info.count !== 1) throw new Error(`工具组触发器数量不是 1：${JSON.stringify(info)}`);
  await cdp.send('Input.dispatchMouseEvent', { type: 'mouseMoved', x: info.x, y: info.y });
  await cdp.send('Input.dispatchMouseEvent', { type: 'mousePressed', x: info.x, y: info.y, button: 'left', clickCount: 1 });
  await cdp.send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: info.x, y: info.y, button: 'left', clickCount: 1 });
  await wait(120);
}

async function prepareTools(expand) {
  await openSession('demo-tools');
  await waitFor(`document.body.innerText.includes('个工具')`, '工具活动摘要');
  let info = await toolGroupInfo();
  if (!info) throw new Error('未找到可见工具活动触发器');
  const hasFamilyDetails = () => info.text.includes('探索');
  if (expand && !hasFamilyDetails()) {
    await clickToolGroup();
    await retry(async () => {
      const current = await toolGroupInfo();
      return current?.text.includes('探索') ? current : null;
    }, '展开工具调用组');
  }
  if (!expand && hasFamilyDetails()) {
    await clickToolGroup();
    await retry(async () => {
      const current = await toolGroupInfo();
      return current && !current.text.includes('探索') ? current : null;
    }, '折叠工具调用组');
  }
}

async function prepareScene(scene, viewport) {
  switch (scene.mode) {
    case 'session-index': {
      await openSession('demo-approval');
      await goBackToSessionIndex();
      await waitFor(() => Boolean(document.querySelector('[data-testid="session-row-demo-approval"]')), '选中审批会话行');
      await clickByTestId('session-search');
      await cdp.evaluate(() => {
        const root = document.querySelector('[data-testid="session-search"]');
        const target = root?.matches('input,textarea,[contenteditable="true"]')
          ? root
          : root?.querySelector('input,textarea,[contenteditable="true"]');
        target?.focus();
        return Boolean(target);
      });
      await waitFor(() => {
        const root = document.querySelector('[data-testid="session-search"]');
        return Boolean(root && (root === document.activeElement || root.contains(document.activeElement)));
      }, '搜索框聚焦');
      break;
    }
    case 'systembar-plugin':
      await openSession('demo-chat');
      await waitFor(() => document.body.innerText.includes('W12 插件条'), '真实 W12 顶栏 fixture');
      break;
    case 'welcome':
      await openSession('demo-empty');
      await waitFor(() => Boolean(document.querySelector('[data-testid="conversation-welcome"]')), '欢迎空态');
      break;
    case 'queue': {
      await openSession('demo-guide');
      const input = await selectorInfo('[data-testid="composer-input"]');
      if (!input?.visible) throw new Error('Queue composer input is not visible');
      await clickByTestId('composer-input');
      await cdp.evaluate(() => {
        const root = document.querySelector('[data-testid="composer-input"]');
        const target = root?.matches('input,textarea,[contenteditable="true"]')
          ? root
          : root?.querySelector('input,textarea,[contenteditable="true"]');
        target?.focus();
        return Boolean(target);
      });
      await cdp.send('Input.insertText', { text: QUEUE_TEXT });
      await waitFor(`document.body.innerText.includes(${JSON.stringify(QUEUE_TEXT)})`, '队列草稿文字可见');
      await waitFor(() => {
        const button = document.querySelector('[data-testid="composer-send"]');
        return Boolean(button && !button.disabled && button.getAttribute('aria-disabled') !== 'true');
      }, '队列消息可发送');
      await clickByTestId('composer-send');
      await waitFor(() => Boolean(document.querySelector('[data-testid="composer-queue"]')), '乐观队列预览卡片');
      await waitFor(`document.body.innerText.includes(${JSON.stringify(QUEUE_TEXT)})`, '队列文本');
      break;
    }
    case 'reading':
      await openSession('headings');
      await waitFor(() => document.querySelectorAll('h1,h2,h3,[role="heading"]').length > 0, 'Markdown 标题');
      break;
    case 'tools-collapsed':
      await prepareTools(false);
      break;
    case 'tools-expanded':
      await prepareTools(true);
      break;
    case 'approval':
      await openSession('demo-approval');
      await waitFor(() => Boolean(
        document.querySelector('[data-testid="approval-question"]')
        || document.querySelector('[role="radiogroup"]')
        || document.querySelector('[data-testid^="approval-option-"]'),
      ), '审批问题与选项', 6000);
      break;
    case 'settings': {
      const navId = viewport.width <= 767 ? 'books-mobile-settings' : 'books-settings';
      await clickByTestId(navId);
      await waitFor(() => Boolean(document.querySelector('[data-testid="settings-page"]')), '设置页');
      await waitFor(() => (document.querySelector('[data-testid="settings-page"]')?.innerText ?? '').trim().length > 80, '设置页内容');
      break;
    }
    case 'board': {
      const navId = viewport.width <= 767 ? 'books-tab-board' : 'books-chapter-board';
      await clickByTestId(navId);
      await waitFor(() => Boolean(document.querySelector('[data-testid="board-page"]')), '看板页');
      await waitFor(() => Boolean(document.querySelector('[data-testid="board-header"]')), '看板页头');
      break;
    }
    default:
      throw new Error(`Unknown scene mode: ${scene.mode}`);
  }
}

async function readFacts(scene, phase, width, height, theme) {
  return cdp.evaluate((sceneId, phaseName, expectedWidth, expectedHeight, expectedTheme, note) => {
    const visible = (node) => {
      if (!node) return false;
      const r = node.getBoundingClientRect();
      const s = getComputedStyle(node);
      return r.width > 0 && r.height > 0 && s.display !== 'none' && s.visibility !== 'hidden' && Number(s.opacity || 1) > 0;
    };
    const rect = (node) => {
      if (!node) return null;
      const r = node.getBoundingClientRect();
      return { x: Math.round(r.x), y: Math.round(r.y), width: Math.round(r.width), height: Math.round(r.height) };
    };
    const text = (node) => (node?.innerText ?? node?.textContent ?? '').trim();
    const bodyText = document.body?.innerText ?? '';
    const themeLabel = document.querySelector('[data-testid="system-bar-theme"]')?.getAttribute('aria-label') ?? null;
    const systemBar = document.querySelector('[data-testid="keel-system-bar"]');
    const breadcrumb = document.querySelector('[data-testid="system-bar-breadcrumb"]');
    const connectionNotice = document.querySelector('[data-testid="system-bar-connection"]');
    const pluginBand = [...document.querySelectorAll('[aria-label="插件面板"], [data-testid*="top-band"]')]
      .map(text).find((value) => value.includes('W12 插件条')) ?? (bodyText.includes('W12 插件条') ? 'W12 插件条' : '');
    const search = document.querySelector('[data-testid="session-search"]');
    const selectedRow = document.querySelector('[data-testid="session-row-demo-approval"]');
    const selectedRail = document.querySelector('[data-testid="session-row-rail-demo-approval"]');
    const welcome = document.querySelector('[data-testid="conversation-welcome"]');
    const brandMark = [...document.querySelectorAll('[aria-label]')].some((node) => node.getAttribute('aria-label') === 'Joined Keel 品牌标记' && visible(node));
    const queueRoot = document.querySelector('[data-testid="composer-queue"]');
    const queueItem = document.querySelector('[data-testid="composer-queue-item-1"]') || queueRoot;
    const headingNodes = [...document.querySelectorAll('h1,h2,h3,[role="heading"]')].filter(visible);
    const toolGroupNode = document.querySelector('[data-testid^="activity-group-"]');
    const toolTrigger = [...document.querySelectorAll('button,[role="button"]')].find((node) => visible(node) && text(node).includes('个工具')) || null;
    const toolGroup = toolTrigger?.parentElement?.parentElement || toolGroupNode || toolTrigger;
    const toolGroupText = text(toolGroup);
    const approvalGroup = document.querySelector('[role="radiogroup"]');
    const approvalQuestion = document.querySelector('[data-testid="approval-question"]') || approvalGroup;
    const approvalRadioCount = approvalGroup?.querySelectorAll('[role="radio"]').length ?? 0;
    const approvalButtonCount = document.querySelectorAll('[data-testid^="approval-option-"]:not([data-testid$="-row"])').length;
    const approvalQuestionText = text(document.querySelector('[data-testid="approval-question"]'))
      || approvalGroup?.getAttribute('aria-label')
      || (approvalGroup?.getAttribute('aria-labelledby') ?? '').split(/\s+/).map((id) => text(document.getElementById(id))).filter(Boolean).join(' ')
      || '';
    const settings = document.querySelector('[data-testid="settings-page"]');
    const board = document.querySelector('[data-testid="board-page"]');
    const boardHeader = document.querySelector('[data-testid="board-header"]');
    const composer = document.querySelector('[data-testid="composer-input"]');
    const conversationColumn = document.querySelector('[data-testid="conversation-column"]') || document.querySelector('[data-testid="conversation-panel"]');
    const active = document.activeElement;
    const themeIsCorrect = expectedTheme === 'dark' ? themeLabel === '切换到浅色主题' : themeLabel === '切换到深色主题';
    const common = {
      phase: phaseName,
      viewport: { width: innerWidth, height: innerHeight, devicePixelRatio },
      expectedViewport: { width: expectedWidth, height: expectedHeight },
      viewportCorrect: innerWidth === expectedWidth && innerHeight === expectedHeight,
      theme: expectedTheme,
      themeLabel,
      themeCorrect: themeIsCorrect,
      textLength: bodyText.trim().length,
      bodyWidth: document.documentElement.scrollWidth,
      bodyOverflowX: document.documentElement.scrollWidth > innerWidth + 1,
      textSnippet: bodyText.trim().slice(0, 700),
      screenshotName: note,
    };
    switch (sceneId) {
      case 'session-index': {
        const rowStyle = selectedRow ? getComputedStyle(selectedRow) : null;
        const railStyle = selectedRail ? getComputedStyle(selectedRail) : null;
        const searchStyle = search ? getComputedStyle(search) : null;
        return {
          ...common,
          sessionIndex: {
            listVisible: visible(document.querySelector('[data-testid="session-list"]')),
            rowVisible: visible(selectedRow),
            selectedRowRect: rect(selectedRow),
            rowBackground: rowStyle?.backgroundColor ?? null,
            selectedRailVisible: visible(selectedRail),
            selectedRailRect: rect(selectedRail),
            selectedRailBackground: railStyle?.backgroundColor ?? null,
            searchFocused: Boolean(search && (active === search || search.contains(active))),
            searchRect: rect(search),
            searchBorderBottomColor: searchStyle?.borderBottomColor ?? null,
          },
        };
      }
      case 'systembar-plugin': {
        const barStyle = systemBar ? getComputedStyle(systemBar) : null;
        return {
          ...common,
          systemBar: {
            visible: visible(systemBar),
            rect: rect(systemBar),
            height: rect(systemBar)?.height ?? null,
            borderBottomWidth: barStyle?.borderBottomWidth ?? null,
            breadcrumbVisible: visible(breadcrumb),
            breadcrumbText: text(breadcrumb).slice(0, 160),
            pluginBandText: pluginBand,
            connectionNoticeVisible: visible(connectionNotice),
            connectionNoticeText: text(connectionNotice).slice(0, 160),
          },
          composerVisible: visible(composer),
        };
      }
      case 'welcome-empty':
        return {
          ...common,
          welcome: {
            visible: visible(welcome),
            rect: rect(welcome),
            brandMarkVisible: brandMark,
            headings: headingNodes.slice(0, 5).map(text),
            composerVisible: visible(composer),
          },
        };
      case 'queue-preview':
        return {
          ...common,
          queue: {
            itemVisible: visible(queueItem),
            itemText: text(queueItem).slice(0, 240),
            boundaryNoteVisible: bodyText.includes('本地乐观队列；服务端真值待 pendingInputs[] 接入'),
            typedTextVisible: bodyText.includes('queue preview boundary check'),
            composerVisible: visible(composer),
          },
        };
      case 'conversation-reading':
        return {
          ...common,
          reading: {
            conversationVisible: visible(conversationColumn),
            conversationRect: rect(conversationColumn),
            headingCount: headingNodes.length,
            headings: headingNodes.slice(0, 8).map(text),
            composerVisible: visible(composer),
          },
        };
      case 'conversation-tools':
      case 'conversation-tools-expanded':
        return {
          ...common,
          tools: {
            groupVisible: visible(toolGroup),
            groupText: toolGroupText.slice(0, 600),
            expanded: toolGroupText.includes('探索') ? 'open' : 'closed',
            composerVisible: visible(composer),
          },
        };
      case 'conversation-approval':
        return {
          ...common,
          approval: {
            questionVisible: visible(approvalQuestion),
            questionText: approvalQuestionText.slice(0, 320),
            radioCount: approvalRadioCount,
            buttonCount: approvalButtonCount,
            composerVisible: visible(composer),
          },
        };
      case 'route-settings':
        return {
          ...common,
          settings: {
            pageVisible: visible(settings),
            contentVisible: visible(settings) && text(settings).length > 80,
            contentLength: text(settings).length,
            rect: rect(settings),
            headings: headingNodes.slice(0, 8).map(text),
          },
        };
      case 'route-board':
        return {
          ...common,
          board: {
            pageVisible: visible(board),
            headerVisible: visible(boardHeader),
            headerText: text(boardHeader).slice(0, 300),
            headerRect: rect(boardHeader),
            liveVisible: visible(document.querySelector('[data-testid="board-live"]')),
            headings: headingNodes.slice(0, 8).map(text),
          },
        };
      default:
        return common;
    }
  }, scene.id, phase, width, height, theme, `${phase}-${scene.id}-${width}x${height}-${theme}`);
}

function sceneChecks(scene, phase, facts) {
  const checks = [];
  const add = (name, expected, actual, ok) => checks.push({ name: `${phase} · ${name}`, expected, actual: String(actual), ok: Boolean(ok) });
  add('CSS 视口', `${facts.expectedViewport.width}×${facts.expectedViewport.height}`, `${facts.viewport.width}×${facts.viewport.height}`, facts.viewportCorrect);
  add('主题已应用', facts.theme, facts.themeLabel, facts.themeCorrect);
  add('页面非空', '>100 chars', `${facts.textLength} chars`, facts.textLength > 100);
  add('横向溢出记录', 'scrollWidth ≤ viewport width', `${facts.bodyWidth}px${facts.bodyOverflowX ? ' (overflow)' : ''}`, !facts.bodyOverflowX);
  switch (scene.mode) {
    case 'session-index':
      add('索引、选中行与搜索焦点', 'visible / visible / focused', `${facts.sessionIndex.listVisible} / ${facts.sessionIndex.rowVisible} / ${facts.sessionIndex.searchFocused}`, facts.sessionIndex.listVisible && facts.sessionIndex.rowVisible && facts.sessionIndex.searchFocused);
      break;
    case 'systembar-plugin':
      add('系统栏与 W12 插件条', 'visible + W12 插件条', `${facts.systemBar.visible} + ${facts.systemBar.pluginBandText || 'missing'}`, facts.systemBar.visible && facts.systemBar.pluginBandText.includes('W12 插件条'));
      const breadcrumbOk = phase === 'before'
      ? !facts.systemBar.breadcrumbVisible
      : facts.systemBar.breadcrumbVisible && Boolean(facts.systemBar.breadcrumbText);
    add('面包屑', phase === 'before' ? 'absent in the 12aa23c9 baseline' : 'visible and non-empty', facts.systemBar.breadcrumbText || 'missing', breadcrumbOk);
      add('连接提示（在线 fixture）', 'not visible; transport fixture is open', facts.systemBar.connectionNoticeVisible ? facts.systemBar.connectionNoticeText : 'not visible', !facts.systemBar.connectionNoticeVisible);
      break;
    case 'welcome':
      add('欢迎区与 composer', 'both visible', `${facts.welcome.visible} / ${facts.welcome.composerVisible}`, facts.welcome.visible && facts.welcome.composerVisible);
      add('品牌标记基线差异', phase === 'before' ? 'visible in before baseline' : 'removed in after', facts.welcome.brandMarkVisible, phase === 'before' ? facts.welcome.brandMarkVisible : !facts.welcome.brandMarkVisible);
      break;
    case 'queue':
      add('本地乐观队列项与输入文案', 'both visible', `${facts.queue.itemVisible} / ${facts.queue.typedTextVisible}`, facts.queue.itemVisible && facts.queue.typedTextVisible);
      add('服务端真值边界说明', phase === 'after' ? 'visible' : 'absent in before baseline', facts.queue.boundaryNoteVisible, phase === 'after' ? facts.queue.boundaryNoteVisible : !facts.queue.boundaryNoteVisible);
      add('Composer 可见', 'visible', facts.queue.composerVisible, facts.queue.composerVisible);
      break;
    case 'reading':
      add('阅读列、Markdown 标题与 composer', 'column visible; heading count >0; composer visible', `${facts.reading.conversationVisible}; headings=${facts.reading.headingCount}; composer=${facts.reading.composerVisible}`, facts.reading.conversationVisible && facts.reading.headingCount > 0 && facts.reading.composerVisible);
      break;
    case 'tools-collapsed':
      add('工具活动组与 composer', 'both visible', `${facts.tools.groupVisible} / ${facts.tools.composerVisible}`, facts.tools.groupVisible && facts.tools.composerVisible);
      add('工具组默认折叠', 'false/closed', facts.tools.expanded, facts.tools.expanded === 'false' || facts.tools.expanded === 'closed');
      break;
    case 'tools-expanded':
      add('工具活动组展开与 composer', 'true/open and composer visible', `${facts.tools.expanded} / ${facts.tools.composerVisible}`, (facts.tools.expanded === 'true' || facts.tools.expanded === 'open') && facts.tools.composerVisible);
      break;
    case 'approval': {
      const expectedQuestion = '是否在22:00–23:00窗口发布Keel0.1.0？';
      const actualQuestion = facts.approval.questionText.replace(/\s+/g, '');
      const questionMatches = actualQuestion.includes(expectedQuestion);
      const hasOption = facts.approval.radioCount + facts.approval.buttonCount > 0;
      add('开放审批问题与选项', 'fixture question visible; at least one option', `${facts.approval.questionVisible}; question=${facts.approval.questionText}; radio=${facts.approval.radioCount}; buttons=${facts.approval.buttonCount}`, facts.approval.questionVisible && questionMatches && hasOption);
      break;
    }
    case 'settings':
      add('设置页与首屏内容', 'page visible; rendered content >80 chars', `${facts.settings.pageVisible} / ${facts.settings.contentVisible} (${facts.settings.contentLength} chars)`, facts.settings.pageVisible && facts.settings.contentVisible);
      break;
    case 'board':
      add('看板页头与实时状态', 'header visible; live indicator visible', `${facts.board.headerVisible} / ${facts.board.liveVisible}`, facts.board.headerVisible && facts.board.liveVisible);
      break;
  }
  return checks;
}

function makeCoverageRows(changedFiles) {
  const rows = changedFiles.map((file) => {
    if (visualCoverage[file]) {
      const sceneNames = visualCoverage[file].map((id) => scenes.find((scene) => scene.id === id)?.name ?? id);
      return {
        file,
        change: '视觉实现',
        status: 'COVERED · paired browser screenshots',
        surface: sceneNames.join('；'),
        evidence: visualCoverage[file].join(', '),
      };
    }
    if (exemptions[file]) {
      return {
        file,
        change: '测试/工具/文档',
        status: exemptions[file].split(' · ')[0],
        surface: exemptions[file].split(' · ')[1],
        evidence: '无独立生产渲染面；逐文件豁免。',
      };
    }
    return {
      file,
      change: '未分类',
      status: 'UNCOVERED',
      surface: '需要人工判定',
      evidence: '由 git diff 实际变更清单发现，未匹配视觉证据或明示豁免。',
    };
  });
  const covered = rows.filter((row) => row.status.startsWith('COVERED')).length;
  const exempt = rows.filter((row) => row.status.startsWith('EXEMPT')).length;
  return { rows, covered, exempt, uncovered: rows.length - covered - exempt, total: rows.length };
}

async function startChrome() {
  rmSync(PROFILE, { recursive: true, force: true });
  mkdirSync(PROFILE, { recursive: true });
  const logFd = openSync(CHROME_LOG, 'w');
  const args = [
    '--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
    '--disable-background-networking', '--disable-extensions', '--hide-scrollbars', '--mute-audio',
    '--no-sandbox', '--remote-allow-origins=*', `--remote-debugging-port=${CDP_PORT}`,
    `--user-data-dir=${PROFILE}`, 'about:blank',
  ];
  chromeProcess = spawn(CHROME, args, { detached: true, stdio: ['ignore', logFd, logFd] });
  await retry(async () => {
    const response = await fetch(`${CDP_URL}/json/version`);
    if (!response.ok) return null;
    return response.json();
  }, 'Chrome DevTools endpoint', 30_000);
  const targets = await (await fetch(`${CDP_URL}/json/list`)).json();
  const target = targets.find((item) => item.type === 'page' && item.webSocketDebuggerUrl);
  if (!target) throw new Error('Chrome page target not found');
  cdp = new CDPClient(target.webSocketDebuggerUrl);
  await cdp.ready;
  await cdp.send('Page.enable');
  await cdp.send('Runtime.enable');
  await cdp.send('Network.enable');
  await cdp.send('Log.enable');
}

async function stopChrome() {
  cdp?.close();
  const pid = chromeProcess?.pid;
  if (pid) {
    try { process.kill(-pid, 'SIGTERM'); } catch {}
    await Promise.race([
      new Promise((resolveExit) => chromeProcess.once('exit', resolveExit)),
      wait(3000),
    ]);
    try { process.kill(-pid, 0); process.kill(-pid, 'SIGKILL'); } catch {}
  }
  rmSync(PROFILE_ROOT, { recursive: true, force: true });
}

async function captureOne(phase, scene, viewport, theme, number) {
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    width: viewport.width,
    height: viewport.height,
    deviceScaleFactor: 2,
    mobile: viewport.width <= 767,
  });
  await cdp.send('Emulation.setEmulatedMedia', {
    features: [{ name: 'prefers-reduced-motion', value: 'reduce' }],
  });
  const url = `${BASES[phase]}/${scene.query}`;
  await cdp.send('Page.navigate', { url });
  await waitForPage(
    () => document.readyState === 'complete' && Boolean(document.querySelector('[data-testid="workspace-shell"]')),
    `${phase}/${scene.id} app boot`,
  );
  await cdp.evaluate(async () => { await document.fonts.ready; return true; });
  cdp.events = [];
  await ensureTheme(theme);
  await prepareScene(scene, viewport);
  await wait(250);
  const filename = `${String(number).padStart(2, '0')}-${scene.id}-${viewport.width}x${viewport.height}-${theme}-${phase}.png`;
  const facts = await readFacts(scene, phase, viewport.width, viewport.height, theme);
  const screenshot = await cdp.send('Page.captureScreenshot', {
    format: 'png',
    fromSurface: true,
    captureBeyondViewport: false,
  });
  const file = join(OUT, 'shots', phase, filename);
  writeFileSync(file, Buffer.from(screenshot.data, 'base64'));
  const rel = `shots/${phase}/${filename}`;
  captureEvents.push({
    phase, scene: scene.id, viewport, theme, file: rel,
    facts,
    recentPageEvents: cdp.events.slice(-30).filter((event) =>
      event.method === 'Runtime.exceptionThrown' || event.method === 'Network.loadingFailed' || event.method === 'Log.entryAdded'),
  });
  return { file: rel, facts, checks: sceneChecks(scene, phase, facts) };
}

async function main() {
  const isMatrixRun = !process.env.VISUAL_SMOKE && !process.env.VISUAL_SCENE && !process.env.VISUAL_VIEWPORT && !process.env.VISUAL_THEME;
  if (isMatrixRun) {
    rmSync(join(OUT, 'shots'), { recursive: true, force: true });
    for (const file of ['steps.json', 'pairs.json', 'collection.json', 'capture-failure.json', 'report.html']) {
      rmSync(join(OUT, file), { force: true });
    }
  }
  ensureOutputDirs();
  const beforeFull = execFileSync('git', ['-C', ROOT, 'rev-parse', '12aa23c9'], { encoding: 'utf8' }).trim();
  const afterFull = execFileSync('git', ['-C', ROOT, 'rev-parse', '98ec1aa6'], { encoding: 'utf8' }).trim();
  if (!beforeFull.startsWith(COMMITS.before) || !afterFull.startsWith(COMMITS.after)) {
    throw new Error(`Commit mismatch: before=${beforeFull}; after=${afterFull}`);
  }
  const changedFiles = execFileSync('git', ['-C', ROOT, 'diff', '--name-only', beforeFull, afterFull], { encoding: 'utf8' })
    .trim().split('\n').filter(Boolean).sort();
  const coverage = makeCoverageRows(changedFiles);
  const unclassified = coverage.rows.filter((row) => row.status === 'UNCOVERED');
  if (changedFiles.length !== 20) throw new Error(`Expected 20 changed files; git diff found ${changedFiles.length}`);
  if (unclassified.length) throw new Error(`Unclassified changed files: ${unclassified.map((row) => row.file).join(', ')}`);

  await startChrome();
  const requestedScene = process.env.VISUAL_SCENE;
  const requestedViewport = process.env.VISUAL_VIEWPORT;
  const requestedTheme = process.env.VISUAL_THEME;
  const activeScenes = requestedScene
    ? scenes.filter((scene) => scene.id === requestedScene)
    : process.env.VISUAL_SMOKE === '1' ? scenes.slice(0, 1) : scenes;
  const activeViewports = requestedViewport
    ? VIEWPORTS.filter((viewport) => `${viewport.width}x${viewport.height}` === requestedViewport)
    : process.env.VISUAL_SMOKE === '1' ? VIEWPORTS.slice(0, 1) : VIEWPORTS;
  const activeThemes = requestedTheme
    ? THEMES.filter((theme) => theme === requestedTheme)
    : process.env.VISUAL_SMOKE === '1' ? THEMES.slice(0, 1) : THEMES;
  if (!activeScenes.length || !activeViewports.length || !activeThemes.length) {
    throw new Error('VISUAL_SCENE / VISUAL_VIEWPORT / VISUAL_THEME selected no capture targets');
  }
  let pairIndex = 0;
  for (const scene of activeScenes) {
    for (const viewport of activeViewports) {
      for (const theme of activeThemes) {
        pairIndex += 1;
        const before = await captureOne('before', scene, viewport, theme, pairIndex);
        const after = await captureOne('after', scene, viewport, theme, pairIndex);
        const checks = [...before.checks, ...after.checks];
        const result = checks.every((check) => check.ok) ? 'PASS' : 'NEEDS';
        const stepNumber = allSteps.length + 1;
        const beforePath = before.file;
        const afterPath = after.file;
        const name = `${scene.name} · ${viewport.width}×${viewport.height} · ${theme}`;
        const commonAction = `${scene.action} Before ${beforeFull.slice(0, 8)} / After ${afterFull.slice(0, 8)}，CSS viewport ${viewport.width}×${viewport.height}，${theme} 主题。`;
        allSteps.push({
          n: stepNumber,
          name,
          action: commonAction,
          expect: scene.expect,
          result,
          shots: [beforePath, afterPath],
          checks,
          assertionNote: `左图 before=${beforeFull.slice(0, 8)}；右图 after=${afterFull.slice(0, 8)}。本步骤为视觉切片截图与状态断言，不代表 A/B/C 三轴评审结论。`,
          log: JSON.stringify({
            before: before.facts,
            after: after.facts,
            note: scene.id === 'queue-preview' ? `queue 只读展示本地乐观项；after 必须显示「${QUEUE_NOTE}」。` : undefined,
          }, null, 2),
        });
        allPairs.push({
          n: stepNumber,
          scene: scene.id,
          name,
          viewport,
          theme,
          fixture: scene.query,
          before: { commit: beforeFull, image: beforePath, facts: before.facts },
          after: { commit: afterFull, image: afterPath, facts: after.facts },
          checks,
          result,
        });
      }
    }
  }
  await stopChrome();

  const allChecks = allSteps.flatMap((step) => step.checks);
  const passedChecks = allChecks.filter((check) => check.ok).length;
  const failedChecks = allChecks.filter((check) => !check.ok);
  const visualCoverageFiles = Object.keys(visualCoverage);
  const missingEvidence = visualCoverageFiles.filter((file) => !changedFiles.includes(file));
  if (missingEvidence.length) throw new Error(`Visual mapping includes files outside diff: ${missingEvidence.join(', ')}`);
  const queues = allPairs.filter((pair) => pair.scene === 'queue-preview');
  const connectionScene = allPairs.filter((pair) => pair.scene === 'systembar-plugin');
  const findings = [];
  if (connectionScene.some((pair) => !pair.after.facts.systemBar.connectionNoticeVisible)) {
    findings.push({
      severity: 'P2',
      title: '连接提示的断线态未进入本轮视觉覆盖',
      detail: '插件顶部区使用仓库内 W12 fixture，fixture transport 保持 open；系统栏的连接提示条件因此不成立。本报告只验证在线状态下系统栏几何、面包屑与真实插件 top-band，不声称断线/重连提示已被视觉验证。',
      evidence: ['systembar-plugin scene · 1280×900 / 390×844 · dark/light'],
    });
  }
  const failuresAsFindings = failedChecks.length
    ? [{
        severity: 'P1',
        title: '视觉采集断言存在未满足项',
        detail: `${failedChecks.length} 条状态/几何断言未满足；详见对应步骤的实际值与截图。本报告不将其折算为通过。`,
        evidence: failedChecks.map((check) => `${check.name}: expected ${check.expected}; actual ${check.actual}`),
      }]
    : [];

  const data = {
    title: 'Keel #228 · V2 视觉切片 Before / After 证据',
    change: 'OpenSpec keel-ui-conversation · 仅覆盖 V2 视觉切片，不替代 Phase 2 行为证据或 A/B/C 评审',
    date: '2026-12-13',
    frozenBase: { repo: 'fde2e', commit: beforeFull },
    conclusion: `真实源码对照：before=${beforeFull}，after=${afterFull}。共 ${allPairs.length} 组截图配对（${allSteps.length} 步，${allPairs.length * 2} 张全视口 PNG），覆盖 1280×900/390×844、dark/light、五个视觉面与设置/看板两个共享令牌路由。Queue after 截图明确标注本地乐观队列；服务端真值仍待 pendingInputs[]。连接提示断线态未覆盖（在线 fixture）。本报告只覆盖视觉切片；Phase 2 行为证据见既有报告。A/B/C 三轴评审仍未完成，不据本报告宣称通过。截图由 ` + '`git diff --name-only`' + ` 实际变更清单计算覆盖率；当前 ${coverage.covered} COVERED / ${coverage.exempt} EXEMPT / ${coverage.uncovered} UNCOVERED（共 ${coverage.total} 文件）。`,
    assertions: { total: allChecks.length, passed: passedChecks },
    environment: {
      base: `before ${BASES.before} / after ${BASES.after}`,
      database: '本地浏览器 fixture（无后端/数据库写入）',
      tenant: 'fixture workspace',
      realPostgres: false,
      realServe: false,
      realBrowser: 'Google Chrome headless · local static package',
      model: 'fixture only · no live model call',
    },
    publish: { published: false, reason: '仅本地截图与离线 HTML 报告；按要求未部署。' },
    findings: [...findings, ...failuresAsFindings],
    coverage: {
      baseline: beforeFull,
      total: coverage.total,
      covered: coverage.covered,
      exempt: coverage.exempt,
      uncovered: coverage.uncovered,
      rows: coverage.rows,
    },
    steps: allSteps,
  };

  writeFileSync(join(OUT, 'steps.json'), JSON.stringify(data, null, 2) + '\n');
  writeFileSync(join(OUT, 'pairs.json'), JSON.stringify({
    title: data.title,
    before: beforeFull,
    after: afterFull,
    viewportMatrix: VIEWPORTS,
    themes: THEMES,
    pairCount: allPairs.length,
    screenshotCount: allPairs.length * 2,
    pairs: allPairs,
  }, null, 2) + '\n');
  writeFileSync(join(OUT, 'collection.json'), JSON.stringify({
    before: beforeFull,
    after: afterFull,
    changedFiles,
    coverage: { total: coverage.total, covered: coverage.covered, exempt: coverage.exempt, uncovered: coverage.uncovered },
    pairCount: allPairs.length,
    screenshotCount: allPairs.length * 2,
    assertionCount: allChecks.length,
    passedAssertions: passedChecks,
    failedAssertions: failedChecks,
    browserEvents: captureEvents,
  }, null, 2) + '\n');
  console.log(JSON.stringify({
    before: beforeFull,
    after: afterFull,
    pairs: allPairs.length,
    screenshots: allPairs.length * 2,
    assertions: allChecks.length,
    passedAssertions: passedChecks,
    failedAssertions: failedChecks.length,
    coverage: { total: coverage.total, covered: coverage.covered, exempt: coverage.exempt, uncovered: coverage.uncovered },
    output: OUT,
  }, null, 2));
}

main().catch(async (error) => {
  try { await stopChrome(); } catch {}
  writeFileSync(join(OUT, 'capture-failure.json'), JSON.stringify({
    error: error?.stack ?? String(error),
    completedPairs: allPairs.length,
    completedSteps: allSteps.length,
    captures: captureEvents,
  }, null, 2) + '\n');
  console.error(error?.stack ?? error);
  process.exitCode = 1;
});
