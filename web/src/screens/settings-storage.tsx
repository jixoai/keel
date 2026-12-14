// Settings › Storage (change keel-storage-mounts, Slice 7 UI).
//
// The page is a read-only projection of the deployment's storage topology plus
// one write: the data-domain binding matrix. It draws:
//
//   · the core mount's state card — name, engine, health, bindings revision;
//   · the compiled-in engines, with the capabilities the API reports (nothing
//     is hardcoded per engine: SQLite's single-process fact and PostgreSQL's
//     RLS/multi-process facts come from their descriptors);
//   · the declared mounts: redacted location, health/detail/last check, which
//     scopes use each one, and a read-only 连接测试 per mount. An unbound mount
//     reports degraded; it never blocks the page;
//   · the binding matrix: `core` is locked, `board`/`superagent` are chosen
//     from the declared mounts and saved under the read's `expectedRevision`.
//     A 409 means another client won — the page says so and re-reads; a 400
//     names the refusal; success raises the restart banner;
//   · the "add a mount" block: a TOML sample (built from the reader's choice)
//     with a copy button, and the pointer to docs/STORAGE-MOUNTS.md. The UI
//     never writes a configuration file — mounts are infrastructure;
//   · the rebind explanation: no data is moved, the old namespace stays on disk,
//     and a target without the namespace starts empty. The save asks first.
//
// States it must draw (and does): loading skeleton, empty (no mounts — the core
// mount always exists, so this means the API answered nothing), error with a
// retry, permission (read-only: a GET 403 or `storage.manage` off disables every
// write control and says why), and success (toast + restart banner).
//
// The health/binding reads are re-read while the section is open
// (`useStorageAutoRefresh`); the orchestrator swaps that schedule for SSE later
// without touching this page's data layer.
import { Clipboard, cleanup, effect, signal, Text, View, windowSize } from "nsh";
import {
  Alert,
  AlertDialog,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyMedia,
  EmptyTitle,
  Field,
  Input,
  Select,
  Separator,
  Skeleton,
  color,
  font,
  lineHeight,
  space,
  typeScale,
  weight,
  type SelectItem,
  radius,
  corners,
  column,} from "../ui/kit";
import { Icon } from "../ui/icons";
// The storage gate is a *feature* bit from `GET /v1/capabilities`
// (`storage.manage`), not an account permission key: the account half is the
// routes' own 403, which the page treats as the read-only face.
import { can } from "../data/capabilities";
import { store } from "../data/store";
import { fieldHeightProp, isMobile, touchStyle } from "./books/common";
import {
  STORAGE_DOCS_PATH,
  STORAGE_RESTART_SENTENCE,
  bindingDraftOf,
  bindingMountOptions,
  bindingWriteOf,
  draftIsDirty,
  engineCapabilityBadges,
  engineNamed,
  enginePlacement,
  mountNamed,
  mountTomlSnippet,
  mountsNeedingProbe,
  rebindWarning,
  storageFailureRetryable,
  storageFailureTitle,
  storageHealthLabel,
  storageHealthTone,
  storageIsWritable,
  storageAccess,
  storageScopeLabel,
  type StorageBindingDraft,
  type StorageBindingsWriteRequest,
  type StorageEngineKind,
  type StorageEngineView,
  type StorageFailure,
  type StorageMountView,
  type StorageScope,
} from "../data/storage-admin";
import { loadStorageSection, useStorageAutoRefresh } from "../data/storage-refresh";

// ---- drafts (module-level, like every other settings section) -------------

/** The matrix draft; seeded from the persisted matrix whenever the section's
 * read lands (a 409's re-read re-seeds it with the winner). */
const draftBoard = signal("");
const draftSuperagent = signal("");

/** The「新增 mount」sample: the name and engine the reader picks. The block
 * writes no file. */
const newMountName = signal("team-pg");
const newMountEngine = signal<StorageEngineKind>("postgres");
/** The sample's last clipboard answer, so a read-only clipboard says so. */
const snippetCopy = signal<{ ok: boolean; text: string } | null>(null);

/** The pending save (the confirm dialog's question). */
const confirmingSave = signal(false);

/** The last matrix document the draft was seeded from (`revision|rows`). A
 * re-read that returns the same document must not overwrite an edit. */
let lastSeedKey: string | null = null;

/** Seed the draft from the matrix; a read that has not landed keeps the last
 * draft (an edit typed before the first answer is not thrown away). */
const seedDraft = (bindings: ReturnType<typeof bindingDraftOf> | null) => {
  if (!bindings) return;
  draftBoard.set(bindings.board);
  draftSuperagent.set(bindings.superagent);
};

const draftOf = (): StorageBindingDraft => ({ board: draftBoard(), superagent: draftSuperagent() });

/** The persisted draft from the current read, or `null` before the first one. */
const persistedDraft = (): StorageBindingDraft | null => {
  const mounts = store.storageMounts();
  if (!mounts) return null;
  return bindingDraftOf(store.storageBindings(), mounts.coreMount);
};

const draftRequired = (): boolean => draftIsDirty(draftOf(), persistedDraft() ?? { board: "", superagent: "" });

// ---- the status card ------------------------------------------------------

function StatusRow(props: { label: string; value: string; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{
        flexDirection: isMobile() ? "column" : "row",
        alignItems: isMobile() ? "flex-start" : "center",
        gap: isMobile() ? space.xxs : space.md,
      }}
    >
      <Text style={{ width: isMobile() ? undefined : column.labelNarrow, fontSize: typeScale.sm, color: color.mutedForeground }}>
        {props.label}
      </Text>
      <Text
        style={{
          flex: isMobile() ? undefined : 1,
          minWidth: 0,
          fontSize: typeScale.sm,
          color: color.foreground,
          userSelect: "text",
        }}
      >
        {props.value}
      </Text>
    </View>
  );
}

function CoreMountCard() {
  const mounts = () => store.storageMounts();
  const core = () => (mounts() ? mountNamed(mounts()!.mounts, mounts()!.coreMount) : undefined);
  return (
    <Card testID="settings-storage-core">
      <CardHeader
        title="核心挂载"
        description="core 命名空间固定由 storage.core_mount 决定，不能在这里改绑；租户目录与租户文件只属于它。"
        headingTestID="settings-storage-core-heading"
        titleTestID="settings-storage-core-title"
        action={
          <If when={core() !== undefined} else={<View />}>
            <Badge
              testID="settings-storage-core-health"
              variant={storageHealthTone(core()!.health)}
              label={storageHealthLabel(core()!.health)}
              icon={core()!.health === "healthy" ? "check" : "alert"}
            />
          </If>
        }
      />
      <CardContent testID="settings-storage-core-content">
        <View style={{ gap: space.sm }}>
          <StatusRow label="名称" value={mounts()?.coreMount || "—"} testID="settings-storage-core-name" />
          <StatusRow label="引擎" value={core()?.engine || "—"} testID="settings-storage-core-engine" />
          <StatusRow
            label="位置（脱敏）"
            value={core()?.location || "—"}
            testID="settings-storage-core-location"
          />
          <StatusRow
            label="绑定版本"
            value={
              mounts() ? `${mounts()!.bindingsRevision}${store.storageRestartRequired() ? "（重启后生效）" : ""}` : "—"
            }
            testID="settings-storage-core-revision"
          />
          <If when={!!core()?.checkedAt} else={<View />}>
            <StatusRow label="最近检查" value={core()!.checkedAt ?? ""} />
          </If>
        </View>
      </CardContent>
    </Card>
  );
}

// ---- the engines ----------------------------------------------------------

/** One capability badge: on is a tinted badge, off is a quiet outline. The
 * label is always there, so colour is never the only channel. */
function CapabilityBadge(props: { label: string; on: boolean; testID?: string }) {
  return (
    <Badge
      testID={props.testID}
      variant={props.on ? "success" : "outline"}
      label={props.label}
      icon={props.on ? "check" : "minus"}
    />
  );
}

function EngineCard(props: { engine: StorageEngineView; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{
        flex: 1,
        minWidth: isMobile() ? undefined : column.valueWide,
        gap: space.sm,
        padding: space.lg,
        borderRadius: radius.lg, ...corners(),
        borderWidth: 1,
        borderColor: color.border,
        backgroundColor: color.muted,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Icon name="database" size={16} tint={color.mutedForeground} />
        <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {props.engine.displayName}
        </Text>
        <Badge
          variant={props.engine.builtIn ? "success" : "secondary"}
          label={props.engine.builtIn ? "内置" : "外部"}
        />
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {enginePlacement(props.engine)}
      </Text>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
        {engineCapabilityBadges(props.engine).map((row) => (
          <CapabilityBadge label={row.label} on={row.on} testID={`engine-capability-${props.engine.kind}-${row.label}`} />
        ))}
      </View>
      <If when={props.engine.settings.length > 0} else={<View />}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {`可配置项：${props.engine.settings.map((field) => field.key).join("、")}`}
        </Text>
      </If>
      <If when={!!props.engine.version} else={<View />}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`版本 ${props.engine.version}`}</Text>
      </If>
    </View>
  );
}

function EnginesCard() {
  const engines = () => store.storageEngines()?.engines ?? [];
  return (
    <Card testID="settings-storage-engines">
      <CardHeader
        title="存储引擎"
        description="能力位来自服务端的引擎描述：只列出这个二进制实际编译进来、且确实提供的引擎。"
        headingTestID="settings-storage-engines-heading"
        titleTestID="settings-storage-engines-title"
      />
      <CardContent testID="settings-storage-engines-content">
        <If
          when={engines().length > 0}
          else={
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              服务端没有报告任何引擎描述。
            </Text>
          }
        >
          <View style={{ flexDirection: isMobile() ? "column" : "row", flexWrap: "wrap", gap: space.md }}>
            {engines().map((engine) => (
              <EngineCard engine={engine} testID={`settings-storage-engine-${engine.kind}`} />
            ))}
          </View>
        </If>
      </CardContent>
    </Card>
  );
}

// ---- the mounts -----------------------------------------------------------

/** The health badge for a mount row. An unbound mount's non-healthy state is
 * degraded, not a readiness failure — the label says which. */
function MountHealthBadge(props: { mount: StorageMountView }) {
  const bound = () => props.mount.boundScopes.length > 0;
  const tone = () => (props.mount.health !== "healthy" && !bound() ? "warning" : storageHealthTone(props.mount.health));
  const label = () =>
    props.mount.health !== "healthy" && !bound()
      ? `${storageHealthLabel(props.mount.health)} · 未绑定`
      : storageHealthLabel(props.mount.health);
  return (
    <Badge
      testID={`mount-health-${props.mount.name}`}
      variant={tone()}
      label={label()}
      icon={props.mount.health === "healthy" ? "check" : "alert"}
    />
  );
}

/** One mount row. The probe is a *read* (stat / DSN parse / ping), so it is
 * offered in every access state; the page's write controls live in the
 * bindings matrix. */
function MountRow(props: { mount: StorageMountView }) {
  const probing = () => store.storageProbing().includes(props.mount.name);
  const probeError = () => store.storageProbeErrors()[props.mount.name];
  return (
    <View
      testID={`settings-storage-mount-${props.mount.name}`}
      style={{
        flexDirection: "column",
        gap: space.sm,
        padding: space.lg,
        borderRadius: radius.lg, ...corners(),
        borderWidth: 1,
        borderColor: color.border,
      }}
    >
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {props.mount.name}
        </Text>
        <Badge variant="secondary" label={props.mount.engine || "—"} />
        <If when={props.mount.core} else={<View />}>
          <Badge variant="info" label="core" icon="shield" testID={`mount-core-${props.mount.name}`} />
        </If>
        <MountHealthBadge mount={props.mount} />
        <View style={{ marginLeft: "auto", flexDirection: "row", gap: space.xs }}>
          <Button
            testID={`mount-probe-${props.mount.name}`}
            size="sm"
            variant="outline"
            icon="activity"
            label="测试连接"
            loading={probing()}
            disabled={probing()}
            accessibilityLabel={`测试连接 ${props.mount.name}`}
            onPress={() => void store.probeStorageMount(props.mount.name)}
            style={touchStyle()}
          />
        </View>
      </View>
      <Text
        testID={`mount-location-${props.mount.name}`}
        style={{ fontSize: typeScale.sm, color: color.mutedForeground, userSelect: "text" }}
      >
        {props.mount.location || "—"}
      </Text>
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.xs }}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>使用方：</Text>
        <If
          when={props.mount.boundScopes.length > 0}
          else={
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              未绑定（仍是已声明的 mount；不影响启动）
            </Text>
          }
        >
          {props.mount.boundScopes.map((scope) => (
            <Badge variant="outline" label={scope} testID={`mount-scope-${props.mount.name}-${scope}`} />
          ))}
        </If>
      </View>
      <If when={!!props.mount.detail} else={<View />}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{props.mount.detail ?? ""}</Text>
      </If>
      <If when={!!props.mount.checkedAt} else={<View />}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`最近检查：${props.mount.checkedAt ?? ""}`}</Text>
      </If>
      <If when={!!probeError()} else={<View />}>
        <Text
          role="alert"
          testID={`mount-probe-error-${props.mount.name}`}
          style={{
            fontSize: typeScale.sm,
            lineHeight: Math.round(typeScale.sm * lineHeight.normal),
            color: color.danger,
          }}
        >
          {probeError() ?? ""}
        </Text>
      </If>
    </View>
  );
}

function MountsCard() {
  const mounts = () => store.storageMounts()?.mounts ?? [];
  const unchecked = () => mountsNeedingProbe(mounts()).length;
  return (
    <Card testID="settings-storage-mounts">
      <CardHeader
        title="挂载"
        description="mount 是部署配置里的一个命名实例；名字唯一、引擎唯一，位置只显示脱敏投影（永远不返回 DSN 或密码）。"
        headingTestID="settings-storage-mounts-heading"
        titleTestID="settings-storage-mounts-title"
      />
      <CardContent testID="settings-storage-mounts-content">
        <View style={{ gap: space.md }}>
          <If when={unchecked() > 0} else={<View />}>
            <Text testID="settings-storage-unchecked" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {`${unchecked()} 个 mount 本轮还没有检查过健康状态；进入本页时会自动测试一次，也可以手动「测试连接」。`}
            </Text>
          </If>
          <If
            when={mounts().length > 0}
            else={
              <Empty testID="settings-storage-mounts-empty" accessibilityLabel="没有声明任何 mount">
                <EmptyMedia icon="database" tone="neutral" />
                <EmptyTitle label="没有可显示的 mount" />
                <EmptyDescription
                  label="core mount 由 storage.core_mount 固定，正常部署至少有一个。若这里为空，说明服务端没有报告挂载投影；先重新读取，仍为空时检查服务端配置。"
                />
                <EmptyContent>
                  <Button
                    variant="outline"
                    size="sm"
                    icon="refresh"
                    label="重新读取"
                    onPress={() => void store.refreshStorage()}
                    style={touchStyle()}
                  />
                </EmptyContent>
              </Empty>
            }
          >
            {mounts().map((mount) => (
              <MountRow mount={mount} />
            ))}
          </If>
        </View>
      </CardContent>
    </Card>
  );
}

// ---- the binding matrix ---------------------------------------------------

function bindingItems(mounts: StorageMountView[]): SelectItem[] {
  return bindingMountOptions(mounts).map((name) => {
    const mount = mountNamed(mounts, name);
    const suffix = mount?.core ? "（core）" : mount?.health === "unavailable" ? "（不可用）" : "";
    return { value: name, title: `${name}${suffix}` };
  });
}

function BindingRow(props: {
  scope: StorageScope;
  mount: string;
  locked: boolean;
  items: SelectItem[];
  disabled: boolean;
  onChange: (value: string) => void;
}) {
  return (
    <View
      testID={`settings-storage-binding-${props.scope}`}
      style={{
        flexDirection: isMobile() ? "column" : "row",
        alignItems: isMobile() ? "stretch" : "center",
        gap: space.md,
        paddingVertical: space.sm,
      }}
    >
      <Text
        style={{
          width: isMobile() ? undefined : column.prose,
          fontSize: typeScale.sm,
          fontWeight: weight.medium,
          color: color.foreground,
        }}
      >
        {storageScopeLabel(props.scope)}
      </Text>
      <View style={{ flex: 1, minWidth: 0 }}>
        <If when={props.locked} else={<View />}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Badge variant="secondary" label={props.mount || "—"} icon="lock" />
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              固定为 storage.core_mount，接口与 CLI 都拒绝改绑
            </Text>
          </View>
        </If>
        <If when={!props.locked} else={<View />}>
          <Select
            testID={`settings-storage-binding-${props.scope}-select`}
            accessibilityLabel={`${storageScopeLabel(props.scope)} 绑定的 mount`}
            items={props.items}
            value={props.mount}
            placeholder="选择 mount"
            size="field"
            height={fieldHeightProp()}
            disabled={props.disabled}
            onChange={(value) => {
              if (value) props.onChange(value);
            }}
          />
        </If>
      </View>
    </View>
  );
}

function BindingsCard(props: { writable: boolean; mounts: StorageMountView[] }) {
  const persisted = () => persistedDraft();
  const dirty = () => persisted() !== null && draftRequired();
  const save = () => {
    const request = buildWrite();
    if (!request) {
      store.flash({ tone: "info", text: "绑定没有变化，无需保存。" });
      return;
    }
    confirmingSave.set(true);
  };
  const buildWrite = (): StorageBindingsWriteRequest | null => {
    const base = persisted();
    if (!base) return null;
    const revision = store.storageBindings()?.revision ?? store.storageMounts()?.bindingsRevision ?? 0;
    return bindingWriteOf(draftOf(), base, revision);
  };
  const confirmSave = async () => {
    const request = buildWrite();
    confirmingSave.set(false);
    if (!request) return;
    await store.saveStorageBindings(request);
  };
  // The question names each change, so a reader confirms what they picked.
  const question = () => {
    const base = persisted();
    if (!base) return "";
    const parts: string[] = [];
    if (draftBoard() !== base.board) parts.push(`board：${base.board} → ${draftBoard()}`);
    if (draftSuperagent() !== base.superagent) parts.push(`superagent：${base.superagent} → ${draftSuperagent()}`);
    return parts.join("；");
  };
  const warning = () => {
    const base = persisted();
    if (!base) return null;
    return (
      rebindWarning("board", base.board, draftBoard()) ??
      rebindWarning("superagent", base.superagent, draftSuperagent())
    );
  };
  return (
    <Card testID="settings-storage-bindings">
      <CardHeader
        title="数据域绑定"
        description="core 固定不可改；board 与 superagent 默认跟随 core，可以改绑到任意已声明的 mount。写入按全局 revision 做 CAS，旧值会被 409 拒绝。"
      />
      <CardContent>
        <View style={{ gap: space.sm }}>
          <BindingRow
            scope="core"
            mount={store.storageMounts()?.coreMount ?? ""}
            locked
            items={[]}
            disabled
            onChange={() => {}}
          />
          <Separator />
          <BindingRow
            scope="board"
            mount={draftBoard()}
            locked={false}
            items={bindingItems(props.mounts)}
            disabled={!props.writable || store.storageSaving()}
            onChange={(value) => draftBoard.set(value)}
          />
          <BindingRow
            scope="superagent"
            mount={draftSuperagent()}
            locked={false}
            items={bindingItems(props.mounts)}
            disabled={!props.writable || store.storageSaving()}
            onChange={(value) => draftSuperagent.set(value)}
          />
          <Separator />
          <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm }}>
            <Button
              testID="settings-storage-save"
              label="保存绑定"
              icon="check"
              disabled={!props.writable || store.storageSaving() || !dirty()}
              loading={store.storageSaving()}
              onPress={save}
              style={touchStyle()}
            />
            <Button
              testID="settings-storage-revert"
              label="撤销修改"
              variant="outline"
              icon="refresh"
              disabled={!dirty() || store.storageSaving()}
              onPress={() => seedDraft(persisted())}
              style={touchStyle()}
            />
            <If when={dirty()} else={<View />}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>有未保存的绑定修改</Text>
            </If>
          </View>
          <If when={store.storageSaving()} else={<View />}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>正在保存绑定…</Text>
          </If>
          <If when={!!store.storageWriteFailure()} else={<View />}>
            <Text
              role="alert"
              testID="settings-storage-save-error"
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.danger,
              }}
            >
              {writeErrorText(store.storageWriteFailure()!)}
            </Text>
          </If>
        </View>
      </CardContent>
      <AlertDialog
        open={confirmingSave()}
        testID="settings-storage-save-confirm"
        title="确认改绑数据域？"
        description={`${question()}。${warning() ?? "改绑不会搬运数据：旧 mount 上的命名空间会保留，目标命名空间为空时从空开始。"}只有重启后生效。`}
        confirmLabel="保存并重启后生效"
        cancelLabel="取消"
        onConfirm={() => void confirmSave()}
        onCancel={() => confirmingSave.set(false)}
      />
    </Card>
  );
}

/** The write refusal in the reader's words. The 409 names the winner revision
 * (already re-read); a 400 keeps the server's own sentence (core is refused,
 * unknown mount, ...). */
function writeErrorText(failure: StorageFailure): string {
  if (failure.kind === "conflict") {
    return `绑定已被其他客户端更新（当前 revision ${store.storageBindings()?.revision ?? failure.revision ?? "未知"}）；已重新加载，请核对后再次保存。`;
  }
  if (failure.kind === "permission") {
    return "没有修改绑定的权限：这个接口只对部署超级管理员开放。";
  }
  if (failure.kind === "refused") {
    return `服务端拒绝了这次绑定：${failure.message}`;
  }
  return `${storageFailureTitle(failure, "write")}：${failure.message}`;
}

// ---- add a mount (a sample, never a write) --------------------------------

function AddMountCard() {
  const engines = () => store.storageEngines()?.engines ?? [];
  const kinds = (): SelectItem[] => {
    const available: StorageEngineKind[] = [];
    for (const kind of ["postgres", "sqlite"] as StorageEngineKind[]) {
      const engine = engineNamed(engines(), kind);
      if (engine) available.push(kind);
    }
    return available.map((kind) => ({ value: kind, title: engineNamed(engines(), kind)?.displayName ?? kind }));
  };
  const snippet = () => mountTomlSnippet(newMountName(), newMountEngine());
  const copy = async () => {
    try {
      await Clipboard.writeText(snippet());
      snippetCopy.set({ ok: true, text: "已复制到剪贴板" });
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      snippetCopy.set({ ok: false, text: `复制失败：${message}。片段仍在屏幕上，可手动选择复制。` });
    }
  };
  return (
    <Card testID="settings-storage-add-mount">
      <CardHeader
        title="新增 mount"
        description="mount 是部署配置，不是数据库里的行：这个页面不写任何配置文件，只给出 TOML 片段。改好文件后重启进程即可。"
      />
      <CardContent>
        <View style={{ gap: space.md }}>
          <View style={{ flexDirection: isMobile() ? "column" : "row", gap: space.md }}>
            <View style={{ flex: 1, minWidth: 0 }}>
              <Field label="mount 名" hint="^[a-z][a-z0-9-]{0,31}$，全局唯一。">
                <Input
                  testID="settings-storage-new-name"
                  accessibilityLabel="新 mount 名称"
                  value={newMountName()}
                  size="field"
                  height={fieldHeightProp()}
                  placeholder="team-pg"
                  onChange={(value) => newMountName.set(value)}
                />
              </Field>
            </View>
            <View style={{ flex: 1, minWidth: 0 }}>
              <Field label="引擎" hint="只列出这个二进制实际编译进来的引擎。">
                <Select
                  testID="settings-storage-new-engine"
                  accessibilityLabel="新 mount 引擎"
                  items={kinds()}
                  value={newMountEngine()}
                  size="field"
                  height={fieldHeightProp()}
                  disabled={kinds().length === 0}
                  onChange={(value) => {
                    if (value === "sqlite" || value === "postgres") newMountEngine.set(value);
                  }}
                />
              </Field>
            </View>
          </View>
          <View
            testID="settings-storage-toml"
            style={{
              gap: space.sm,
              padding: space.lg,
              borderRadius: radius.lg, ...corners(),
              borderWidth: 1,
              borderColor: color.border,
              backgroundColor: color.muted,
            }}
          >
            <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.sm }}>
              <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>
                keel.toml 片段
              </Text>
              <Button
                testID="settings-storage-copy-toml"
                size="sm"
                variant="outline"
                icon="copy"
                label="复制片段"
                onPress={() => void copy()}
                style={touchStyle()}
              />
            </View>
            <Text
              testID="settings-storage-toml-body"
              style={{
                fontFamily: font.mono,
                fontSize: typeScale.xs,
                lineHeight: Math.round(typeScale.xs * lineHeight.relaxed),
                color: color.foreground,
                userSelect: "text",
              }}
            >
              {snippet()}
            </Text>
            <If when={snippetCopy() !== null} else={<View />}>
              <Text
                testID="settings-storage-copy-note"
                style={{ fontSize: typeScale.xs, color: snippetCopy()?.ok ? color.mutedForeground : color.danger }}
              >
                {snippetCopy()?.text ?? ""}
              </Text>
            </If>
          </View>
          <View style={{ gap: space.xs }}>
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.mutedForeground,
              }}
            >
              片段只包含可追加的 [[storage.mounts]] 块，不含 [storage] core_mount（core 由部署配置固定，不在这里改）。
              规则：SQLite 与 PostgreSQL 的设置不能混用；[[storage.mounts]] 是数组，按分层配置整体替换；
              两个 mount 不能解析到同一个 (engine, location, schema)。完整字段与旧配置对照见文档。
            </Text>
            <Text testID="settings-storage-docs-hint" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {`参考：${STORAGE_DOCS_PATH}（部署配置、命名空间布局、绑定与恢复）。页面只读，不写配置文件。`}
            </Text>
          </View>
        </View>
      </CardContent>
    </Card>
  );
}

// ---- the faces ------------------------------------------------------------

/** The read-only matrix: the persisted rows, no controls (a GET 403 or a
 * deployment that reports no `storage.manage`). */
function ReadOnlyBindingsCard() {
  return (
    <Card testID="settings-storage-bindings-readonly">
      <CardHeader title="数据域绑定" description="只读：没有写入权限时这里不提供改绑控件。" />
      <CardContent>
        <View style={{ gap: space.xs }}>
          {(store.storageBindings()?.bindings ?? []).map((row) => (
            <View
              testID={`settings-storage-binding-row-${row.scope}`}
              style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}
            >
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {storageScopeLabel(row.scope)}
              </Text>
              <Badge variant="secondary" label={row.mount} />
            </View>
          ))}
        </View>
      </CardContent>
    </Card>
  );
}

function LoadingSkeleton() {
  return (
    <View style={{ flexDirection: "column", gap: space.lg }} testID="settings-storage-loading">
      <Skeleton lines={3} accessibilityLabel="正在读取存储拓扑" />
      <Skeleton lines={2} accessibilityLabel="正在读取存储引擎" />
      <Skeleton lines={4} accessibilityLabel="正在读取挂载与绑定" />
    </View>
  );
}

function ErrorBlock(props: { failure: StorageFailure }) {
  const retryable = () => storageFailureRetryable(props.failure);
  return (
    <Card testID="settings-storage-error">
      <CardContent>
        <Alert
          variant={props.failure.kind === "permission" || props.failure.kind === "not-wired" ? "default" : "destructive"}
          icon={props.failure.kind === "permission" ? "lock" : "alert"}
          title={storageFailureTitle(props.failure, "read")}
          description={props.failure.message}
          action={
            retryable() ? (
              <Button
                testID="settings-storage-retry"
                size="sm"
                variant="outline"
                icon="refresh"
                label="重试"
                loading={store.storageLoading()}
                disabled={store.storageLoading()}
                onPress={() => void store.refreshStorage()}
                style={touchStyle()}
              />
            ) : undefined
          }
        />
        <If when={props.failure.status !== null} else={<View />}>
          <Badge variant="secondary" label={`status: ${props.failure.status}`} style={{ marginTop: space.sm }} />
        </If>
      </CardContent>
    </Card>
  );
}

/** The read-only face: the caller may not write (a GET 403, or this deployment
 * reports no `storage.manage` for the UI). Reads still render where the server
 * answered them; every write control is disabled with this sentence. */
function ReadOnlyNotice(props: { reason: "permission" | "capability" }) {
  return (
    <Alert
      testID="settings-storage-read-only"
      icon="lock"
      title={
        props.reason === "permission"
          ? "只读：当前账号不是部署超级管理员"
          : "只读：这个部署没有开放存储写入"
      }
      description={
        props.reason === "permission"
          ? "存储拓扑只对部署超级管理员开放；你可以查看服务端允许的投影，但改绑需要超级管理员。"
          : "服务端的能力位没有开放 storage.manage，写入控件已禁用；读取仍按服务端返回的投影展示。"
      }
    />
  );
}

// ---- the section ----------------------------------------------------------

export function StorageSection() {
  // The section re-reads while open (fallback schedule + foreground return). The entry load
  // below is this page's own too, so mounting the section standalone (a
  // harness) loads once without the settings page; the page's load and this
  // one coalesce in `refreshStorage`.
  useStorageAutoRefresh();
  effect(() => {
    const timer = setTimeout(() => loadStorageSection(), 0);
    cleanup(() => clearTimeout(timer));
  });
  // Seed the draft when the matrix (or its revision) changes: a save's answer,
  // a 409's re-read and the entry read all land here. The last seed key is
  // module-level so an edit typed before the first answer is not thrown away
  // twice by the same document.
  effect(() => {
    const bindings = store.storageBindings();
    const key =
      bindings === null
        ? null
        : `${bindings.revision}|${bindings.bindings.map((row) => `${row.scope}=${row.mount}`).join(",")}`;
    if (key === null || key === lastSeedKey) return;
    lastSeedKey = key;
    seedDraft(persistedDraft());
  });

  const failure = () => store.storageFailure();
  /** Waiting for the first answer (including the entry load, which has not fired
   * yet): a skeleton, never a "not wired" claim about a read not yet made. */
  const loading = () =>
    !store.storageStarted() || (store.storageLoading() && store.storageMounts() === null);
  const permissionFailure = () => failure()?.kind === "permission";
  const wired = () => (store.storageMounts() !== null || store.storageEngines() !== null) && !permissionFailure();
  /** Writes need both halves: the deployment's bit and a read that was allowed.
   * A GET 403 is the per-caller truth and always wins over the deployment-wide
   * bit (see `storageAccess`). */
  const access = () => storageAccess(wired(), permissionFailure(), can("storage.manage"));
  const writable = () => storageIsWritable(access());
  const mounts = () => store.storageMounts()?.mounts ?? [];

  const narrow = () => windowSize().width <= 767;
  return (
    <View testID="settings-storage" style={{ flexDirection: "column", gap: space.xl }}>
      <Card testID="settings-storage-intro">
        <CardHeader
          title="存储"
          headingTestID="settings-storage-intro-heading"
          description="引擎 → 挂载 → 绑定：core 固定，board 与 superagent 可以改绑到其他已声明的 mount。这里的改绑只改变下次启动打开哪个命名空间，不搬运任何数据。"
          style={{ flexWrap: narrow() ? "wrap" : "nowrap" }}
          action={
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", flexBasis: narrow() ? "100%" : undefined, width: narrow() ? "100%" : undefined, alignSelf: narrow() ? "stretch" : undefined, minWidth: 0 }}>
              {/* Describe the stream state and fallback honestly; never imply
                  that periodic reads are live updates. */}
              <Badge
                testID="settings-storage-stream"
                variant={store.storageLive() ? "success" : "secondary"}
                label={
                  store.storageLive()
                    ? "实时"
                    : store.storageStreamState() === "reconnecting"
                      ? "重连中"
                      : !can("storage.events") || store.storageStreamOffline() === "unsupported"
                      ? "不支持实时 · 兜底读取"
                      : store.storageStreamOffline() === "failed" || store.storageStreamOffline() === "permission"
                        ? "兜底读取"
                        : "连接中"
                }
                icon={store.storageLive() ? "wifi" : "refresh"}
              />
              <Badge
                testID="settings-storage-mode"
                variant={writable() ? "success" : "secondary"}
                label={writable() ? "可写" : "只读"}
                icon={writable() ? "check" : "lock"}
              />
            </View>
          }
        />
      </Card>

      {/* One state at a time: `If` without an `else` renders nothing, and the
          column's gap then adds no phantom rows between the visible cards. */}
      <If when={loading()}>
        <LoadingSkeleton />
      </If>

      <If when={!loading() && !!failure()}>
        <ErrorBlock failure={failure()!} />
      </If>

      <If when={!loading() && !failure() && !wired()}>
        <ErrorBlock
          failure={{
            kind: "not-wired",
            status: null,
            message: "这个部署没有接入存储管理接口，页面没有可读的拓扑。",
          }}
        />
      </If>

      <If when={!loading() && permissionFailure()}>
        <ReadOnlyNotice reason="permission" />
      </If>

      <If when={!loading() && !failure() && wired() && !can("storage.manage")}>
        <ReadOnlyNotice reason="capability" />
      </If>

      <If when={!loading() && !failure() && wired()}>
        <View testID="settings-storage-body" style={{ flexDirection: "column", gap: space.xl }}>
          <If when={store.storageRestartRequired()}>
            <Alert
              testID="settings-storage-restart"
              icon="info"
              title="绑定已保存：重启后生效"
              description={STORAGE_RESTART_SENTENCE}
              action={
                <Button
                  testID="settings-storage-restart-dismiss"
                  size="sm"
                  variant="ghost"
                  label="知道了"
                  onPress={() => store.dismissStorageRestart()}
                  style={touchStyle()}
                />
              }
            />
          </If>

          <If when={mounts().length > 0}>
            <CoreMountCard />
          </If>

          <EnginesCard />
          <MountsCard />

          <If when={writable()} else={<ReadOnlyBindingsCard />}>
            <BindingsCard writable={writable()} mounts={mounts()} />
          </If>

          <AddMountCard />
        </View>
      </If>
    </View>
  );
}

/** The section's entry load lives in `storage-refresh.ts` (one function for the
 * page and a standalone mount), re-exported here so `settings.tsx` keeps one
 * import site. */
export { loadStorageSection } from "../data/storage-refresh";

/** Tests/evidence: re-seed the module-level draft after a scenario reset. */
export function resetStorageDraftsForTest(): void {
  lastSeedKey = null;
  draftBoard.set("");
  draftSuperagent.set("");
  newMountName.set("team-pg");
  newMountEngine.set("postgres");
  snippetCopy.set(null);
  confirmingSave.set(false);
}
