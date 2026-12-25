#!/usr/bin/env node
// Shared helpers for the storage-mounts acceptance lane: process lifecycle,
// HTTP, sqlite evidence, agent-browser driving and the step log.
//
// Everything here is deterministic and local: no fixture stands in for the
// success/bind/restart flow, and no helper ever prints a secret.
import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sleepFor = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

/** Trim a value for step details: long bodies keep their head only. */
export const brief = (value, max = 400) => {
  const text = typeof value === 'string' ? value : JSON.stringify(value ?? '');
  return text.length > max ? `${text.slice(0, max)}…` : text;
};

/**
 * Collapse whitespace before matching UI copy.
 *
 * The web host wraps prose at its own line boxes, so `innerText` inserts a
 * newline inside a sentence ("不会搬运
数据"). Assertions must be about the
 * sentence, not the line box, so every UI-text match goes through this.
 */
export const norm = (value) => String(value ?? '').replace(/\s+/g, '');

/** True when nothing listens on the port (macOS: lsof, else a connect probe). */
export async function portFree(port) {
  try {
    execFileSync('lsof', ['-nP', `-iTCP:${port}`, '-sTCP:LISTEN'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] });
    return false;
  } catch {
    // lsof exits 1 with no match on macOS.
  }
  return new Promise((resolve) => {
    const socket = net.connect({ host: '127.0.0.1', port });
    const finish = (free) => {
      socket.destroy();
      resolve(free);
    };
    socket.setTimeout(800);
    socket.once('connect', () => finish(false));
    socket.once('timeout', () => finish(true));
    socket.once('error', () => finish(true));
  });
}

export async function requirePortFree(port) {
  if (!(await portFree(port))) throw new Error(`port ${port} is already listening; pick another 13600-13799 port`);
}

/** Wait until GET /v1/health answers with this child's pid. */
export async function waitHealthy(port, pid, timeoutMs = 45_000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const response = await fetch(`http://127.0.0.1:${port}/v1/health`);
      if (response.ok) {
        const body = await response.json();
        if (pid === undefined || body.pid === pid) return body;
      }
    } catch {
      /* not up yet */
    }
    await sleep(150);
  }
  throw new Error(`keel serve did not become healthy on ${port}`);
}

/**
 * A `keel serve` process. `env` is merged with the caller's environment; the
 * caller passes only non-secret topology (paths/auth/tenant) plus the secret
 * and admin keys read from 0600 files.
 */
export class ServeProcess {
  constructor({ bin, project, globalConfig, webDir, port, env, logPath }) {
    Object.assign(this, { bin, project, globalConfig, webDir, port, env, logPath });
    this.child = null;
  }

  async start() {
    fs.appendFileSync(this.logPath, `\n--- start ${new Date().toISOString()} ---\n`);
    const args = ['serve', '--project', this.project, '--config', this.globalConfig];
    if (this.webDir) args.push('--web-dir', this.webDir);
    const log = fs.openSync(this.logPath, 'a');
    this.child = spawn(this.bin, args, {
      env: { ...process.env, ...this.env },
      stdio: ['ignore', log, log],
      detached: false,
    });
    fs.closeSync(log);
    this.child.unref();
    const health = await waitHealthy(this.port, this.child.pid);
    return health;
  }

  async stop({ signal = 'SIGTERM', timeoutMs = 15_000 } = {}) {
    if (!this.child || this.child.exitCode !== null) return 'already exited';
    const pid = this.child.pid;
    const exited = new Promise((resolve) => this.child.once('exit', resolve));
    try {
      process.kill(pid, signal);
    } catch {
      /* gone already */
    }
    const timer = setTimeout(() => {
      try {
        process.kill(pid, 'SIGKILL');
      } catch {
        /* gone already */
      }
    }, timeoutMs);
    const result = await Promise.race([exited, sleep(timeoutMs + 500).then(() => 'timeout')]);
    clearTimeout(timer);
    this.child = null;
    return result === 'timeout' ? 'sigkill' : `exit:${result?.toString?.() ?? ''}`;
  }
}

/** GET a JSON document from the deployment; local-only needs no bearer. */
export async function apiGet(port, route) {
  const response = await fetch(`http://127.0.0.1:${port}${route}`);
  const text = await response.text();
  let body = null;
  try {
    body = JSON.parse(text);
  } catch {
    body = { raw: text.slice(0, 400) };
  }
  return { status: response.status, body };
}

/** POST a JSON body (board rows). Writes are what the local admin may do. */
export async function apiPost(port, route, payload) {
  const response = await fetch(`http://127.0.0.1:${port}${route}`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(payload),
  });
  const text = await response.text();
  let body = null;
  try {
    body = JSON.parse(text);
  } catch {
    body = { raw: text.slice(0, 400) };
  }
  return { status: response.status, body };
}

/** PUT a JSON document with the admin bearer (tenant config only). */
export async function apiPutAdmin(port, route, payload, adminKey) {
  const response = await fetch(`http://127.0.0.1:${port}${route}`, {
    method: 'PUT',
    headers: { 'content-type': 'application/json', authorization: `Bearer ${adminKey}` },
    body: JSON.stringify(payload),
  });
  const text = await response.text();
  return { status: response.status, body: text ? JSON.parse(text) : null };
}

/** sqlite3 read-only query helper; `-readonly` keeps evidence from writing. */
export function sqlite(dbPath, sql) {
  try {
    const out = execFileSync('sqlite3', ['-readonly', dbPath, sql], {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    return { ok: true, out: out.trim() };
  } catch (error) {
    return { ok: false, out: `${error.stdout ?? ''}${error.stderr ?? ''}`.trim() };
  }
}

/**
 * Query a copy of a live SQLite namespace.
 *
 * A WAL-mode database that a running process has open cannot be opened
 * `-readonly` for the first read in a while: sqlite needs to recover the WAL
 * first, and a readonly connection refuses. Evidence therefore reads a
 * snapshot (db + -wal + -shm copied to a scratch dir) and never touches the
 * deployment's files.
 */
export function sqliteSnapshot(dbPath, sql, { scratch = '/tmp/keel-storage-e2e-snap' } = {}) {
  const dir = path.join(scratch, `${path.basename(dbPath).replace(/\W/g, '_')}-${process.pid}-${Date.now()}`);
  fs.mkdirSync(dir, { recursive: true });
  const copy = path.join(dir, path.basename(dbPath));
  try {
    fs.copyFileSync(dbPath, copy);
    for (const suffix of ['-wal', '-shm']) {
      const side = `${dbPath}${suffix}`;
      if (fs.existsSync(side)) fs.copyFileSync(side, `${copy}${suffix}`);
    }
  } catch (error) {
    return { ok: false, out: `snapshot: ${error.message}` };
  }
  try {
    const out = execFileSync('sqlite3', [copy, sql], {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    return { ok: true, out: out.trim() };
  } catch (error) {
    return { ok: false, out: `${error.stdout ?? ''}${error.stderr ?? ''}`.trim() };
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

/** One table's names, ordered; a missing file is an error string. */
export function sqliteTables(dbPath, options = {}) {
  const result = sqliteSnapshot(dbPath, "select name from sqlite_master where type='table' order by name", options);
  return result.ok ? result.out.split('\n').filter(Boolean) : [];
}

/**
 * agent-browser CLI driver. One named session per lane run; every call is a
 * separate CLI invocation against the same live browser. The lane asserts with
 * `evalJson`, which returns parsed JSON from a JS expression.
 */
export class Browser {
  constructor(session, { viewport = [1440, 900] } = {}) {
    this.session = session;
    this.viewport = viewport;
    this.closed = false;
  }

  run(args, { timeout = 45_000, json = false } = {}) {
    const base = ['--session', this.session];
    if (json) base.push('--json');
    const out = execFileSync('agent-browser', [...base, ...args], {
      encoding: 'utf8',
      timeout,
      stdio: ['ignore', 'pipe', 'pipe'],
      maxBuffer: 32 * 1024 * 1024,
    });
    return out;
  }

  async open(url) {
    this.run(['set', 'viewport', String(this.viewport[0]), String(this.viewport[1])]);
    this.run(['open', url]);
    this.run(['wait', '--load', 'networkidle']);
    this.closed = false;
  }

  /**
   * Open and prove the page actually rendered.
   *
   * A cold browser daemon can return from `open` before a renderer has a
   * document (observed once: no page request reached the server at all), and
   * `wait --load networkidle` on an empty document returns immediately. The
   * lane therefore re-opens until `probe` answers truthy, and reports the URL
   * and readyState it actually saw when it gives up.
   */
  async openVerified(url, probe, { attempts = 3, timeout = 25_000, label = url } = {}) {
    // A stale page from the PREVIOUS server also satisfies a "does this element
    // exist" probe, which silently tests the old deployment. Every open carries
    // a unique nonce in the query string, and the probe must see it: only a
    // document loaded from this call can pass.
    const nonce = `e2e-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const separator = url.includes('?') ? '&' : '?';
    const target = `${url}${separator}probe=${nonce}`;
    const fresh = `location.search.includes(${JSON.stringify(nonce)}) && (${probe})`;
    let last = null;
    for (let attempt = 1; attempt <= attempts; attempt += 1) {
      this.open(target);
      try {
        await this.waitFor(fresh, { timeout, label });
        return { attempts: attempt, url: this.evalJson('location.href') };
      } catch (error) {
        last = {
          attempt,
          error: error.message,
          href: this.evalJson('location.href'),
          readyState: this.evalJson('document.readyState'),
        };
        // A renderer that holds no document needs a real re-open, not a retry
        // of the probe on the same (blank) page.
        this.run(['reload'], { timeout: 20_000 });
      }
    }
    throw new Error(`${label} never rendered after ${attempts} opens: ${JSON.stringify(last)}`);
  }

  /** Run a JS expression and parse its JSON answer. */
  evalJson(expression, { timeout = 30_000 } = {}) {
    const out = execFileSync('agent-browser', ['--session', this.session, 'eval', '--stdin', '--json'], {
      input: expression,
      encoding: 'utf8',
      timeout,
      stdio: ['pipe', 'pipe', 'pipe'],
      maxBuffer: 32 * 1024 * 1024,
    });
    const payload = JSON.parse(out);
    // `eval --json` answers {success, data:{result}, error}: unwrap `result`
    // so callers see the expression's own value.
    if (payload?.data?.result !== undefined) return payload.data.result;
    if (payload?.data !== undefined) return payload.data;
    return payload;
  }

  /** Wait until `expression` evaluates truthy, polling; throws with the last value. */
  async waitFor(expression, { timeout = 25_000, interval = 250, label = expression } = {}) {
    const deadline = Date.now() + timeout;
    let last;
    while (Date.now() < deadline) {
      try {
        last = this.evalJson(expression, { timeout: 15_000 });
      } catch (error) {
        last = `eval error: ${error.message}`;
      }
      if (last) return last;
      await sleep(interval);
    }
    throw new Error(`browser wait timed out: ${label} (last=${brief(last, 200)})`);
  }

  /** The visible text of one data-testid node (empty when absent). */
  textOf(testID) {
    return this.evalJson(
      `(()=>{const e=document.querySelector('[data-testid=${JSON.stringify(testID)}]');return e?e.innerText:'';})()`,
    );
  }

  exists(testID) {
    return this.evalJson(`(()=>{return document.querySelector('[data-testid=${JSON.stringify(testID)}]')!==null;})()`);
  }

  clickTestID(testID) {
    this.run(['find', 'testid', testID, 'click']);
  }

  /** Click the option row by its visible name inside an open listbox. */
  clickOption(name) {
    this.run(['find', 'role', 'option', 'click', '--name', name]);
  }

  /**
   * Capture a screenshot.
   *
   * `full` is deliberately NOT Chromium's full-page capture: on a page taller
   * than the viewport the web host re-measures text at a wrong width, so the
   * PNG comes back with the card text squeezed to one character per line while
   * the DOM still measures correctly. The lane instead resizes the viewport to
   * the page height, captures, and restores — the same pixels, measured at the
   * real width. `textProbe` re-asserts the text column after the capture so a
   * regression in that host path fails the step instead of shipping a squeezed
   * image.
   */
  async shot(dir, name, { full = true, testID = '', textProbe = null, minText = 200 } = {}) {
    fs.mkdirSync(dir, { recursive: true });
    const target = path.join(dir, `${name}.png`);
    if (testID) {
      this.run(['screenshot', `[data-testid="${testID}"]`, target]);
      return target;
    }
    const width = this.viewport[0];
    if (full) {
      const height = Math.min(4000, Math.max(this.viewport[1], this.evalJson('Math.ceil(document.documentElement.scrollHeight)')));
      this.run(['set', 'viewport', String(width), String(height)]);
      await sleepFor(400);
      this.run(['screenshot', target]);
      this.run(['set', 'viewport', String(this.viewport[0]), String(this.viewport[1])], { timeout: 30_000 });
      await sleepFor(400);
    } else {
      this.run(['screenshot', target]);
    }
    if (textProbe) {
      const measured = this.evalJson(textProbe);
      if (measured < minText) {
        throw new Error(`screenshot ${name}: text column collapsed to ${measured}px (< ${minText}px)`);
      }
    }
    return target;
  }

  close() {
    if (this.closed) return;
    try {
      this.run(['close'], { timeout: 20_000 });
    } catch {
      /* the browser may already be gone */
    }
    this.closed = true;
  }
}

/**
 * The step log. One entry per acceptance step; every entry carries the
 * assertions, the screenshots it produced and its structured details. `finish`
 * writes steps.json, which report.mjs renders (the report is never hand-written).
 */
export class Steps {
  constructor(evidence) {
    this.evidence = evidence;
    this.list = [];
    this.current = null;
    this.screenshots = 0;
    this.failures = 0;
  }

  begin(id, title) {
    this.current = {
      id,
      title,
      startedAt: new Date().toISOString(),
      status: 'running',
      checks: [],
      screenshots: [],
      details: {},
    };
    this.list.push(this.current);
    console.log(`\n[step] ${id}: ${title}`);
    return this.current;
  }

  check(label, ok, actual, expected) {
    const entry = { label, ok: Boolean(ok), actual: brief(actual), expected };
    this.current.checks.push(entry);
    if (!ok) this.failures += 1;
    console.log(`  ${ok ? 'ok  ' : 'FAIL'} ${label}${ok ? '' : ` (actual: ${brief(actual)} want: ${brief(expected)})`}`);
  }

  shot(file) {
    this.current.screenshots.push(path.relative(this.evidence, file));
    this.screenshots += 1;
    console.log(`  shot ${path.relative(this.evidence, file)}`);
  }

  detail(key, value) {
    this.current.details[key] = value;
  }

  finish(status = 'passed') {
    if (!this.current) return;
    this.current.status = status;
    this.current.durationMs = Date.now() - new Date(this.current.startedAt).getTime();
    this.current = null;
  }

  /** A step whose body threw: record the error and rethrow after finishing. */
  async run(id, title, body) {
    this.begin(id, title);
    try {
      await body();
      this.finish('passed');
    } catch (error) {
      this.check('step completed', false, error.message, 'no exception');
      this.detail('error', String(error.stack || error));
      this.finish('failed');
      throw error;
    }
  }

  write(meta, file = 'steps.json') {
    const payload = {
      lane: 'keel-storage-e2e',
      ...meta,
      finishedAt: new Date().toISOString(),
      steps: this.list,
      failures: this.failures,
      screenshots: this.screenshots,
      pass: this.failures === 0,
    };
    fs.writeFileSync(path.join(this.evidence, file), `${JSON.stringify(payload, null, 2)}\n`);
    return payload;
  }
}

/** Write one JSON evidence document under <evidence>/data/<name>.json. */
export function saveJson(evidence, name, value) {
  const dir = path.join(evidence, 'data');
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, `${name}.json`), `${JSON.stringify(value, null, 2)}\n`);
}
