/**
 * network-bridge.mjs — 插件侧的 networkBridge helper 参考实现（Node >= 22，零依赖）。
 *
 * 契约（change keel-plugin-network-bridge，design D2）：
 * 宿主为声明了 `provides.network_bridge` 的 sidecar 注入四个变量（只在
 * `plugin.yaml` 的 `entry.env` 点名时）：
 *
 *   KEEL_NETWORK_BRIDGE_PORT     分配的整数回环端口（插件据此 bind）
 *   KEEL_NETWORK_BRIDGE_LOOPBACK http://127.0.0.1:<port>
 *   KEEL_NETWORK_BRIDGE_PUBLIC   <部署公网基址>/plugin/<插件id>（未配置时为空串）
 *   KEEL_NETWORK_BRIDGE_RUN_ID   本次分配 run id
 *
 * resolve 的结果与宿主 `netbridge.Resolve` 完全同算法：无公网基址时回 loopback，
 * 否则回 `<public>/<path>`，路径只做前导斜杠归一与重复斜杠折叠，不改变其余字符。
 * `internal/netbridge/helper_contract_test.go` 用 `node` 跑本文件逐例对比，
 * 两侧任何漂移都会让该测试失败。
 */

import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

/**
 * 构造一次 networkBridge 句柄。
 *
 * @param {{env?: Record<string,string|undefined>, port?: number}} [options]
 *   `env` 默认 `process.env`；`port` 缺省取 `KEEL_NETWORK_BRIDGE_PORT`。
 * @returns {{port: number, loopback: string, public: string, runId: string,
 *           resolve(input: {path?: string} | string): string}}
 */
export function networkBridge(options = {}) {
  const env = options.env ?? process.env;
  const port = options.port ?? Number.parseInt(env.KEEL_NETWORK_BRIDGE_PORT ?? '0', 10);
  if (!Number.isInteger(port) || port <= 0 || port > 65535) {
    throw new Error('networkBridge: KEEL_NETWORK_BRIDGE_PORT is not a valid port; '
      + 'the plugin manifest must declare provides.network_bridge and entry.env');
  }
  const loopback = (env.KEEL_NETWORK_BRIDGE_LOOPBACK ?? `http://127.0.0.1:${port}`).replace(/\/+$/, '');
  const publicBase = (env.KEEL_NETWORK_BRIDGE_PUBLIC ?? '').trim().replace(/\/+$/, '');
  const runId = env.KEEL_NETWORK_BRIDGE_RUN_ID ?? '';
  return {
    port,
    loopback,
    public: publicBase,
    runId,
    resolve(input) {
      const raw = typeof input === 'string' ? input : String(input?.path ?? '');
      const clean = cleanPath(raw);
      return publicBase === '' ? `${loopback}/${clean}` : `${publicBase}/${clean}`;
    },
  };
}

/**
 * 路径归一：去掉前导 `/` 与重复斜杠。`.`/`..` 段被拒绝（抛错），`?`/`#` 被拒绝。
 * 与宿主 `netbridge.CleanPath` 同义。
 */
export function cleanPath(raw) {
  const value = String(raw ?? '').trim();
  if (value === '' || value === '/') return '';
  if (/[?#]/.test(value)) throw new Error(`networkBridge: path ${JSON.stringify(raw)} must not carry a query or fragment`);
  for (const segment of value.split('/')) {
    if (segment === '.' || segment === '..') {
      throw new Error(`networkBridge: path ${JSON.stringify(raw)} carries a ${JSON.stringify(segment)} segment`);
    }
  }
  return value.replace(/^\/+/, '').replace(/\/+/, '/');
}

// 直接运行时打印一次解析结果，便于部署核查：
//   KEEL_NETWORK_BRIDGE_PUBLIC=... node network-bridge.mjs link/abc
if (process.argv[1] !== undefined && fileURLToPath(import.meta.url) === fileURLToPath(new URL(`file://${process.argv[1]}`))) {
  try {
    const bridge = networkBridge();
    console.log(JSON.stringify({
      port: bridge.port, loopback: bridge.loopback, public: bridge.public,
      runId: bridge.runId, resolved: bridge.resolve({ path: process.argv[2] ?? '' }),
    }));
  } catch (error) {
    console.error(error.message);
    process.exit(1);
  }
}

// 未使用但保留：读取声明文件版本，供需要把 env 来源写进诊断的插件参考。
export function readManifestVersion(packageDir) {
  try {
    return readFileSync(new URL('plugin.yaml', `file://${packageDir}/`), 'utf8');
  } catch {
    return '';
  }
}
