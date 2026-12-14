// TUI harness · Settings › Storage — the section alone, against an in-memory
// transport.
//
// An in-memory terminal has no origin for a relative URL to resolve against, so
// the harness installs a seam on the store (`setStorageTransport`) holding a
// real `KeelHttp` whose fetch is the stub below. What is under test is still the
// real transport parsing, the real store state machine and the real section —
// not a second fake client. The scenario comes from the launch parameter
// `host.params.scenario`:
//
//   list        the happy topology: core + team-pg + an unbound archive mount
//   empty       the API answers no mounts (the empty face)
//   loading     the reads never settle (the loading skeleton)
//   error       the reads answer 500 (the error face with a retry)
//   permission  the reads answer 403 (the read-only face)
//   notwired    the reads answer 503 storage_not_configured
//   probe-fail  one unchecked mount whose probe fails (503 + probe code)
//   conflict    a save answers 409 revision_conflict; the re-read shows the winner
//   refused     a save answers 400 (an undeclared target mount)
import { cleanup, effect, host, mount, Scroll, View } from "nsh";
import {
  deploymentCapabilities,
  setClientCapabilities,
  setDeploymentCapabilities,
} from "../data/capabilities";
import { KeelHttp, type FetchLike } from "../data/http";
import { store } from "../data/store";
import {
  resetStorageDraftsForTest,
  StorageSection,
} from "./settings-storage";

const scenario = (): string => String(host.params.scenario ?? "list");

const respond = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const pending = (): Promise<Response> => new Promise<Response>(() => {});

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
      settings: [
        { key: "path", label: "Control database path", kind: "path", required: true, secret: false },
        { key: "tenants", label: "Tenant directory", kind: "path", required: false, secret: false },
        { key: "busy_timeout", label: "Writer busy timeout", kind: "duration", required: false, secret: false },
        { key: "wal_limit", label: "WAL size limit (bytes)", kind: "int64", required: false, secret: false },
        { key: "synchronous", label: "Synchronous policy", kind: "enum", required: false, secret: false, enum: ["FULL", "NORMAL"] },
        { key: "fail_closed_on_sync_error", label: "Fail closed on sync error", kind: "bool", required: false, secret: false },
      ],
    },
    {
      kind: "postgres",
      displayName: "PostgreSQL (external)",
      builtIn: false,
      capabilities: {
        durable: true,
        migrations: true,
        rowLevelSecurity: true,
        crossProcessLeases: true,
        listenNotify: true,
        embedded: false,
        multiProcess: true,
        requiresDSN: true,
      },
      settings: [
        { key: "dsn_env", label: "DSN environment variable", kind: "env", required: true, secret: false },
        { key: "schema", label: "Core schema", kind: "string", required: false, secret: false, default: "public" },
        { key: "profile", label: "Deployment profile", kind: "enum", required: false, secret: false, enum: ["single", "cluster"], default: "single" },
        { key: "max_conns", label: "Pool size limit", kind: "int", required: false, secret: false },
        { key: "disable_rls", label: "Disable row-level security", kind: "bool", required: false, secret: false, default: false },
      ],
    },
  ],
});

type StubMount = {
  name: string;
  engine: string;
  core: boolean;
  boundScopes: string[];
  location: string;
  health: string;
  detail?: string;
  checkedAt?: string;
};

const seedMounts = (): StubMount[] => [
  {
    name: "local",
    engine: "sqlite",
    core: true,
    boundScopes: ["core"],
    location: "/var/lib/keel/keel.db",
    health: "healthy",
    checkedAt: "2026-12-05T09:00:00Z",
  },
  {
    name: "team-pg",
    engine: "postgres",
    core: false,
    boundScopes: ["board", "superagent"],
    location: "schema keel (dsn_env KEEL_TEAM_DSN)",
    health: "healthy",
    checkedAt: "2026-12-05T09:00:00Z",
  },
  {
    name: "archive",
    engine: "sqlite",
    core: false,
    boundScopes: [],
    location: "/var/lib/keel/archive.db",
    health: "unchecked",
  },
];

let mounts: StubMount[] = scenario() === "empty" ? [] : seedMounts();
let revision = 3;
let bindings = [
  { scope: "board", mount: "team-pg", revision: 2 },
  { scope: "core", mount: "local", revision: 1 },
  { scope: "superagent", mount: "team-pg", revision: 2 },
];
/** The conflict scenario's winner: another client moved board back to local and
 * bumped the revision before this page's save landed. */
let conflictPending = scenario() === "conflict";

const mountsBody = () => ({ coreMount: "local", bindingsRevision: revision, mounts });

const bindingsBody = () => ({ revision, bindings });

const bindingsWriteBody = () => ({ revision, restartRequired: true, bindings });

const probeBody = (name: string) => {
  const mount = mounts.find((row) => row.name === name);
  return { mount, error: "dial tcp 10.0.0.12:5432: connect: connection refused", code: "storage_probe_failed" };
};

const stub: FetchLike = async (input, init) => {
  const method = (init?.method ?? "GET").toUpperCase();
  const path = input.split("?")[0] ?? input;
  const bodyText = typeof init?.body === "string" ? init.body : "";
  const body = bodyText ? (JSON.parse(bodyText) as Record<string, unknown>) : {};
  const failReads = scenario() === "permission" || scenario() === "notwired" || scenario() === "error";

  if (method === "GET" && path === "/v1/storage/engines") {
    if (scenario() === "loading") return pending();
    if (failReads) return readFailure();
    return respond(200, engineDocs());
  }

  if (method === "GET" && path === "/v1/storage/mounts") {
    if (scenario() === "loading") return pending();
    if (failReads) return readFailure();
    return respond(200, mountsBody());
  }

  if (method === "GET" && path === "/v1/storage/bindings") {
    if (scenario() === "loading") return pending();
    if (failReads) return readFailure();
    return respond(200, bindingsBody());
  }

  if (method === "GET" && path.startsWith("/v1/storage/mounts/")) {
    const name = decodeURIComponent(path.slice("/v1/storage/mounts/".length));
    const mount = mounts.find((row) => row.name === name);
    if (!mount) return respond(404, { error: `mount ${name} is not declared`, code: "mount_not_found" });
    return respond(200, mount);
  }

  if (method === "POST" && path.endsWith("/probe")) {
    const name = decodeURIComponent(path.slice("/v1/storage/mounts/".length, -"/probe".length));
    const mount = mounts.find((row) => row.name === name);
    if (!mount) return respond(404, { error: `mount ${name} is not declared`, code: "mount_not_found" });
    if (name === "archive" || scenario() === "probe-fail") {
      mount.health = "unavailable";
      mount.detail = "dial tcp 10.0.0.12:5432: connect: connection refused";
      mount.checkedAt = "2026-12-06T10:00:00Z";
      return respond(503, probeBody(name));
    }
    mount.health = "healthy";
    mount.checkedAt = "2026-12-06T10:00:00Z";
    return respond(200, { mount });
  }

  if (method === "PUT" && path === "/v1/storage/bindings") {
    const expected = Number(body.expectedRevision ?? 0);
    if (scenario() === "conflict" && conflictPending) {
      // Another client won: revision moved, board is back on local.
      conflictPending = false;
      revision += 1;
      bindings = bindings.map((row) => (row.scope === "board" ? { ...row, mount: "local", revision } : row));
      return respond(409, { error: "the binding revision moved; re-read bindings and retry", code: "revision_conflict" });
    }
    if (scenario() === "refused") {
      return respond(400, { error: 'mount "ghost-pg" is not declared', code: "storage_bad_request" });
    }
    if (expected !== revision) {
      return respond(409, { error: "the binding revision moved; re-read bindings and retry", code: "revision_conflict" });
    }
    const updates = (body.bindings ?? {}) as Record<string, string>;
    revision += 1;
    bindings = bindings.map((row) =>
      updates[row.scope] ? { ...row, mount: updates[row.scope], revision } : row,
    );
    mounts = mounts.map((row) => {
      const scopes = bindings.filter((binding) => binding.mount === row.name).map((binding) => binding.scope);
      return { ...row, boundScopes: scopes };
    });
    return respond(200, bindingsWriteBody());
  }

  return respond(404, { error: `no route for ${method} ${input}` });
};

function readFailure(): Response {
  if (scenario() === "permission") return respond(403, { error: "storage management requires the deployment super admin", code: "storage_forbidden" });
  if (scenario() === "notwired") {
    return respond(503, { error: "storage management is not wired in this deployment", code: "storage_not_configured" });
  }
  return respond(500, { error: "存储拓扑暂时不可用" });
}

store.setStorageTransport(new KeelHttp("", stub));

// The tail's seam: the harness supplies a stream that never connects (a
// deployment without the event source is the common harness shape, and the
// scheduler then keeps the poll). The dedicated SSE tests drive real frames in
// `storage-events.test.ts`.
store.setStorageEventsTransport({
  storageStream: (handlers) => {
    handlers.onState?.("offline", 0, "unsupported");
    return () => {};
  },
});

// This client renders the page (App.tsx registers the same bit in a product
// launch). The deployment half is a separate fact and the store's boot probe
// (offline in a terminal harness) clears it; the effect below re-asserts it
// whenever the snapshot disagrees, so the page sees a connected deployment —
// the same shape a live `keel serve` answers.
//
// The "this deployment reports no storage.manage" face is NOT a scenario here:
// the capability snapshot is process-global and tests in a file run concurrently,
// so one scenario writing `storage.manage: false` would poison another's page.
// That face is covered by `storageAccess`'s unit test instead.
setClientCapabilities({ "storage.manage": true });
const storageCapabilities = () => ({
  features: {
    "storage.manage": true,
    "storage.mounts": true,
    "storage.engines": true,
    "storage.bindings": true,
    "storage.events": scenario() !== "no-events",
  },
});

/** Assert the deployment half whenever the store's snapshot disagrees: the
 * boot probe and any later reset land here, and the condition stops the effect
 * from looping (it only writes when the bits differ). */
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
  // The snapshot may be cleared a turn later (the boot probe settles after the
  // mount): re-assert it, and re-run the page's read after the first answer.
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
      <Scroll testID="storage-scroll" style={{ flex: 1, minHeight: 0 }}>
        <StorageSection />
      </Scroll>
    </View>
  );
}

mount(Harness);
