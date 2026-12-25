// The storage topology data layer's contract (change keel-storage-mounts,
// Slice 7 UI): the wire parsers, the failure vocabulary, the binding write
// rules and the TOML sample. Pure: no transport, no component.
//
// The rules pinned here are the ones a page must not get wrong:
//   - a mount projection is redacted by construction (no DSN),
//   - `core` is never offered as a rebind target,
//   - a rebind never claims data was moved,
//   - a write carries the revision the reader saw and only changed scopes,
//   - a 409 is a conflict (with the winner's revision), a 403 is the
//     permission face, and a 503 probe failure is not "not wired".
import { expect, test } from "nsh/test";
import {
  bindingDraftOf,
  bindingMountOptions,
  bindingWriteOf,
  boundMountsBroken,
  draftIsDirty,
  engineCapabilityBadges,
  engineNamed,
  enginePlacement,
  mountsNeedingProbe,
  mountTomlSnippet,
  parseStorageBindings,
  parseStorageBindingsWrite,
  parseStorageEngines,
  parseStorageMount,
  parseStorageMounts,
  parseStorageProbe,
  rebindWarning,
  storageAccess,
  storageFailureOf,
  storageFailureTitle,
  storageHealthLabel,
  storageIsWritable,
  storageStreamBadgeLabel,
} from "./storage-admin";

const engineWire = {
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
    {
      kind: "postgres",
      displayName: "PostgreSQL (external)",
      version: "pg18",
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
        { key: "profile", label: "Deployment profile", kind: "enum", required: false, secret: false, enum: ["single", "cluster"] },
      ],
    },
  ],
};

const mountWire = {
  coreMount: "local",
  bindingsRevision: 7,
  mounts: [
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
    },
    {
      name: "archive",
      engine: "sqlite",
      core: false,
      location: "/var/lib/keel/archive.db",
      health: "unchecked",
    },
    // A broken projection must not become a row with an invented name.
    { engine: "sqlite", location: "/tmp/x.db", health: "healthy" },
  ],
};

test("parseStorageEngines: 能力位来自描述符，未知字段被丢弃", () => {
  const view = parseStorageEngines({
    engines: [
      ...engineWire.engines,
      { kind: "sqlite", capabilities: { durable: true }, extra: "ignored" },
    ],
  });
  expect(view.engines.length).toBe(3);
  const sqlite = engineNamed(view.engines, "sqlite")!;
  // SQLite's truth: embedded + single-process, no RLS/leases/NOTIFY.
  expect(sqlite.capabilities.embedded).toBe(true);
  expect(sqlite.capabilities.multiProcess).toBe(false);
  expect(sqlite.capabilities.rowLevelSecurity).toBe(false);
  expect(sqlite.capabilities.requiresDSN).toBe(false);
  expect(sqlite.builtIn).toBe(true);
  const postgres = engineNamed(view.engines, "postgres")!;
  expect(postgres.capabilities.rowLevelSecurity).toBe(true);
  expect(postgres.capabilities.multiProcess).toBe(true);
  expect(postgres.capabilities.requiresDSN).toBe(true);
  expect(postgres.version).toBe("pg18");
  expect(postgres.settings.find((field) => field.key === "profile")?.enum).toEqual(["single", "cluster"]);
});

test("engineCapabilityBadges/enginePlacement: 徽标与归位句都由描述符推导", () => {
  const view = parseStorageEngines(engineWire);
  const sqlite = engineNamed(view.engines, "sqlite")!;
  const badges = engineCapabilityBadges(sqlite);
  expect(badges.find((badge) => badge.label === "多进程")?.on).toBe(false);
  expect(badges.find((badge) => badge.label === "内嵌")?.on).toBe(true);
  expect(enginePlacement(sqlite)).toContain("单进程");
  expect(enginePlacement(sqlite)).toContain("内置");
  const postgres = engineNamed(view.engines, "postgres")!;
  expect(enginePlacement(postgres)).toContain("多进程");
  expect(enginePlacement(postgres)).toContain("需要外部 DSN");
});

test("parseStorageMounts: 脱敏位置、core 标记与绑定版本；没有名字的行被丢弃", () => {
  const view = parseStorageMounts(mountWire);
  expect(view.coreMount).toBe("local");
  expect(view.bindingsRevision).toBe(7);
  expect(view.mounts.length).toBe(3);
  const team = view.mounts.find((mount) => mount.name === "team-pg")!;
  // The API's projection carries the dsn_env NAME and never a DSN value.
  expect(team.location).toContain("dsn_env KEEL_TEAM_DSN");
  expect(team.location).not.toContain("postgres://");
  expect(team.boundScopes).toEqual(["board", "superagent"]);
  // The core flag survives even when the API omits it but the name matches.
  expect(view.mounts.find((mount) => mount.name === "local")!.core).toBe(true);
});

test("parseStorageMounts: 空列表是空态，不是错误；健康词为空即未检查", () => {
  const empty = parseStorageMounts({ coreMount: "", bindingsRevision: 0, mounts: [] });
  expect(empty.mounts).toEqual([]);
  const unchecked = parseStorageMounts({
    coreMount: "local",
    mounts: [{ name: "local", engine: "sqlite", health: "", location: "/db" }],
  });
  expect(unchecked.mounts[0].health).toBe("unchecked");
  expect(storageHealthLabel("unchecked")).toBe("未检查");
});

test("mountsNeedingProbe/boundMountsBroken: 未检查的 mount 需要探测；未绑定的坏 mount 不算阻塞", () => {
  const view = parseStorageMounts(mountWire);
  expect(mountsNeedingProbe(view.mounts).map((mount) => mount.name)).toEqual(["archive"]);
  const broken = parseStorageMounts({
    coreMount: "local",
    mounts: [
      { name: "local", engine: "sqlite", core: true, boundScopes: ["core"], health: "unavailable", location: "/a" },
      { name: "archive", engine: "sqlite", health: "unavailable", location: "/b" },
    ],
  });
  expect(boundMountsBroken(broken.mounts).map((mount) => mount.name)).toEqual(["local"]);
});

test("bindingDraftOf/bindingMountOptions: 首启跟随 core；选项按名字排序", () => {
  const mounts = parseStorageMounts(mountWire).mounts;
  const empty = bindingDraftOf(null, "local");
  expect(empty).toEqual({ board: "local", superagent: "local" });
  const persisted = bindingDraftOf(
    parseStorageBindings({
      revision: 7,
      bindings: [
        { scope: "board", mount: "team-pg", revision: 2 },
        { scope: "superagent", mount: "team-pg", revision: 2 },
      ],
    }),
    "local",
  );
  expect(persisted).toEqual({ board: "team-pg", superagent: "team-pg" });
  expect(bindingMountOptions(mounts)).toEqual(["archive", "local", "team-pg"]);
});

test("bindingWriteOf: 只写变化的 scope，并带上读者看到的 revision", () => {
  const base = { board: "team-pg", superagent: "team-pg" };
  expect(bindingWriteOf(base, base, 7)).toBeNull();
  expect(bindingWriteOf({ ...base, board: "local" }, base, 7)).toEqual({
    bindings: { board: "local" },
    expectedRevision: 7,
  });
  // Both changed: both go in, in one CAS write.
  expect(bindingWriteOf({ board: "local", superagent: "archive" }, base, 7)).toEqual({
    bindings: { board: "local", superagent: "archive" },
    expectedRevision: 7,
  });
  // An empty target is not a write (a select cleared is not a rebind).
  expect(bindingWriteOf({ ...base, board: "  " }, base, 7)).toBeNull();
  expect(draftIsDirty({ ...base, board: "local" }, base)).toBe(true);
  expect(draftIsDirty(base, base)).toBe(false);
});

test("rebindWarning: 改绑不搬数据，旧命名空间留在原 mount；core 没有这条提示", () => {
  const warning = rebindWarning("board", "local", "team-pg")!;
  expect(warning).toContain("不会搬运数据");
  expect(warning).toContain("local");
  expect(warning).toContain("从空开始");
  // core is immutable through the API: no rebind copy applies to it.
  expect(rebindWarning("core", "local", "team-pg")).toBeNull();
  // No change, no warning.
  expect(rebindWarning("board", "team-pg", "team-pg")).toBeNull();
});

test("mountTomlSnippet: 只给可追加的 [[storage.mounts]]，不含 core_mount", () => {
  const postgres = mountTomlSnippet("team-pg", "postgres");
  expect(postgres).toContain("[[storage.mounts]]");
  expect(postgres).toContain('name = "team-pg"');
  expect(postgres).toContain('dsn_env = "KEEL_TEAM_DSN"');
  expect(postgres).toContain("[storage.mounts.namespaces]");
  // Copying it must never move the core selection.
  expect(postgres).not.toContain("core_mount");
  expect(postgres).not.toContain("[storage]\n");
  const sqlite = mountTomlSnippet("archive", "sqlite");
  expect(sqlite).toContain('engine = "sqlite"');
  expect(sqlite).toContain('path = "/path/to/archive.db"');
  expect(sqlite).not.toContain("core_mount");
  // An empty name falls back to the sample's own name, not an invalid entry.
  expect(mountTomlSnippet("  ", "postgres")).toContain('name = "team-pg"');
});

test("storageFailureOf: 403/409/400/503 各自的设计面，网络错误单独一类", () => {
  expect(storageFailureOf({ status: 403, code: "storage_forbidden", message: "denied" }).kind).toBe("permission");
  const conflict = storageFailureOf({ status: 409, code: "revision_conflict", message: "moved", revision: 9 });
  expect(conflict.kind).toBe("conflict");
  expect(conflict.revision).toBe(9);
  expect(storageFailureOf({ status: 400, code: "storage_bad_request", message: "core is fixed" }).kind).toBe("refused");
  // A probe 503 is a failed check, not an unwired deployment.
  expect(storageFailureOf({ status: 503, code: "storage_probe_failed", message: "refused" }).kind).toBe("probe");
  expect(storageFailureOf({ status: 503, code: "storage_not_configured", message: "unwired" }).kind).toBe("not-wired");
  expect(storageFailureOf(new Error("offline")).kind).toBe("network");
  expect(storageFailureOf({ status: 500, message: "boom" }).kind).toBe("error");
});

test("storageFailureTitle: 每个面对读者说人话（读/写/探测各有措辞）", () => {
  const permission = storageFailureOf({ status: 403, message: "denied" });
  expect(storageFailureTitle(permission, "read")).toContain("没有读取");
  expect(storageFailureTitle(permission, "write")).toContain("没有修改");
  const conflict = storageFailureOf({ status: 409, message: "moved" });
  expect(storageFailureTitle(conflict, "write")).toContain("其他客户端");
  const probe = storageFailureOf({ status: 503, code: "storage_probe_failed", message: "refused" });
  expect(storageFailureTitle(probe, "probe")).toContain("连接测试");
});

test("storageAccess: 403 与能力位都只读，只有 read-write 才写", () => {
  expect(storageAccess(true, false, true)).toBe("read-write");
  expect(storageAccess(true, true, true)).toBe("read-only-permission");
  expect(storageAccess(true, false, false)).toBe("read-only-capability");
  expect(storageAccess(false, false, true)).toBe("unavailable");
  expect(storageIsWritable("read-write")).toBe(true);
  expect(storageIsWritable("read-only-permission")).toBe(false);
  expect(storageIsWritable("read-only-capability")).toBe(false);
  expect(storageIsWritable("unavailable")).toBe(false);
});

test("storage stream badge: only a known-off capability earns the unsupported verdict", () => {
  const base = { live: false, state: "connecting" as const, offline: null };
  // Both halves on, first open still in flight.
  expect(storageStreamBadgeLabel({ ...base, capabilityKnown: true, eventsOn: true })).toBe("连接中");
  // The deployment explicitly says no: the unsupported verdict is earned.
  expect(storageStreamBadgeLabel({ ...base, capabilityKnown: true, eventsOn: false })).toBe("不支持实时 · 兜底读取");
  // The capability document has not answered (startup, or a failed probe):
  // saying "unsupported" would invent a deployment fact. The page only says
  // it is falling back to reads.
  expect(storageStreamBadgeLabel({ ...base, capabilityKnown: false, eventsOn: false })).toBe("兜底读取");
  // A route-level unsupported answer is a fact even while the bit was on.
  expect(storageStreamBadgeLabel({ live: false, state: "offline", offline: "unsupported", capabilityKnown: true, eventsOn: true })).toBe("不支持实时 · 兜底读取");
  expect(storageStreamBadgeLabel({ live: false, state: "offline", offline: "failed", capabilityKnown: true, eventsOn: true })).toBe("兜底读取");
  expect(storageStreamBadgeLabel({ live: true, state: "live", offline: null, capabilityKnown: true, eventsOn: true })).toBe("实时");
  expect(storageStreamBadgeLabel({ live: false, state: "reconnecting", offline: null, capabilityKnown: true, eventsOn: true })).toBe("重连中");
});

test("parseStorageBindingsWrite/probe/mount: 写答案总说 restartRequired；探测失败的 mount 仍可读", () => {
  const write = parseStorageBindingsWrite({
    revision: 8,
    bindings: [{ scope: "board", mount: "local", revision: 8 }],
  });
  // A missing field must not tell the reader no restart is needed.
  expect(write.restartRequired).toBe(true);
  expect(write.revision).toBe(8);

  const probe = parseStorageProbe({
    mount: { name: "archive", engine: "sqlite", location: "/db", health: "unavailable" },
    error: "dial tcp: refused",
    code: "storage_probe_failed",
  });
  expect(probe.mount.name).toBe("archive");
  expect(probe.error).toContain("refused");
  expect(parseStorageMount({ name: "local", engine: "sqlite", core: true, health: "healthy" }).core).toBe(true);
  // A body without a mount is malformed, not an empty success.
  let threw = false;
  try {
    parseStorageProbe({ error: "refused" });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});
