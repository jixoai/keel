// Table-driven tests for the settings domain Weight machines (issue #717,
// change keel-ui-composition). Pure: no components, no store, no IO.
import { expect, test } from "nsh/test";
import { PREVIEW_STATES } from "../../ui/solid-glass";
import { createWeightController, weightMetaMissingStates, foldWeight } from "../runtime";
import { domainWeights } from "./manifest";
import { machine as frameMachine, resolveFrameState, type FrameEvent } from "./frame.machine";
import { machine as gateMachine, resolveGateState, type GateEvent } from "./gate.machine";
import { machine as modelsMachine, resolveModelsState, type ModelsEvent, type ModelsFacts } from "./models.machine";
import { machine as formMachine, resolveProviderFormState, type ProviderFormEvent } from "./provider-form.machine";
import { machine as aboutMachine, resolveAboutState, type AboutEvent } from "./about.machine";
import { machine as updateMachine, resolveUpdateState, type UpdateEvent } from "./update.machine";
import { machine as secretsMachine, resolveSecretsState, type SecretsEvent } from "./secrets.machine";
import { machine as accountMachine, resolveAccountState, type AccountEvent } from "./account.machine";
import { machine as appearanceMachine, type AppearanceEvent } from "./appearance.machine";
import { machine as generalMachine, type GeneralEvent } from "./general.machine";
import { machine as shortcutsMachine } from "./shortcuts.machine";
import { machine as teamMachine, resolveTeamState, type TeamEvent } from "./team.machine";
import { machine as capabilitiesMachine, resolveCapabilitiesState, type CapabilitiesEvent } from "./capabilities.machine";
import { machine as devicesMachine, resolveDevicesState, type DevicesEvent } from "./devices.machine";
import { machine as storageMachine, resolveStorageState, type StorageEvent } from "./storage.machine";
import { machine as checkpointsMachine, resolveCheckpointsState, type CheckpointsEvent } from "./checkpoints.machine";
import { machine as skillsMachine, resolveSkillsState, type SkillsEvent } from "./skills.machine";
import { machine as pluginsMachine, resolvePluginsState, type PluginsEvent } from "./plugins.machine";
import type { WeightEffect, WeightMachine } from "../types";

const machines: Array<WeightMachine<string, never>> = [
  frameMachine as unknown as WeightMachine<string, never>,
  gateMachine as unknown as WeightMachine<string, never>,
  modelsMachine as unknown as WeightMachine<string, never>,
  formMachine as unknown as WeightMachine<string, never>,
  aboutMachine as unknown as WeightMachine<string, never>,
  updateMachine as unknown as WeightMachine<string, never>,
  secretsMachine as unknown as WeightMachine<string, never>,
  accountMachine as unknown as WeightMachine<string, never>,
  appearanceMachine as unknown as WeightMachine<string, never>,
  generalMachine as unknown as WeightMachine<string, never>,
  shortcutsMachine as unknown as WeightMachine<string, never>,
  teamMachine as unknown as WeightMachine<string, never>,
  capabilitiesMachine as unknown as WeightMachine<string, never>,
  devicesMachine as unknown as WeightMachine<string, never>,
  storageMachine as unknown as WeightMachine<string, never>,
  checkpointsMachine as unknown as WeightMachine<string, never>,
  skillsMachine as unknown as WeightMachine<string, never>,
  pluginsMachine as unknown as WeightMachine<string, never>,
];

test("settings machines: unique ids, non-empty states, initial in states, transitions total", () => {
  const ids = machines.map((machine) => machine.id);
  expect(new Set(ids).size).toBe(ids.length);
  for (const machine of machines) {
    expect(`${machine.id}:states=${machine.states.length > 0}`).toBe(`${machine.id}:states=true`);
    expect(`${machine.id}:initial=${machine.states.includes(machine.initial)}`).toBe(`${machine.id}:initial=true`);
    expect(`${machine.id}:unique=${new Set(machine.states).size === machine.states.length}`).toBe(`${machine.id}:unique=true`);
    for (const state of machine.states) {
      const step = machine.transition(state, { type: "unknown-event" } as never);
      expect(`${machine.id}:${state}:unknown=${step.error}`).toBe(`${machine.id}:${state}:unknown=unknown-event`);
      expect(machine.states.includes(step.state)).toBe(true);
    }
  }
});

test("settings meta: every WeightMeta maps every machine state to a PreviewStateId", () => {
  const byId = new Map(domainWeights.map((meta) => [meta.id, meta]));
  expect(domainWeights.length).toBe(machines.length);
  const machineById = new Map(machines.map((machine) => [machine.id, machine]));
  for (const meta of domainWeights) {
    expect(meta.domain).toBe("settings");
    expect(meta.title.trim().length > 0).toBe(true);
    expect(meta.machine.startsWith("./")).toBe(true);
    const machine = machineById.get(meta.id);
    expect(`${meta.id}:machine=${!!machine}`).toBe(`${meta.id}:machine=true`);
    if (!machine) continue;
    expect(weightMetaMissingStates(meta, machine as WeightMachine<string, unknown>)).toEqual([]);
    for (const state of machine.states) expect(Object.keys(meta.states)).toContain(state);
    for (const preview of Object.values(meta.states)) {
      expect((PREVIEW_STATES as readonly string[]).includes(preview)).toBe(true);
    }
  }
  for (const meta of domainWeights) expect(byId.get(meta.id)).toBeDefined();
});

test("frame machine: table — facts resolve docked/home/section/sheet-open and sheet effects", () => {
  const facts = (viewportWidth: number, hasSection: boolean, sheetOpen: boolean): FrameEvent => ({
    type: "facts",
    viewportWidth,
    hasSection,
    sheetOpen,
  });
  expect(resolveFrameState({ viewportWidth: 1280, hasSection: false, sheetOpen: false })).toBe("docked");
  expect(resolveFrameState({ viewportWidth: 1280, hasSection: true, sheetOpen: false })).toBe("section");
  expect(resolveFrameState({ viewportWidth: 1024, hasSection: false, sheetOpen: false })).toBe("home");
  expect(resolveFrameState({ viewportWidth: 1024, hasSection: true, sheetOpen: false })).toBe("section");
  expect(resolveFrameState({ viewportWidth: 1024, hasSection: true, sheetOpen: true })).toBe("sheet-open");

  const rows: Array<[typeof frameMachine.initial, FrameEvent | string, string, string | undefined]> = [
    ["home", facts(1280, false, false), "docked", undefined],
    ["docked", facts(1280, true, false), "section", undefined],
    ["section", facts(1024, true, false), "section", undefined],
    ["section", { type: "sheet/open" }, "sheet-open", undefined],
    ["sheet-open", { type: "sheet/close" }, "section", undefined],
    ["sheet-open", { type: "sheet/open" }, "sheet-open", "already-open"],
    ["home", { type: "sheet/close" }, "home", "not-open"],
    ["section", { type: "home/select" }, "home", undefined],
    ["home", { type: "section/select" }, "section", undefined],
    ["sheet-open", { type: "section/select" }, "section", undefined],
  ];
  for (const [state, event, next, error] of rows) {
    const step = frameMachine.transition(state, event as FrameEvent);
    expect(step.state).toBe(next);
    if (error === undefined) expect(step.error).toBeUndefined();
    else expect(step.error).toBe(error);
  }
  const open = frameMachine.transition("section", { type: "sheet/open" });
  expect(open.effects?.[0]?.type).toBe("open-sheet");
  const close = frameMachine.transition("sheet-open", { type: "sheet/close" });
  expect(close.effects?.[0]?.type).toBe("close-sheet");
});

test("gate machine: table — pending permission is loading, denied is permission, allowed is ready", () => {
  expect(resolveGateState({ hasPermissionKey: false, permissionsLoaded: false, allowed: false })).toBe("ready");
  expect(resolveGateState({ hasPermissionKey: true, permissionsLoaded: false, allowed: false })).toBe("loading");
  expect(resolveGateState({ hasPermissionKey: true, permissionsLoaded: true, allowed: false })).toBe("permission");
  expect(resolveGateState({ hasPermissionKey: true, permissionsLoaded: true, allowed: true })).toBe("ready");
  for (const [state, next, error] of [
    ["loading", "loading", "not-denied"],
    ["permission", "loading", undefined],
    ["ready", "ready", "not-denied"],
  ] as const) {
    const step = gateMachine.transition(state, { type: "retry" });
    expect(step.state).toBe(next);
    if (error === undefined) expect(step.error).toBeUndefined();
    else expect(step.error).toBe(error);
  }
  const reload = gateMachine.transition("permission", { type: "retry" });
  expect(reload.effects?.[0]?.type).toBe("reload-gate");
});

test("models machine: facts precedence and transition table incl. rejected/denied paths", () => {
  const base: ModelsFacts = {
    denied: false,
    loaded: false,
    loading: true,
    loadError: false,
    providerCount: 0,
    dialogOpen: false,
    dirty: false,
    saving: false,
    validationError: false,
    saveError: false,
  };
  const rows: Array<[Partial<ModelsFacts>, string]> = [
    [{ denied: true, loaded: true }, "permission"],
    [{ loaded: false, loading: true }, "loading"],
    [{ loaded: false, loading: false, loadError: true }, "error"],
    [{ loaded: true, providerCount: 0 }, "empty"],
    [{ loaded: true, providerCount: 2 }, "saved"],
    [{ loaded: true, providerCount: 2, dialogOpen: true }, "provider-editing"],
    [{ loaded: true, providerCount: 2, dirty: true }, "dirty"],
    [{ loaded: true, providerCount: 2, saving: true }, "saving"],
    [{ loaded: true, providerCount: 2, validationError: true }, "validation-error"],
    [{ loaded: true, providerCount: 2, saveError: true }, "error"],
  ];
  for (const [patch, expected] of rows) {
    expect(`${JSON.stringify(patch)}=${resolveModelsState({ ...base, ...patch })}`).toBe(
      `${JSON.stringify(patch)}=${expected}`,
    );
  }
  const events: Array<[typeof modelsMachine.initial, ModelsEvent, string, string | undefined, string | undefined]> = [
    ["loading", { type: "load/ready" }, "saved", undefined, undefined],
    ["loading", { type: "load/empty" }, "empty", undefined, undefined],
    ["loading", { type: "load/error" }, "error", undefined, undefined],
    ["loading", { type: "edit/open" }, "loading", undefined, "not-ready"],
    ["permission", { type: "edit/open" }, "permission", undefined, "permission-denied"],
    ["error", { type: "retry" }, "loading", "reload-panel", undefined],
    ["saved", { type: "edit/open" }, "provider-editing", "open-editor", undefined],
    ["saved", { type: "save/start" }, "saved", undefined, "no-changes"],
    ["saved", { type: "draft/change" }, "dirty", undefined, undefined],
    ["provider-editing", { type: "draft/change" }, "dirty", undefined, undefined],
    ["dirty", { type: "save/start" }, "saving", "save-document", undefined],
    ["saving", { type: "draft/change" }, "saving", undefined, "busy"],
    ["saving", { type: "edit/open" }, "saving", undefined, "busy"],
    ["saving", { type: "save/succeeded" }, "saved", "dismiss-saved", undefined],
    ["saving", { type: "save/rejected" }, "validation-error", undefined, undefined],
    ["saving", { type: "save/failed" }, "error", undefined, undefined],
    ["validation-error", { type: "save/start" }, "saving", "save-document", undefined],
    ["validation-error", { type: "edit/close" }, "saved", "close-editor", undefined],
    ["provider-editing", { type: "edit/close" }, "saved", "close-editor", undefined],
    ["saved", { type: "edit/close" }, "saved", undefined, "not-editing"],
    ["permission", { type: "permission/allow" }, "loading", "reload-panel", undefined],
    ["saved", { type: "permission/allow" }, "saved", undefined, "not-denied"],
    ["loading", { type: "retry" }, "loading", undefined, "not-error"],
  ];
  for (const [state, event, next, effect, error] of events) {
    const step = modelsMachine.transition(state, event);
    expect(step.state).toBe(next);
    expect(step.effects?.[0]?.type).toBe(effect);
    if (error === undefined) expect(step.error).toBeUndefined();
    else expect(step.error).toBe(error);
  }
  // Every state is reachable from initial via the declared events.
  const reachable = new Set<string>([modelsMachine.initial]);
  const walk = (state: string) => {
    for (const event of [
      { type: "load/ready" },
      { type: "load/empty" },
      { type: "load/error" },
      { type: "permission/deny" },
      { type: "permission/allow" },
      { type: "edit/open" },
      { type: "edit/close" },
      { type: "draft/change" },
      { type: "save/start" },
      { type: "save/succeeded" },
      { type: "save/rejected" },
      { type: "save/failed" },
      { type: "retry" },
    ] as ModelsEvent[]) {
      const next = modelsMachine.transition(state as typeof modelsMachine.initial, event).state;
      if (!reachable.has(next)) {
        reachable.add(next);
        walk(next);
      }
    }
  };
  walk(modelsMachine.initial);
  // loading, saved, empty, error, permission, provider-editing, dirty, saving, validation-error
  for (const state of modelsMachine.states) expect(`${state}=${reachable.has(state)}`).toBe(`${state}=true`);
});

test("provider-form machine: table — open/edit/save/validate/delete lifecycle", () => {
  const base = { open: false, saving: false, editingError: false, saveError: false, confirmingDelete: false };
  expect(resolveProviderFormState(base)).toBe("closed");
  expect(resolveProviderFormState({ ...base, open: true })).toBe("editing");
  expect(resolveProviderFormState({ ...base, open: true, editingError: true })).toBe("validation-error");
  expect(resolveProviderFormState({ ...base, open: true, saving: true })).toBe("saving");
  expect(resolveProviderFormState({ ...base, open: true, confirmingDelete: true })).toBe("delete-confirm");
  expect(resolveProviderFormState({ ...base, saveError: true })).toBe("error");
  const events: Array<[typeof formMachine.initial, ProviderFormEvent, string, string | undefined, string | undefined]> = [
    ["closed", { type: "open" }, "editing", "open-form", undefined],
    ["editing", { type: "open" }, "editing", undefined, "already-open"],
    ["editing", { type: "close" }, "closed", "close-form", undefined],
    ["closed", { type: "close" }, "closed", undefined, "already-closed"],
    ["editing", { type: "validate/failed" }, "validation-error", undefined, undefined],
    ["validation-error", { type: "validate/ok" }, "editing", undefined, undefined],
    ["editing", { type: "validate/ok" }, "editing", undefined, "not-invalid"],
    ["editing", { type: "save/start" }, "saving", "save-provider", undefined],
    ["validation-error", { type: "save/start" }, "validation-error", undefined, "invalid"],
    ["saving", { type: "close" }, "saving", undefined, "busy"],
    ["saving", { type: "save/succeeded" }, "closed", "close-form", undefined],
    ["saving", { type: "save/rejected" }, "validation-error", undefined, undefined],
    ["saving", { type: "save/failed" }, "error", undefined, undefined],
    ["error", { type: "save/start" }, "saving", "save-provider", undefined],
    ["editing", { type: "delete/request" }, "delete-confirm", undefined, undefined],
    ["delete-confirm", { type: "delete/cancel" }, "editing", undefined, undefined],
    ["delete-confirm", { type: "delete/confirm" }, "closed", "delete-provider", undefined],
    ["closed", { type: "delete/confirm" }, "closed", undefined, "not-confirming"],
    ["editing", { type: "reset" }, "closed", "clear-draft", undefined],
  ];
  for (const [state, event, next, effect, error] of events) {
    const step = formMachine.transition(state, event);
    expect(step.state).toBe(next);
    expect(step.effects?.[0]?.type).toBe(effect);
    if (error === undefined) expect(step.error).toBeUndefined();
    else expect(step.error).toBe(error);
  }
});

test("about machine: facts resolve build/online/host states", () => {
  const rows: Array<[Parameters<typeof resolveAboutState>[0], string]> = [
    [{ loaded: true, hostAvailable: true, hostError: true, online: true, nshVersionPresent: true }, "error"],
    [{ loaded: false, hostAvailable: true, hostError: false, online: undefined, nshVersionPresent: true }, "loading"],
    [{ loaded: false, hostAvailable: false, hostError: false, online: undefined, nshVersionPresent: true }, "no-host"],
    [{ loaded: false, hostAvailable: false, hostError: false, online: undefined, nshVersionPresent: false }, "build-missing"],
    [{ loaded: true, hostAvailable: false, hostError: false, online: undefined, nshVersionPresent: true }, "no-host"],
    [{ loaded: true, hostAvailable: true, hostError: false, online: true, nshVersionPresent: true }, "online"],
    [{ loaded: true, hostAvailable: true, hostError: false, online: false, nshVersionPresent: true }, "offline"],
    [{ loaded: true, hostAvailable: true, hostError: false, online: undefined, nshVersionPresent: true }, "unknown-online"],
    [{ loaded: true, hostAvailable: true, hostError: false, online: true, nshVersionPresent: false }, "build-missing"],
  ];
  for (const [facts, expected] of rows) expect(resolveAboutState(facts)).toBe(expected);
  const load = aboutMachine.transition("loading", { type: "load" } as AboutEvent);
  expect(load.state).toBe("loading");
  expect(load.effects?.[0]?.type).toBe("reload-about");
  const retry = aboutMachine.transition("error", { type: "retry" } as AboutEvent);
  expect(retry.state).toBe("loading");
  expect(retry.effects?.[0]?.type).toBe("reload-about");
  expect(aboutMachine.transition("online", { type: "retry" } as AboutEvent).error).toBe("not-error");
  const step = aboutMachine.transition("error", { type: "facts", facts: rows[5][0] } as AboutEvent);
  expect(step.state).toBe("online");
});

test("update machine: wire state mapping and check/install/save effects", () => {
  const facts = (wireState: string, canRead = true, busy = false, error: string | null = null, updateAvailable = false) => ({
    canRead,
    wireState,
    busy,
    error,
    updateAvailable,
  });
  const rows: Array<[ReturnType<typeof facts>, string]> = [
    [facts("idle", false), "permission"],
    [facts("idle", true, true), "checking"],
    [facts("idle", true, false, "boom"), "error"],
    [facts("idle"), "idle"],
    [facts("checking"), "checking"],
    [facts("available", true, false, null, true), "available"],
    [facts("available", true, false, null, false), "up-to-date"],
    [facts("up-to-date"), "up-to-date"],
    [facts("downloading"), "downloading"],
    [facts("verifying"), "downloading"],
    [facts("installing"), "downloading"],
    [facts("restart-required"), "restart-required"],
    [facts("error"), "error"],
  ];
  for (const [f, expected] of rows) expect(resolveUpdateState(f)).toBe(expected);
  const events: Array<[typeof updateMachine.initial, UpdateEvent, string, string | undefined, string | undefined]> = [
    ["idle", { type: "load" }, "idle", "load-update", undefined],
    ["permission", { type: "load" }, "permission", undefined, "permission-denied"],
    ["idle", { type: "check" }, "checking", "check-update", undefined],
    ["checking", { type: "check" }, "checking", undefined, "busy"],
    ["downloading", { type: "install" }, "downloading", undefined, "busy"],
    ["available", { type: "install" }, "downloading", "apply-update", undefined],
    ["restart-required", { type: "install" }, "downloading", "apply-update", undefined],
    ["idle", { type: "install" }, "idle", undefined, "not-available"],
    ["permission", { type: "check" }, "permission", undefined, "permission-denied"],
    ["idle", { type: "save-mirror" }, "idle", "save-settings", undefined],
    ["error", { type: "dismiss-error" }, "idle", undefined, undefined],
    ["idle", { type: "dismiss-error" }, "idle", undefined, "not-error"],
  ];
  for (const [state, event, next, effect, error] of events) {
    const step = updateMachine.transition(state, event);
    expect(step.state).toBe(next);
    expect(step.effects?.[0]?.type).toBe(effect);
    if (error === undefined) expect(step.error).toBeUndefined();
    else expect(step.error).toBe(error);
  }
});

test("secrets machine: read faces and write/delete lifecycle", () => {
  const base = {
    available: true,
    loading: false,
    error: false,
    count: 0,
    busy: false,
    actionError: false,
    confirming: false,
    dirty: false,
  };
  const rows: Array<[Partial<typeof base>, string]> = [
    [{ available: false, count: 1 }, "unavailable"],
    [{ busy: true }, "saving"],
    [{ actionError: true }, "save-error"],
    [{ error: true }, "error"],
    [{ loading: true }, "loading"],
    [{ confirming: true, count: 1 }, "delete-confirm"],
    [{ dirty: true }, "editing"],
    [{}, "empty"],
    [{ count: 2 }, "listing"],
  ];
  for (const [patch, expected] of rows) expect(resolveSecretsState({ ...base, ...patch })).toBe(expected);
  const events: Array<[typeof secretsMachine.initial, SecretsEvent, string, string | undefined, string | undefined]> = [
    ["loading", { type: "draft/change" }, "loading", undefined, "not-ready"],
    ["unavailable", { type: "submit" }, "unavailable", undefined, "unavailable"],
    ["empty", { type: "draft/change" }, "editing", undefined, undefined],
    ["editing", { type: "submit" }, "saving", "save-secret", undefined],
    ["save-error", { type: "submit" }, "saving", "save-secret", undefined],
    ["saving", { type: "submit" }, "saving", undefined, "busy"],
    ["saving", { type: "save/succeeded" }, "listing", "clear-draft", undefined],
    ["saving", { type: "save/failed" }, "save-error", undefined, undefined],
    ["listing", { type: "delete/request", name: "s2api" }, "delete-confirm", "remember-delete", undefined],
    ["editing", { type: "delete/request" }, "delete-confirm", "remember-delete", undefined],
    ["delete-confirm", { type: "delete/cancel" }, "listing", "forget-delete", undefined],
    ["delete-confirm", { type: "delete/confirm" }, "saving", "delete-secret", undefined],
    ["loading", { type: "load" }, "loading", "load-secrets", undefined],
    ["listing", { type: "delete/cancel" }, "listing", undefined, "not-confirming"],
    ["error", { type: "retry" }, "loading", "load-secrets", undefined],
    ["empty", { type: "retry" }, "empty", undefined, "not-error"],
    ["editing", { type: "draft/clear" }, "editing", "clear-draft", undefined],
  ];
  for (const [state, event, next, effect, error] of events) {
    const step = secretsMachine.transition(state, event);
    expect(step.state).toBe(next);
    expect(step.effects?.[0]?.type).toBe(effect);
    if (error === undefined) expect(step.error).toBeUndefined();
    else expect(step.error).toBe(error);
  }
});

test("simple settings machines: facts derivation and retry effects", () => {
  expect(resolveAccountState({ identityKnown: false, localAdmin: false, logoutPending: false })).toBe("loading");
  expect(resolveAccountState({ identityKnown: true, localAdmin: false, logoutPending: false })).toBe("signed-in");
  expect(resolveAccountState({ identityKnown: true, localAdmin: true, logoutPending: false })).toBe("local-admin");
  expect(resolveAccountState({ identityKnown: true, localAdmin: true, logoutPending: true })).toBe("logout-pending");
  expect(accountMachine.transition("signed-in", { type: "retry" } as AccountEvent).error).toBe("not-loading");
  expect(accountMachine.transition("loading", { type: "retry" } as AccountEvent).effects?.[0]?.type).toBe("reload-account");

  expect(appearanceMachine.transition("dark", { type: "select", preference: "light" } as AppearanceEvent).effects?.[0]?.type).toBe("apply-appearance");
  expect(appearanceMachine.transition("dark", { type: "select", preference: "dark" } as AppearanceEvent).effects).toBeUndefined();
  expect(generalMachine.transition("on", { type: "toggle", enabled: false } as GeneralEvent).state).toBe("off");
  expect(generalMachine.transition("on", { type: "toggle", enabled: true } as GeneralEvent).effects).toBeUndefined();
  expect(shortcutsMachine.states).toEqual(["readonly"]);
  expect(shortcutsMachine.transition("readonly", { type: "noop" }).state).toBe("readonly");

  expect(resolveTeamState({ permissionsLoaded: false, anyDoor: true, pending: false, failure: false })).toBe("loading");
  expect(resolveTeamState({ permissionsLoaded: true, anyDoor: true, pending: true, failure: false })).toBe("loading");
  expect(resolveTeamState({ permissionsLoaded: true, anyDoor: false, pending: false, failure: false })).toBe("permission");
  expect(resolveTeamState({ permissionsLoaded: true, anyDoor: true, pending: false, failure: true })).toBe("error");
  expect(resolveTeamState({ permissionsLoaded: true, anyDoor: true, pending: false, failure: false })).toBe("success");
  const teamRetry = teamMachine.transition("loading", { type: "retry" } as TeamEvent);
  expect(teamRetry.state).toBe("loading");
  expect(teamRetry.effects?.[0]?.type).toBe("reload-team");

  expect(resolveCapabilitiesState({ loading: true, notice: null })).toBe("loading");
  expect(resolveCapabilitiesState({ loading: true, notice: "auth" })).toBe("auth");
  expect(resolveCapabilitiesState({ loading: false, notice: "unsupported" })).toBe("unsupported");
  expect(resolveCapabilitiesState({ loading: false, notice: "unreachable" })).toBe("unreachable");
  expect(resolveCapabilitiesState({ loading: false, notice: null })).toBe("ready");
  expect(capabilitiesMachine.transition("ready", { type: "retry" } as CapabilitiesEvent).effects?.[0]?.type).toBe("reload-capabilities");

  expect(resolveDevicesState({ loading: true, notice: null, deviceCount: 0 })).toBe("loading");
  expect(resolveDevicesState({ loading: false, notice: "permission", deviceCount: 0 })).toBe("permission");
  expect(resolveDevicesState({ loading: false, notice: "error", deviceCount: 0 })).toBe("error");
  expect(resolveDevicesState({ loading: false, notice: null, deviceCount: 0 })).toBe("empty");
  expect(resolveDevicesState({ loading: false, notice: null, deviceCount: 2 })).toBe("ready");
  expect(devicesMachine.transition("loading", { type: "retry" } as DevicesEvent).effects?.[0]?.type).toBe("reload-devices");

  expect(resolveStorageState({ started: false, loading: false, mountsLoaded: false, failureKind: null, writable: false })).toBe("loading");
  expect(resolveStorageState({ started: true, loading: false, mountsLoaded: false, failureKind: "not-wired", writable: false })).toBe("not-wired");
  expect(resolveStorageState({ started: true, loading: false, mountsLoaded: true, failureKind: "permission", writable: false })).toBe("permission");
  expect(resolveStorageState({ started: true, loading: false, mountsLoaded: true, failureKind: "network", writable: false })).toBe("error");
  expect(resolveStorageState({ started: true, loading: false, mountsLoaded: true, failureKind: null, writable: false })).toBe("readonly");
  expect(resolveStorageState({ started: true, loading: false, mountsLoaded: true, failureKind: null, writable: true })).toBe("ready");
  expect(storageMachine.transition("loading", { type: "retry" } as StorageEvent).effects?.[0]?.type).toBe("reload-storage");

  expect(resolveCheckpointsState({ canRead: false, canWrite: false, sessionCount: 0, loading: false, error: false, viewLoaded: false, saving: false })).toBe("permission-read");
  expect(resolveCheckpointsState({ canRead: true, canWrite: true, sessionCount: 0, loading: false, error: false, viewLoaded: false, saving: false })).toBe("empty");
  expect(resolveCheckpointsState({ canRead: true, canWrite: true, sessionCount: 1, loading: true, error: false, viewLoaded: false, saving: false })).toBe("loading");
  expect(resolveCheckpointsState({ canRead: true, canWrite: true, sessionCount: 1, loading: false, error: true, viewLoaded: false, saving: false })).toBe("error");
  expect(resolveCheckpointsState({ canRead: true, canWrite: false, sessionCount: 1, loading: false, error: false, viewLoaded: true, saving: false })).toBe("permission-write");
  expect(resolveCheckpointsState({ canRead: true, canWrite: true, sessionCount: 1, loading: false, error: false, viewLoaded: true, saving: true })).toBe("saving");
  expect(resolveCheckpointsState({ canRead: true, canWrite: true, sessionCount: 1, loading: false, error: false, viewLoaded: true, saving: false })).toBe("ready");
  expect(checkpointsMachine.transition("loading", { type: "retry" } as CheckpointsEvent).effects?.[0]?.type).toBe("reload-checkpoints");

  expect(resolveSkillsState({ loading: true, error: false, loaded: false, skillCount: 0, actionError: false })).toBe("loading");
  expect(resolveSkillsState({ loading: false, error: true, loaded: false, skillCount: 0, actionError: false })).toBe("error");
  expect(resolveSkillsState({ loading: false, error: false, loaded: true, skillCount: 0, actionError: false })).toBe("empty");
  expect(resolveSkillsState({ loading: false, error: false, loaded: true, skillCount: 2, actionError: true })).toBe("action-error");
  expect(resolveSkillsState({ loading: false, error: false, loaded: true, skillCount: 2, actionError: false })).toBe("ready");
  expect(skillsMachine.transition("loading", { type: "retry" } as SkillsEvent).effects?.[0]?.type).toBe("reload-skills");

  expect(resolvePluginsState({ loading: true, error: false, pluginCount: 0 })).toBe("loading");
  expect(resolvePluginsState({ loading: false, error: true, pluginCount: 0 })).toBe("error");
  expect(resolvePluginsState({ loading: false, error: false, pluginCount: 0 })).toBe("empty");
  expect(resolvePluginsState({ loading: false, error: false, pluginCount: 1 })).toBe("ready");
  expect(pluginsMachine.transition("loading", { type: "retry" } as PluginsEvent).effects?.[0]?.type).toBe("reload-plugins");
});

test("runtime: createWeightController dispatches, exposes last error and forwards effects to the port", () => {
  const seen: WeightEffect[] = [];
  const controller = createWeightController(gateMachine, {
    "reload-gate": (effect) => seen.push(effect),
  });
  expect(controller.state()).toBe("loading");
  expect(controller.dispatch({ type: "retry" } as GateEvent).error).toBe("not-denied");
  expect(controller.error()).toBe("not-denied");
  const step = controller.dispatch({ type: "facts", facts: { hasPermissionKey: true, permissionsLoaded: true, allowed: false } } as GateEvent);
  expect(step.state).toBe("permission");
  expect(controller.state()).toBe("permission");
  controller.dispatch({ type: "retry" } as GateEvent);
  expect(controller.state()).toBe("loading");
  expect(seen.map((effect) => effect.type)).toEqual(["reload-gate"]);
});

test("runtime: foldWeight records rejected steps deterministically", () => {
  const folded = foldWeight(
    modelsMachine,
    [
      { type: "load/ready" },
      { type: "edit/open" },
      { type: "save/start" },
      { type: "save/succeeded" },
    ] as ModelsEvent[],
  );
  expect(folded.state).toBe("saved");
  expect(folded.rejected.length).toBe(0);
  const rejected = foldWeight(modelsMachine, [
    { type: "load/ready" },
    { type: "edit/open" },
    { type: "edit/open" },
  ] as ModelsEvent[]);
  expect(rejected.state).toBe("provider-editing");
  expect(rejected.rejected[0].error).toBe("editor-open");
});
