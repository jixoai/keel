// TUI harness · Settings › Storage, the live tail (change keel-storage-mounts,
// SSE).
//
// A dedicated harness (and test file) because the store is one module
// singleton: the section's other scenarios in `settings-storage.harness.tsx`
// deliberately leave the tail unsupported, and a stream case sharing their
// process would race their fallback state. Here the tail is the subject:
//
//   live        the stream opens, sends a snapshot and a fact; the page badge
//               reads 实时 and the fact re-reads the projections
//   snapshot    only a snapshot frame: the page renders from it without a GET
//   unsupported the route answers 503 storage_events_unavailable: the page
//               falls back to reads and says 不支持实时
//   denied      the route answers 403: same fallback, permission verdict
import { cleanup, effect, host, mount, Scroll, View } from "nsh";
import {
  deploymentCapabilities,
  setClientCapabilities,
  setDeploymentCapabilities,
} from "../data/capabilities";
import { KeelHttp, type FetchLike } from "../data/http";
import type { StorageStreamHandlers } from "../data/storage-admin";
import { store } from "../data/store";
import { resetStorageDraftsForTest, StorageSection } from "./settings-storage";

const scenario = (): string => String(host.params.scenario ?? "live");

const respond = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const engineDocs = () => ({
  engines: [
    {
      kind: "sqlite",
      displayName: "SQLite (embedded)",
      builtIn: true,
      capabilities: {
        durable: true,
        migrations: true,
        rowLevelSecurity: false,
        crossProcessLeases: false,
        listenNotify: false,
        embedded: true,
        multiProcess: false,
        requiresDSN: false,
      },
      settings: [{ key: "path", label: "Control database path", kind: "path", required: true, secret: false }],
    },
  ],
});

const mountsBody = (revision: number) => ({
  coreMount: "local",
  bindingsRevision: revision,
  mounts: [
    {
      name: "local",
      engine: "sqlite",
      core: true,
      boundScopes: ["core", "board", "superagent"],
      location: "/data/keel.db",
      health: "healthy",
    },
    { name: "team-pg", engine: "postgres", location: "schema keel (dsn_env KEEL_TEAM_DSN)", health: "unchecked" },
  ],
});

const bindingsBody = (revision: number) => ({
  revision,
  bindings: [
    { scope: "board", mount: "local", revision },
    { scope: "core", mount: "local", revision },
    { scope: "superagent", mount: "local", revision },
  ],
});

/** The route reads the tail's opener makes (mounts/engines/bindings/probe). */
const stub: FetchLike = async (input, init) => {
  const method = (init?.method ?? "GET").toUpperCase();
  const path = input.split("?")[0] ?? input;
  if (method === "GET" && path === "/v1/storage/engines") return respond(200, engineDocs());
  if (method === "GET" && path === "/v1/storage/mounts") return respond(200, mountsBody(2));
  if (method === "GET" && path === "/v1/storage/bindings") return respond(200, bindingsBody(2));
  if (method === "POST" && path.endsWith("/probe")) {
    const name = decodeURIComponent(path.slice("/v1/storage/mounts/".length, -"/probe".length));
    const row = mountsBody(2).mounts.find((mount) => mount.name === name);
    return respond(200, { mount: { ...row, health: "healthy" } });
  }
  return respond(404, { error: `no route for ${method} ${input}` });
};

store.setStorageTransport(new KeelHttp("", stub));

/** The tail the section opens. `live`/`snapshot` deliver frames a turn after
 * the subscribe (so the page's first render is the connecting state); the
 * refusal scenarios report their verdict at once. */
let streamHandlers: StorageStreamHandlers | null = null;
const fakeTail = {
  storageStream: (handlers: StorageStreamHandlers) => {
    streamHandlers = handlers;
    const which = scenario();
    if (which === "unsupported") {
      handlers.onState?.("offline", 0, "unsupported");
      return () => {};
    }
    if (which === "denied") {
      handlers.onState?.("offline", 0, "permission");
      return () => {};
    }
    handlers.onState?.("live", 0);
    // The server's first frame: the current projections.
    handlers.onSnapshot?.({
      coreMount: "local",
      bindingsRevision: 2,
      mounts: [
        {
          name: "local",
          engine: "sqlite",
          core: true,
          boundScopes: ["core", "board", "superagent"],
          location: "/data/keel.db",
          health: "healthy",
        },
        {
          name: "team-pg",
          engine: "postgres",
          core: false,
          boundScopes: ["board"],
          location: "schema keel (dsn_env KEEL_TEAM_DSN)",
          health: "healthy",
        },
      ],
      bindings: [
        { scope: "board", mount: "local", revision: 2 },
        { scope: "core", mount: "local", revision: 2 },
        { scope: "superagent", mount: "local", revision: 2 },
      ],
    });
    if (which === "live") {
      // A fact after the snapshot: the store must re-read the ordinary route.
      handlers.onEvent?.({ type: "bindings", revision: 3, scopes: ["board"] });
    }
    return () => {};
  },
};
store.setStorageEventsTransport(fakeTail);

// The deployment half: a connected deployment that serves the tail (except the
// scenarios that model a refusal/unwired answer).
setClientCapabilities({ "storage.manage": true, "storage.events": true });
const storageCapabilities = () => ({
  features: {
    "storage.manage": true,
    "storage.mounts": true,
    "storage.engines": true,
    "storage.bindings": true,
    // The `unsupported`/`denied` scenarios are refused by the route itself; the
    // bit stays on so the scheduler tries the stream once (that is what makes
    // the fallback visible).
    "storage.events": true,
  },
});

function assertDeploymentCapabilities(): void {
  const features = deploymentCapabilities().features;
  const wanted = storageCapabilities().features;
  const differs = (Object.keys(wanted) as Array<keyof typeof wanted>).some(
    (key) => features[key] !== wanted[key],
  );
  if (!differs) return;
  setDeploymentCapabilities(storageCapabilities());
}

function Harness() {
  assertDeploymentCapabilities();
  effect(() => {
    const snapshot = deploymentCapabilities();
    void snapshot;
    assertDeploymentCapabilities();
  });
  effect(() => {
    const timer = setTimeout(() => {
      resetStorageDraftsForTest();
      store.storageStarted.set(false);
      void store.refreshStorage();
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <Scroll testID="storage-live-scroll" style={{ flex: 1, minHeight: 0 }}>
        <StorageSection />
      </Scroll>
    </View>
  );
}

mount(Harness);

/** Tests only: a fact the way the server's next frame carries one. */
export function pushStorageFactForTest(event: Parameters<NonNullable<StorageStreamHandlers["onEvent"]>>[0]): void {
  streamHandlers?.onEvent?.(event);
}
