// The settings page (issues #145/#161; originally change keel-harness-shell).
//
// The page is the frame's content: `SettingsFrame` owns the two-level tree
// (`settings-nav-tree.tsx`; docked at ≥1280, inline home / left drawer below),
// the breadcrumb band and one scrolling reading column at every width; this
// file owns one section body.
//
// The sections, grouped:
//   · 账号与安全  当前账号 (the signed-in identity and session action) · 密钥
//                (names and times; values are write-only).
//   · 模型与 Provider  模型接入: the effective document, its resolved
//                providers/models, the default selection, each provider's
//                template / endpoint / credential reference / custom logo,
//                and the raw document behind one collapsed「高级」disclosure.
//   · 技能与插件  技能 (已安装 / 可添加) · 插件 (the assembled extension
//                surface and its diagnostics).
//   · 团队与权限  身份/记录/员工/团队的入口与「待我处理」队列.
//   · 外观与动画  外观 (scheme + language) · 通用 (the reading preference) ·
//                快捷键.
//   · 部署与诊断  存储 · 检查点 · 设备 · 能力 (read-only deployment probes) ·
//                关于 (version/build/update).
//
// 「能力」 is deliberately NOT a first-level destination: it is the read-only
// diagnostics page under 部署与诊断, gated by `model.read`, because it answers
// a deployment operator's question, not a daily setting.
//
// The open section is the URL's fact (`/settings/<section>`); `/settings` is
// the home. The module-level `settingsSection` signal is the device's
// remembered choice, and `store.settingsLandingSection` keeps the workspace
// entry's old landing behavior (the last section, 模型接入 by default).
//
// Every moved page draws the same five states: loading (the page-level
// permission probe or the section's own skeleton), empty and error (the
// section's data face), permission (`SettingsSectionGate`, naming the missing
// key) and success (the section). The gate is the one place a section declares
// its permission key (`settings-nav.ts`), so a page cannot invent a second
// vocabulary.
//
// NSH components run once: every reactive read sits inside JSX, an `<If>` or a
// function the JSX calls; nothing is copied into a local at the top of a
// component.
import type { JSX, Signal } from "nsh";
import { cleanup, colorScheme, effect, host, openUrl, Picker, platform, signal, Storage, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { applyLocale, localePreference, tCount, type LocalePreference } from "../ui/locale";
import type {
  DeploymentCapabilitiesApi,
  ProbeModelView,
  MediaCapabilitiesView,
  MediaCapabilityStatus,
  MediaCapabilityView,
  ModelCatalogFacts,
  ModelCatalogLookupResult,
  ModelView,
  PluginStatusView,
  RealtimeStatusView,
  SecretMeta,
  SettingsIssue,
  TriggerStatusView,
} from "../data/contract";
import { KeelApiError, KeelHttp, errorMessageOf, type FetchLike } from "../data/http";
import { uploadIconBlob } from "../data/blob-image";
import {
  PROVIDER_LOGO_MAX_BYTES,
  providerLogoFileIdOf,
  providerLogoPickError,
  withProviderLogo,
} from "../data/provider-logo";
import { providerLogoMatchOf, providerLogoPickerEntries, type ProviderLogoMatch } from "../data/provider-logo-match";
import {
  providerLogoRasterAvailable,
  renderProviderLogoBlob,
  type ProviderLogoSource,
} from "../data/provider-logo-raster";
import {
  buildLabel,
  bundleVersion,
  injectedNshVersion,
  injectedVersion,
  versionLabel,
} from "../data/build-info";
import { apiBase } from "../data/native-origin";
import {
  INPUT_MODALITIES,
  OUTPUT_MODALITIES,
  MODEL_FAMILIES,
  PRICING_CURRENCIES,
  REASONING_LEVELS,
  applyModelMetadata,
  editorSeed,
  formatPrice,
  formatTokens,
  isFree,
  mergeLiveModels,
  metadataEditPatch,
  metadataOf,
  modelFactsLines,
  modelFactsOf,
  normalizeReasoningLevels,
  priceSummary,
  providerCredentialSecretName,
  resolvedModelOf,
  secretPreviewLabel,
  windowSummary,
  type ModelFacts,
  type ModelMetadata,
} from "../data/model-catalog";
import {
  CAPABILITY_REASONING_LEVELS,
  applyCapabilityEdits,
  capabilityDraftSummary,
  draftOfProbeRow,
  probeCapabilitySummary,
  probeModelLabel,
  probeModelMatchesQuery,
  probeRowOf,
  probeSourceHint,
  probeSourceLabel,
  resolveProbeReference,
  type ProbeCapabilityDraft,
} from "../data/probe-capabilities";
import {
  catalogCapabilityFromMatch,
  catalogMatchIsReference,
  catalogMatchedByLabel,
  catalogMetadataFromMatch,
  catalogRuleConfig,
} from "../data/model-catalog-lookup";
import { store } from "../data/store";
import { botAccess } from "../data/bots";
import type { AccessFailure } from "../data/identity-access";
import { can, canAny, permissionHint, permissionsLoaded } from "../data/permissions";
import {
  PRESET_GROUPS,
  defaultRegionOf,
  endpointConflict,
  endpointHost,
  isProviderIdValid,
  parseProviderImport,
  presetById,
  presetKeysUrl,
  presetModelsOf,
  presetWebsite,
  regionOf,
  searchPresets,
  uniqueProviderId,
  type ImportedProviderRow,
  type PresetApiType,
  type ProviderPreset,
  type ProviderPresetRegion,
} from "../data/provider-presets";
import {
  PROVIDER_IMPORT_FILE_FILTERS,
  PROVIDER_IMPORT_MAX_BYTES,
  providerImportPickFailure,
  readProviderImportFile,
  type ProviderImportPickedFile,
} from "../data/provider-import-file";
import { issueCopy, modelAvailability, providerAvailability } from "../data/model-availability";
import {
  displayNameOf,
  formatTime,
  pluginStateLabel,
  providerDisplayName,
  reasoningLabel,
  selectionDisplay,
  selectionLabel,
} from "../data/wire";
import { applyAppearance, appearancePreference, type Appearance } from "../ui/appearance";
import {
  applyKeelUpdate,
  checkForUpdates,
  loadUpdateStatus,
  saveUpdateSettings,
  setUpdateStatus,
  updateBusy,
  updateError,
  updateIsBusyState,
  updateManifestDraft,
  updateMirrorDraft,
  updateProgressPercent,
  updateStatus,
  updateVersionLine,
  type UpdateState,
  type UpdateStatus,
} from "../data/update";
import {
  nshApplyUpdate,
  nshCheckForUpdate,
  nshUpdateStatus,
  nshUpdaterAvailable,
} from "../data/update-nsh";
import { Icon } from "../ui/icons";
import { KeelMark } from "../ui/keel-brand";
import { ProviderLogo } from "../ui/provider-logo";
import {
  Alert,
  AlertDialog,
  Badge,
  Button,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  Checkbox,
  Collapsible,
  Dialog,
  Empty,




  Field,
  FieldGroup,
  Input,
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
  Kbd,
  Label,
  Progress,
  RadioGroup,
  Select,
  Separator,
  Skeleton,
  Spinner,
  Switch,
  Table,
  TableBody,
  TableBodyRow,
  TableHeaderRow,
  Td,
  Textarea,
  Th,
  alpha,
  color,
  font,
  iconSize,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
  type SelectItem,
  box,
  column,
  corners,
  overlay,} from "../ui/kit";
import { defaultReasoningFor } from "./model-picker";
import {
  CredentialField,
  credentialReferenceDisplay,
  credentialReferenceError,
  parseCredentialReference,
} from "./settings-credential";
import { CheckpointsSection } from "./settings-checkpoints";
import { DevicesSection } from "./settings-devices";
import { SettingsFrame, settingsPhoneLayout } from "./settings-frame";
import {
  defaultSectionOfGroup,
  isSettingsSection,
  settingsGroupEntry,
  settingsGroupOf,
  settingsSectionEntry,
  type SettingsGroup,
  type SettingsSection,
} from "./settings-nav";
import { SkillsSection } from "./settings-skills";
import { StorageSection, loadStorageSection } from "./settings-storage";
import { BOOK_TOUCH_PX, LiveBadge, PressRow, isMobile, touchSquare, touchStyle } from "./books/common";
import { managementDoors } from "./books/management";
import { pluginSlots, runDataAction, type PluginActionHandlers } from "../plugins";
import { PluginActionButtons, PluginSettingsSections } from "../plugins/slots";

// ---- the section ----------------------------------------------------------

/** The open section. Module-level, so leaving the page and coming back lands
 * where the reader was; the URL (`/settings/<section>`) is authoritative when
 * it names one, and the storage below survives the process. */
export const settingsSection = signal<SettingsSection>("models");

/** The settings information architecture (#145/#161): the six groups, their
 * sections and the section→group mapping are one table in `settings-nav.ts`. */
export type { SettingsSection } from "./settings-nav";

const isSection = (value: string): value is SettingsSection => isSettingsSection(value);

/** The device's remembered section (survives the process). The key keeps its
 * historical value so an existing installation opens where it left off. */
const SETTINGS_SECTION_STORAGE_KEY = "zcode-settings-last-section";

/** The group the settings secondary navigation highlights when no section is
 * open (the settings home): the last group the reader visited. It follows the
 * open section otherwise, so the shell column and the page cannot name
 * different groups. */
const settingsGroup = signal<SettingsGroup>("models");

const selectSection = (section: SettingsSection) => {
  settingsSection.set(section);
  settingsGroup.set(settingsGroupOf(section));
  store.rememberSettingsSection(section);
};

/** Bumped whenever the section moves by hand: a storage read that resolves
 * afterwards must not pull the reader back to the remembered section. */
let storageReadToken = 0;

const chooseSection = (sectionId: string) => {
  if (!isSection(sectionId)) return;
  storageReadToken += 1;
  selectSection(sectionId);
  store.openSettingsSection(sectionId);
  void Storage.setItem(SETTINGS_SECTION_STORAGE_KEY, sectionId).catch(() => {
    /* a host without storage just forgets the choice */
  });
};

/** A group entry in the settings home or the shell's secondary column: open
 * its first section through the same choose path (signals, URL, storage). */
export const openSettingsGroup = (group: SettingsGroup) => {
  chooseSection(defaultSectionOfGroup(group));
};

/** The URL's section when it names one, else null (the settings home). */
const routeSettingsSection = (): SettingsSection | null => {
  const value = store.routeSettingsSection();
  return value !== null && isSection(value) ? value : null;
};

/** The section body the page frame draws; null renders the home instead. */
export const activeSettingsSection = (): SettingsSection | null => routeSettingsSection();

/** The group the shell's secondary column highlights: the open section's
 * group, or the last visited group on the settings home. */
export const activeSettingsGroup = (): SettingsGroup => {
  const section = activeSettingsSection();
  return section !== null ? settingsGroupOf(section) : settingsGroup();
};

// ---- the document draft ---------------------------------------------------

/** The raw-document editor's text: the one draft a save submits. Structured
 * controls write through it, so the form and the JSON can never disagree. */
const rawDocument = signal("");
const rawDirty = signal(false);
const rawParseError = signal<string | null>(null);
/** The「高级」disclosure: closed until the reader opens it. */
const rawOpen = signal(false);

/** The model reset's question. */
const confirmReset = signal(false);
/** The secret row whose delete is waiting for its question. */
const confirmingSecret = signal<string | null>(null);
/** Both diagnostics tables start collapsed. */
const modelsDiagnosticsOpen = signal(false);
const pluginDiagnosticsOpen = signal(false);

// ---- the second level: one dialog per job -------------------------------
//
// The list is the page; every write happens in a modal that edits *one* thing.
// The signals below are the modal's draft, separate from the raw document so a
// rejected save never loses what the reader typed.

/** The provider editor: closed, editing an existing provider, or adding one. */
type ProviderEditorMode = "closed" | "edit" | "new";
const providerEditorMode = signal<ProviderEditorMode>("closed");
/** The id the editor opened on (empty for a new provider). */
const editingProviderId = signal("");
const editorId = signal("");
const editorName = signal("");
const editorApiType = signal("openai-chat-completions");
const editorBaseUrl = signal("");
const editorCredential = signal("");
/** `access.type: "none"` — a local server that needs no credential. */
const editorNoKey = signal(false);
const editorCredentialMode = signal<"service-key" | "reference">("service-key");
const editorCredentialKind = signal<"env" | "secret">("env");
const editorModelIds = signal<string[]>([]);
const editorModelInput = signal("");
const editorIdError = signal<string | null>(null);
const editorBaseUrlError = signal<string | null>(null);
const editorCredentialError = signal<string | null>(null);
const editorDocumentError = signal<string | null>(null);
const confirmDeleteProvider = signal(false);
/** The direct-entry field's one-shot draft: cleared the moment the server
 * accepts it, never rendered again and never written into the document. */
const editorDirectCredential = signal("");
/** The preview the server answered for the last direct write (or the stored
 * row's masked form), so the editor can show "已保存：sk-liv…ot-log". */
const editorCredentialPreview = signal<string | null>(null);
/** The logo field's state, shared by the provider editor and the add-provider
 * flow (issue #710 review P2-4: both run the same rasterize → upload →
 * fileId pipeline). */
interface ProviderLogoFieldState {
  readonly fileId: Signal<string>;
  readonly busy: Signal<boolean>;
  readonly error: Signal<string | null>;
  /** The builtin mark the draft picked (only names the state line; the
   * persisted fact stays `fileId`). Empty when the source was an upload. */
  readonly picked: Signal<string>;
  /** Whether the inline builtin-logo picker grid is expanded. */
  readonly pickerOpen: Signal<boolean>;
  readonly pickerQuery: Signal<string>;
}

// ui-composition: allow-bare-signal provider-logo field draft state: fileId/busy/error pre-date #717 (baseline); kept with picker fields until settings Weight lane #717 1.3 moves it into a Weight
const createProviderLogoFieldState = (): ProviderLogoFieldState => ({
  // ui-composition: allow-bare-signal provider-logo field draft state: fileId/busy/error pre-date #717 (baseline); kept with picker fields until settings Weight lane #717 1.3 moves it into a Weight
  fileId: signal(""),
  // ui-composition: allow-bare-signal provider-logo field draft state: fileId/busy/error pre-date #717 (baseline); kept with picker fields until settings Weight lane #717 1.3 moves it into a Weight
  busy: signal(false),
  // ui-composition: allow-bare-signal provider-logo field draft state: fileId/busy/error pre-date #717 (baseline); kept with picker fields until settings Weight lane #717 1.3 moves it into a Weight
  error: signal<string | null>(null),
  // ui-composition: allow-bare-signal provider-logo field draft state: fileId/busy/error pre-date #717 (baseline); kept with picker fields until settings Weight lane #717 1.3 moves it into a Weight
  picked: signal(""),
  // ui-composition: allow-bare-signal provider-logo field draft state: fileId/busy/error pre-date #717 (baseline); kept with picker fields until settings Weight lane #717 1.3 moves it into a Weight
  pickerOpen: signal(false),
  // ui-composition: allow-bare-signal provider-logo field draft state: fileId/busy/error pre-date #717 (baseline); kept with picker fields until settings Weight lane #717 1.3 moves it into a Weight
  pickerQuery: signal(""),
});

const resetProviderLogoField = (state: ProviderLogoFieldState, fileId = "") => {
  state.fileId.set(fileId);
  state.busy.set(false);
  state.error.set(null);
  state.picked.set("");
  state.pickerOpen.set(false);
  state.pickerQuery.set("");
};

const editorLogo = createProviderLogoFieldState();
const editorLogoFileId = editorLogo.fileId;
const editorLogoBusy = editorLogo.busy;
const editorLogoError = editorLogo.error;
const editorLogoPicked = editorLogo.picked;
const editorLogoPickerOpen = editorLogo.pickerOpen;
const editorLogoPickerQuery = editorLogo.pickerQuery;
/** Catalog configs the reader applied in the provider editor, pending the
 * dialog's save (never written before "保存并生效"). */
const editorCatalogConfigs = signal<Record<string, Record<string, unknown>>>({});

// ---- the add-provider sheet (change keel-provider-add-ux) -----------------
//
// A separate surface from the editor above: browse/search a preset, choose a
// region/endpoint, enter a credential, probe the upstream and pick models.
// The document's providers array is the only store; the probe still goes
// through POST /v1/providers/{id}/test, so the flow saves a temporary draft
// before the first probe (see `runProviderAddProbe`) and removes it on cancel.

type ProviderAddStep = "browse" | "endpoint" | "credential" | "discover" | "models" | "import" | "success";
type ProviderAddMode = "preset" | "custom" | "copy" | "import";

const providerAddOpen = signal(false);
const providerAddStep = signal<ProviderAddStep>("browse");
const providerAddMode = signal<ProviderAddMode>("preset");
const providerAddQuery = signal("");
const providerAddPresetId = signal("");
const providerAddRegionId = signal("");
const providerAddApiType = signal<PresetApiType>("openai-chat-completions");
const providerAddBaseUrl = signal("");
const providerAddId = signal("");
const providerAddName = signal("");
const providerAddCredentialMode = signal<"service-key" | "reference">("service-key");
const providerAddCredentialKind = signal<"env" | "secret">("env");
const providerAddCredential = signal("");
const providerAddDirectCredential = signal("");
const providerAddCredentialPreview = signal<string | null>(null);
const providerAddNoKey = signal(false);
const providerAddModelIds = signal<string[]>([]);
/** The add flow's logo field (issue #710 review P2-4): same pipeline as the
 * editor; the saved row carries only `logo: { fileId }`. */
const providerAddLogo = createProviderLogoFieldState();
const providerAddManualModels = signal<string[]>([]);
const providerAddSeedModel = signal("");
const providerAddModelInput = signal("");
const providerAddModelQuery = signal("");
const providerAddIdError = signal<string | null>(null);
const providerAddBaseUrlError = signal<string | null>(null);
const providerAddCredentialError = signal<string | null>(null);
const providerAddError = signal<string | null>(null);
const providerAddAllowSameEndpoint = signal(false);
/** The provider id this flow already wrote as a draft (empty before the first
 * probe or after success). */
const providerAddDraftId = signal("");
/** Every secret this flow created (not merely overwrote), by name. Cancel
 * removes only these; a secret that existed before the flow is never deleted. */
const providerAddCreatedSecrets = signal<string[]>([]);
const providerAddBusy = signal(false);
/** A direct key write is in flight: closing the flow is refused until it
 * settles, so its result cannot land on a reset flow. */
const providerAddKeySaving = signal(false);
/** A failed cleanup's target. A retry may only delete the row while the
 * document is unchanged and the row is still the exact draft recorded here;
 * a row the reader has since saved/edited is never deleted. */
interface ProviderAddCleanupPending {
  draftId: string;
  secrets: string[];
  reason: string;
  /** The settings revision when the flow closed (null: unreadable settings). */
  revision: number | null;
  /** Canonical JSON of the draft row at close (empty: no row to delete). */
  fingerprint: string;
}
/** A cleanup that failed (draft row kept): the reader can retry it from the
 * list instead of the flow silently leaving a half-written card. */
const providerAddCleanup = signal<ProviderAddCleanupPending | null>(null);
/** A retry of a failed cleanup is in flight. */
const providerAddCleanupBusy = signal(false);
/** A flow generation, bumped on open/close: a write that settles after its
 * flow is gone must not attach its result (or its new secret) to a new one. */
let providerAddFlowToken = 0;
/** The probe ran and did not return a model list; the models step is the
 * manual path. */
const providerAddProbeFailed = signal(false);
/** Step 4's edited capability drafts, keyed by model id. An entry exists only
 * when the reader touched the row; the seed is always the probe's own row, so
 * a save writes only the groups the reader actually changed. */
const providerAddCapabilityDrafts = signal<Record<string, ProbeCapabilityDraft>>({});
/** The model id whose capability editor is expanded ("" = none). */
const providerAddCapabilityOpen = signal("");
const providerAddImportText = signal("");
const providerAddImportRows = signal<ImportedProviderRow[]>([]);
const providerAddImportErrors = signal<string[]>([]);
/** The picked file's name (empty when the reader pasted/typed) and the last
 * file-intake failure (too large, unreadable or picker denied). */
const providerAddImportFileName = signal("");
const providerAddImportFileError = signal<string | null>(null);
const providerAddImportFileBusy = signal(false);
const providerAddSaved = signal<{
  kind: "provider" | "import";
  ids: string[];
  name?: string;
  endpoint?: string;
  modelCount?: number;
} | null>(null);
/** A copied provider's raw object (unknown keys preserved); every known field
 * is overridden when the new row is built. */
const providerAddExtra = signal<Record<string, unknown>>({});
const providerAddCopyName = signal<string | null>(null);

/** The per-model metadata editor (change keel-model-catalog C). */
const modelEditorOpen = signal(false);
/** The editor's §2.6 disclosure: thinking levels, modalities, family and the
 * capability flags stay collapsed so 摘要 + 能力 + 价格 fit the phone's first
 * view. */
const modelAdvancedOpen = signal(false);
const modelEditorProviderId = signal("");
const modelEditorModelId = signal("");
const modelEditorFamily = signal("inherit");
const modelEditorContextWindow = signal("");
const modelEditorMaxOutput = signal("");
const modelEditorInputs = signal<Record<string, boolean>>({});
const modelEditorOutputs = signal<Record<string, boolean>>({});
const modelEditorReasoningLevels = signal<string[]>([]);
const modelEditorReasoningMap = signal<Record<string, Record<string, unknown>>>({});
const modelEditorToolCall = signal(false);
const modelEditorJsonSchema = signal(false);
const modelEditorWebSearch = signal(false);
const modelEditorCurrency = signal("");
const modelEditorInputPrice = signal("");
const modelEditorOutputPrice = signal("");
const modelEditorCacheRead = signal("");
const modelEditorCacheWrite = signal("");
const modelEditorFree = signal(false);
const modelEditorNotes = signal("");
const modelEditorError = signal<string | null>(null);
/** The facts the form showed when it opened. The save diffs against this seed,
 * so an untouched dialog writes nothing and an edit writes only its section. */
const modelEditorBaseline = signal<ModelMetadata>({
  inputFormat: {},
  outputFormat: {},
});
/** The dialog's applied catalog match state: the last match the reader applied
 * (or null). Keeping the applied result lets the summary say "参考值" for an
 * approximate match and lets save carry its taxonomy only when applied. */
const modelEditorCatalogApplied = signal<{ reference: boolean } | null>(null);
/** The model editor's taxonomy tier (from the resolved seed or an applied
 * catalog match); it is not editable in the six groups but must survive. */
const modelEditorTaxonomy = signal<{ kind?: string; subcategories?: string[] } | undefined>(undefined);
/** The add-provider models step: the reader explicitly applied catalog
 * defaults for these model ids; save writes the ready exact rule config. */
const providerAddCatalogApplied = signal<Record<string, Record<string, unknown>>>({});
/** The capability baseline an applied catalog match replaced: later reader
 * edits diff against it, so save writes only the reader's own changes. */
const providerAddCatalogBaselines = signal<Record<string, ProbeCapabilityDraft>>({});

/** The「更换」dialog: provider + model + reasoning for the default selection. */
const replaceOpen = signal(false);
const replaceProviderId = signal<string | null>(null);
const replaceModelId = signal<string | null>(null);
const replaceReasoning = signal("");
const replaceError = signal<string | null>(null);

/** A save that the server never acknowledged (a transport failure, not a 400:
 * the 400's field issues have their own place). */
const saveFailure = signal<string | null>(null);
/** Feedback belongs to this attempt: a stale rejection from an earlier dialog
 * must not greet the next one. */
const saveAttempted = signal(false);

const parseDocument = (text: string): { document?: Record<string, unknown>; error?: string } => {
  try {
    const value: unknown = JSON.parse(text);
    if (!value || typeof value !== "object" || Array.isArray(value)) {
      return { error: "配置必须是一个 JSON 对象" };
    }
    return { document: value as Record<string, unknown> };
  } catch (error) {
    return { error: error instanceof Error ? error.message : String(error) };
  }
};

const asRecord = (value: unknown): Record<string, unknown> => {
  if (value === null || typeof value !== "object" || Array.isArray(value)) return {};
  return value as Record<string, unknown>;
};

/** The draft while it is readable, else the server's document: structured
 * controls stay legible even while the raw text is broken. */
const draftDocument = (): Record<string, unknown> | null => {
  const text = rawDocument();
  if (text.trim() === "") return store.settings()?.document ?? null;
  return parseDocument(text).document ?? store.settings()?.document ?? null;
};

/** A copy of the document a dialog edits: a rejected save leaves the raw draft
 * exactly as it was, so nothing the reader typed is lost. */
const copyDocument = (document: Record<string, unknown>): Record<string, unknown> =>
  JSON.parse(JSON.stringify(document)) as Record<string, unknown>;

/** The candidate document a dialog writes: the typed raw text while it is
 * readable, else the server's document it was opened on. */
const currentDocument = (): { document?: Record<string, unknown>; error?: string } => {
  const text = rawDocument();
  if (text.trim() === "") {
    const server = store.settings()?.document;
    return server ? { document: copyDocument(server) } : { error: "还没有读取到模型配置" };
  }
  return parseDocument(text);
};

/** Submit one candidate document and report whether the server accepted it.
 * The revision is the acknowledgement: a 400 / 409 / transport failure leaves
 * it where it was, and the dialog keeps its draft. */
const saveCandidate = async (document: Record<string, unknown>): Promise<boolean> => {
  const before = store.settings()?.revision ?? -1;
  saveAttempted.set(true);
  saveFailure.set(null);
  await store.saveModelsSettings(document);
  const after = store.settings()?.revision ?? -1;
  const accepted =
    after > before && store.settingsIssues().length === 0 && store.settingsConflict() === null;
  if (accepted) {
    rawDirty.set(false);
    rawParseError.set(null);
    const loaded = store.settings();
    if (loaded) rawDocument.set(JSON.stringify(loaded.document, null, 2));
    return true;
  }
  if (store.settingsIssues().length === 0 && store.settingsConflict() === null) {
    saveFailure.set(t("settings.save.noNewRevision"));
  }
  return false;
};

/** The credential is a *reference*, never a value. Three spellings reach the
 * same document field: `${NAME}`, `env:NAME` and a bare `NAME` name an
 * environment variable; `secret:NAME` points at the secret box. */
const applyCredential = (access: Record<string, unknown>, raw: string) => {
  const value = raw.trim();
  if (!value) {
    delete access.env;
    delete access.ref;
    return;
  }
  if (value.startsWith("secret:")) {
    access.ref = value;
    delete access.env;
    return;
  }
  if (value.startsWith("env:")) {
    access.env = value.slice("env:".length).trim();
    delete access.ref;
    return;
  }
  const braced = /^\$\{([^}]+)\}$/.exec(value);
  access.env = braced ? braced[1] : value;
  delete access.ref;
};

/** One provider as the draft declares it — the shape the cards and the editor
 * read. */
interface DraftProvider {
  id: string;
  name: string;
  apiType: string;
  baseUrl: string;
  /** The reference as the form reads it: `env:NAME` or `secret:NAME`. */
  credential: string;
  /** `access.type: "none"`: a local server that needs no credential. */
  noKey: boolean;
  modelIds: string[];
  /** The reader-uploaded raster mark (`logo.fileId`), or empty for the
   * builtin vendor mark. The bytes live in the platform blob store; the
   * document only carries the reference. */
  logoFileId: string;
}

const draftProviders = (): DraftProvider[] => {
  const document = draftDocument();
  const rows = document && Array.isArray(document.providers) ? document.providers : [];
  const providers: DraftProvider[] = [];
  for (const raw of rows) {
    const provider = asRecord(raw);
    const id = typeof provider.id === "string" ? provider.id : "";
    if (!id) continue;
    const api = asRecord(provider.api);
    const access = asRecord(provider.access);
    const credential =
      typeof access.ref === "string" && access.ref
        ? access.ref
        : typeof access.env === "string" && access.env
          ? `env:${access.env}`
          : "";
    providers.push({
      id,
      name: typeof provider.name === "string" ? provider.name : "",
      apiType: typeof api.type === "string" ? api.type : "",
      baseUrl: typeof api.baseUrl === "string" ? api.baseUrl : "",
      credential,
      noKey: access.type === "none",
      modelIds: Array.isArray(provider.modelIds) ? provider.modelIds.map(String) : [],
      logoFileId: providerLogoFileIdOf(provider),
    });
  }
  return providers;
};

const providerNameOf = (provider: DraftProvider): string =>
  provider.name.trim() || displayNameOf(provider.id);

interface ProviderStatus {
  variant: "success" | "warning" | "destructive";
  label: string;
}

const availabilityLabel = (label: string): string => {
  switch (label) {
    case "已配置":
      return t("settings.models.availability.configured");
    case "不可用":
      return t("settings.models.availability.unavailable");
    case "可执行":
      return t("settings.models.availability.executable");
    case "不可执行":
      return t("settings.models.availability.notExecutable");
    case "未验证":
      return t("settings.models.availability.unverified");
    default:
      return label;
  }
};

/** The badge's state. 已配置 = the process can resolve the credential (or the
 * provider declares `access.type: "none"`), the provider declares models, and
 * no credential issue is reported; 未配置 = a field the reader still has to
 * fill; 不可用 = the process cannot resolve the credential. A complete config
 * with an unresolvable credential stays `executable: true` on the server, so
 * the issue — not the flag — is what makes this 不可用. */
const providerStatusOf = (provider: DraftProvider): ProviderStatus => {
  if (provider.modelIds.length === 0) {
    return { variant: "warning", label: t("settings.models.availability.unconfigured") };
  }
  if (!provider.noKey && !provider.credential.trim()) {
    return { variant: "warning", label: t("settings.models.availability.unconfigured") };
  }
  const resolved = store.providers().find((row) => row.providerId === provider.id);
  const status = providerAvailability(resolved);
  return { variant: status.variant, label: availabilityLabel(status.label) };
};

/** The protocol templates the document validator knows, each under the name a
 * reader picks by. The value stays the document's own token; a document that
 * carries a token outside this list keeps its raw text (the「高级」editor is
 * where it is changed). */
const API_PROTOCOLS: SelectItem[] = [
  { value: "openai-chat-completions", title: "settings.models.protocol.openaiCompat" },
  { value: "openai-responses", title: "settings.models.protocol.openaiResponses" },
  { value: "anthropic-messages", title: "settings.models.protocol.anthropicMessages" },
];
/** A protocol token in the reader's words; an unknown token is shown as it is
 * (never mapped onto a made-up name). */
const protocolLabel = (value: string | undefined): string => {
  const key = API_PROTOCOLS.find((item) => item.value === value)?.title;
  return key ? t(key as Parameters<typeof t>[0]) : (value ?? "");
};
// ---- shared pieces --------------------------------------------------------

/** A provider issue in the reader's words. The server's message stays as the
 * secondary line; the known field shapes (credential reference, endpoint) get
 * a sentence of our own. Unknown messages keep the raw text: never a guess. */
const issueHumanMessage = (issue: SettingsIssue): string => issueCopy(issue);

function IssueLine(props: { issue: () => SettingsIssue; availability?: boolean; testID?: string }) {
  const human = () => issueHumanMessage(props.issue());
  return (
    <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm }}>
      <Icon name="alert" size={iconSize.xs} tint={color.danger} />
      <View style={{ flex: 1, gap: space.xxs }}>
        <If
          when={props.availability === true}
          else={
            <View style={{ gap: space.xxs }}>
              <If when={!!props.issue().field}>
                {/* A field path is a machine identifier, not prose: mono, muted.
                    The danger ink stays on the icon and the notice's border. */}
                <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {props.issue().field}
                </Text>
              </If>
              <Text
                style={{
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  color: color.foreground,
                }}
              >
                {props.issue().message}
              </Text>
            </View>
          }
        >
          <Text
            style={{
              fontSize: typeScale.sm,
              lineHeight: Math.round(typeScale.sm * lineHeight.normal),
              color: color.foreground,
            }}
          >
            {t("settings.common.unavailable", { reason: human() })}
          </Text>
          <If when={human() !== props.issue().message || !!props.issue().field}>
            {/* The raw server sentence and its field path stay readable below
              the human line (mono, 10px): the reader never loses the
              diagnostic, but the primary line is Chinese. */}
            <Text
              testID={props.testID === undefined ? undefined : `${props.testID}-raw`}
              style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}
            >
              {[props.issue().field, human() !== props.issue().message ? props.issue().message : ""]
                .filter((part) => !!part)
                .join(" · ")}
            </Text>
          </If>
        </If>
      </View>
    </View>
  );
}

function IssueList(props: { issues: () => SettingsIssue[]; label?: string; availability?: boolean }) {
  return (
    <If when={props.issues().length > 0}>
      <View style={{ gap: space.sm }}>
        <If when={props.label !== undefined}>
          <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.mutedForeground }}>
            {props.label ?? ""}
          </Text>
        </If>
        <Each of={props.issues()} key={(issue) => `${issue.field}|${issue.message}`}>
          {(issue) => <IssueLine issue={issue} availability={props.availability} />}
        </Each>
      </View>
    </If>
  );
}

function LoadingRow(props: { text: string }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.sm }}>
      <Spinner size={iconSize.sm} tint={color.brand} />
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.text}</Text>
    </View>
  );
}

/** A tonal notice: the pinned sg Alert carries the tone face (icon, edge and
 * ink) as-is; Keel only supplies the message/action children. */
function Notice(props: {
  tone: "danger" | "warning";
  title?: string;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
}) {
  return (
    <Alert
      variant={props.tone === "danger" ? "destructive" : "warning"}
      title={props.title}
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel ?? props.title}
    >
      {props.children}
    </Alert>
  );
}

function ErrorBlock(props: { text: string; onRetry?: () => void }) {
  return (
    <Notice tone="danger" title={t("settings.common.loadFailed")}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
        <Text
          style={{
            flex: 1,
            fontSize: typeScale.sm,
            lineHeight: Math.round(typeScale.sm * lineHeight.normal),
            color: color.foreground,
          }}
        >
          {props.text}
        </Text>
        <If when={!!props.onRetry}>
          <Button variant="outline" size="sm" label={t("common.retry")} onPress={props.onRetry} />
        </If>
      </View>
    </Notice>
  );
}

/** One field of the「关于」readout: a two-column key-value row (label gutter on
 * the left, the value on the right) inside the page's key-value grid (#713). */
function AboutRow(props: { name: string; value?: string; children?: JSX.Element; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{
        flexDirection: "row",
        alignItems: "baseline",
        gap: space.md,
        flexGrow: 1,
        flexBasis: column.field,
        minWidth: 0,
      }}
    >
      <Text style={{ width: column.metric, flexShrink: 0, fontSize: typeScale.sm, color: color.mutedForeground }}>
        {props.name}
      </Text>
      <View style={{ flex: 1, minWidth: 0 }}>
        {props.value !== undefined ? (
          <Text style={{ fontSize: typeScale.base, color: color.foreground, userSelect: "text" }}>
            {props.value}
          </Text>
        ) : (
          props.children
        )}
      </View>
    </View>
  );
}

// ---- 通用 -----------------------------------------------------------------

function GeneralSection() {
  return (
    <View style={{ flexDirection: "column", gap: space.xl }}>
      <Card testID="settings-general">
        <CardHeader title="通用" description="会话的阅读偏好；只影响这台设备的界面，不进模型配置。" />
        <CardContent>
          <Switch
            checked={store.showPartials()}
            onChange={(checked) => void store.setPartials(checked)}
            label={`逐字预览 ${store.showPartials() ? "开" : "关"}`}
            detail="回答生成时逐字显示；关闭后整段回复完成才出现。运行中的任务不受影响，下一次生成按新设置进行。"
            testID="settings-partials"
          />
        </CardContent>
      </Card>
    </View>
  );
}

/** 账号与安全 · 当前账号: the signed-in identity and the session action. It
 * used to sit inside 通用; the settings IA gives it its own page, so the
 * question "who am I signed in as" has one address. */
export function AccountSection() {
  return (
    <View style={{ flexDirection: "column", gap: space.xl }}>
      <AccountSessionCard />
    </View>
  );
}

/** 团队与权限: the management doors and the cross-object queue. This page has
 * four different permission keys (identity, records, employees, teams), so it
 * cannot use one page-level gate: it draws the same five states itself —
 * loading while the permission answer / the two reads are pending, a
 * permission face that names the accepted keys, an error face with retry, and
 * the success body. The body is not mounted behind either face.
 *
 * The two reads are requested once per principal-and-doors: the guard keys on
 * the Bot store's session generation, the permission answer and the held read
 * doors, because a logout/login (a same-account re-sign-in included) ends the
 * previous principal's rows and requests, and a same-session whoami can add a
 * door this page never read. A guard without that key survived the switch and
 * showed the previous account's empty list as a false empty (issue #368). The
 * error face shows only this page's own read outcomes, never an error another
 * surface wrote to the shared stores (issue #368 P2). */
const teamAccessRequestedFor = signal<string | null>(null);

/** The two indexes this page reads, as door facts: part of the guard key, so
 * a newly granted door requests its read instead of reusing the old key. */
const teamBotDoor = (): boolean => canAny(["bot.read", "bot.manage"]);
const teamTeamDoor = (): boolean => canAny(["team_bot.read", "team_bot.manage"]);

/** Who this page's reads belong to right now. The permission half makes a
 * pre-whoami mount (and the teardown's permission unload) wait instead of
 * requesting on an empty, denied-looking key set; the generation half
 * separates principals; the door half re-opens the guard on a grant change. */
const teamAccessPrincipal = (): string =>
  `${botAccess.sessionGeneration()}:${
    permissionsLoaded() ? `${teamBotDoor() ? "b" : "-"}${teamTeamDoor() ? "t" : "-"}` : "pending"
  }`;

/** The store errors are shared with every other surface; the page shows only
 * the answers to reads it requested itself (issue #368 P2).
 *
 * The record carries the guard key it was written under: a failure belongs to
 * the principal-and-doors that produced it, so it is unreadable to a successor
 * even when the successor's reads take a no-op path and write nothing —
 * otherwise A's failed read would render as B's error face (issue #368 round 3
 * P1). */
interface TeamPageFailure {
  principal: string;
  bot: AccessFailure | null;
  team: AccessFailure | null;
}
const teamPageFailure = signal<TeamPageFailure | null>(null);

export function TeamAccessSection() {
  const botDoor = teamBotDoor;
  const teamDoor = teamTeamDoor;
  const anyDoor = () => Object.values(managementDoors()).some(Boolean);
  const requestReads = (force = false) => {
    // The first request is an `ensure` (one read per principal); a retry
    // re-reads, because the failed read already consumed the ensure. A read
    // settles its door only when it actually joined one: a no-op ensure leaves
    // the previous outcome, so another surface's error on the shared store can
    // never become this page's face.
    const principal = teamAccessPrincipal();
    const settle = (door: "bot" | "team", joined: boolean) => {
      if (!joined || teamAccessPrincipal() !== principal) return; // not this page's read / an ended key
      const current = teamPageFailure();
      const base = current?.principal === principal ? current : { principal, bot: null, team: null };
      teamPageFailure.set(
        door === "bot" ? { ...base, bot: botAccess.botsError() } : { ...base, team: botAccess.teamsError() },
      );
    };
    if (botDoor()) {
      const read = force
        ? botAccess.loadBots().then(
            () => true,
            () => true,
          )
        : botAccess.ensureBots();
      void read.then((joined) => settle("bot", joined));
    }
    if (teamDoor()) {
      const read = force
        ? botAccess.loadTeams().then(
            () => true,
            () => true,
          )
        : botAccess.ensureTeams();
      void read.then((joined) => settle("team", joined));
    }
  };
  effect(() => {
    if (!permissionsLoaded()) return;
    const principal = teamAccessPrincipal();
    if (!anyDoor() || teamAccessRequestedFor() === principal) return;
    teamAccessRequestedFor.set(principal);
    requestReads();
  });
  const loading = () =>
    !permissionsLoaded() ||
    (anyDoor() && teamAccessRequestedFor() !== teamAccessPrincipal()) ||
    (botDoor() && botAccess.botsLoading()) ||
    (teamDoor() && botAccess.teamsLoading());
  const denied = () => permissionsLoaded() && !anyDoor();
  /** Only a record written under the current key is this page's failure: a
   * principal change (or a permission unload) ends the face with the rows. */
  const failure = () => {
    const record = teamPageFailure();
    if (!record || record.principal !== teamAccessPrincipal()) return null;
    return (botDoor() ? record.bot : null) ?? (teamDoor() ? record.team : null);
  };
  const retry = () => requestReads(true);
  return (
    <View style={{ flexDirection: "column", gap: space.xl }}>
      <If when={loading()}>
        <Card testID="settings-team-loading">
          <CardContent>
            <Skeleton lines={4} accessibilityLabel={t("settings.team.loading")} />
          </CardContent>
        </Card>
      </If>
      <If when={denied()}>
        <Card testID="settings-team-permission">
          <CardContent>
            <Empty accessibilityLabel={t("settings.team.permissionTitle")} icon="shield" title={t("settings.team.permissionTitle")} description={t("settings.team.permissionBody")} />
          </CardContent>
        </Card>
      </If>
      <If when={!loading() && !denied() && !!failure()}>
        <Card testID="settings-team-error">
          <CardContent>
            <ErrorBlock
              text={`${t("settings.team.error")} ${failure()?.message ?? ""}`.trim()}
              onRetry={retry}
            />
          </CardContent>
        </Card>
      </If>
      <If when={!loading() && !denied() && !failure()}>
        <WorkspaceChaptersCard />
        <TodoCard />
      </If>
    </View>
  );
}
/** The management entries the daily navigation no longer carries. 身份 and
 * 记录 are low-frequency, high-consequence faces: the settings page is their
 * one door, the primary nav stays three daily chapters plus Settings. The
 * entries keep `settings-open-*` test ids and the chapters' own permission
 * gates, so a reader without a key never sees a destination with no path. */
function WorkspaceChaptersCard() {
  const doors = () => managementDoors();
  return (
    <Card testID="settings-chapters">
      <CardHeader
        title="管理入口"
        description="身份与记录是低频管理面，放在设置里；员工名单在工作的一级列表，团队是独立章节。"
      />
      <CardContent>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <If when={doors().identity}>
            <Button
              testID="settings-open-identity"
              variant="outline"
              label="身份与权限"
              accessibilityLabel="打开身份章节"
              onPress={() => store.openChapter("identity")}
              style={touchStyle()}
            />
          </If>
          <If when={doors().records}>
            <Button
              testID="settings-open-records"
              variant="outline"
              label="记录"
              accessibilityLabel="打开记录章节"
              onPress={() => store.openChapter("records")}
              style={touchStyle()}
            />
          </If>
          <If when={doors().bots}>
            <Button
              testID="settings-open-bots"
              variant="outline"
              label="员工"
              accessibilityLabel="打开员工名单"
              onPress={() => store.openRoster()}
              style={touchStyle()}
            />
          </If>
          <If when={doors().teams}>
            <Button
              testID="settings-open-teams"
              variant="outline"
              label="团队"
              accessibilityLabel="打开团队章节"
              onPress={() => store.openChapter("teams")}
              style={touchStyle()}
            />
          </If>
        </View>
        <If when={!doors().identity && !doors().records}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            你的账号没有身份或记录的管理能力；需要时请管理员授予 account.read / audit.read。
          </Text>
        </If>
      </CardContent>
    </Card>
  );
}
/** 待我处理: the cross-object queue that used to ride the top band. It reads
 * the same stores the team chapter does; a team whose roster names an archived
 * or no-longer-visible Bot is the one item this slice can prove.
 *
 * It requests no reads of its own: the page above owns them (`TeamAccessSection`
 * requests both once per principal and only mounts this body after they land).
 * A second `ensureBots`/`ensureTeams` here would let a stale page guard look
 * healthy — the card would re-read and hide a missing re-read behind a late
 * answer (issue #368). */
function TodoCard() {
  const items = () => botAccess.todoItems();
  return (
    <Card testID="settings-todo">
      <CardHeader
        title="待我处理"
        description="需要你决定的团队与成员问题；跨对象的失败与拒绝在「记录」里。"
      />
      <CardContent>
        <If
          when={items().length > 0}
          else={
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              现在没有需要你处理的事。团队运行失败、被别人拒绝的调用，会在「记录」里留下明细；可以按「拒绝」筛选查看。
            </Text>
          }
        >
          <View style={{ flexDirection: "column", gap: 0 }}>
            <Each of={items()} key={(item) => item.teamId}>
              {(item) => (
                <PressRow
                  testID={`settings-todo-team-${item().teamId}`}
                  accessibilityLabel={`打开团队 ${item().teamName}`}
                  onPress={() => store.openTeam(item().teamId)}
                >
                  <Icon name="users" size={14} tint={color.mutedForeground} />
                  <View style={{ flex: 1, minWidth: 0 }}>
                    <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                      {item().teamName}
                    </Text>
                    <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                      {item().reason}
                    </Text>
                  </View>
                  <Icon name="chevron-right" size={12} tint={color.mutedForeground} />
                </PressRow>
              )}
            </Each>
          </View>
        </If>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          打开团队后，「启动前检查」会指出缺什么、找谁处理。
        </Text>
        <If when={canAny(["audit.read"])}>
          <View style={{ flexDirection: "row" }}>
            <Button
              testID="settings-todo-records"
              variant="outline"
              label="去记录"
              accessibilityLabel="去记录"
              onPress={() => store.openChapter("records")}
              style={touchStyle()}
            />
          </View>
        </If>
      </CardContent>
    </Card>
  );
}
/** The signed-in account and the session action (change keel-bot-identity-access,
 * A4.3; change keel-local-admin; issue #189). The identity is the server's
 * whoami answer, never a locally remembered name. The live-channel state moved
 * here from the top band (A4.4f): the page that owns the session also says
 * whether its channel is up.
 *
 * In a local deployment (change keel-local-admin) the card names the built-in
 * local administrator from the server's session fact (`store.localAdmin()`)
 * and explains the explicit switch: logging out keeps the gate, a reload does
 * not silently become the super admin again.
 *
 * The native shell (issue #189) has no logout/switch control at all: the app
 * runs as the OS user and enters as the local administrator, so the card only
 * states that identity. A browser page keeps the button. */
export function AccountSessionCard() {
  const localAdmin = () => store.localAdmin();
  const native = () => store.nativeShell();
  // The identity is the server's fact (`localAdmin`), not the native flag: the
  // native shell's store guarantees the local-admin session, and a remote
  // native launch (not produced by today's launcher) must show its real account.
  const localIdentity = () => localAdmin();
  const name = () => {
    if (localIdentity()) return "本机管理员";
    const me = store.identity();
    if (!me) return "账号信息待读取";
    return me.displayName || me.username || "当前账号";
  };
  const handle = () => {
    if (localIdentity()) return "@local-admin";
    const me = store.identity();
    return me?.username ? `@${me.username}` : "";
  };
  const role = () => {
    if (localIdentity()) return "本机超级管理员";
    const me = store.identity();
    if (!me) return "";
    return me.isSuperAdmin ? "超级管理员" : "普通账号";
  };
  const transport = () => {
    if (store.mode() !== "http" || store.auth() !== "ok") return "开发数据";
    return localIdentity() ? "本机会话（无需密码）" : "浏览器会话";
  };
  const description = () => {
    if (native()) {
      return localIdentity()
        ? "这个应用以本机管理员身份运行：不需要登录，也没有退出登录或切换账号。只有 Web 访客需要账号验证。"
        : "当前连接的是远程 Keel 部署；身份与权限由该部署决定。";
    }
    return localIdentity()
      ? "本机模式：当前以本机管理员身份使用 Keel，不需要密码。退出或切换账号后刷新不会自动恢复本机管理员，可在登录门显式继续。"
      : "这个浏览器登录的账号。退出后服务端会话立即失效，需要重新输入用户名和密码。";
  };
  return (
    <Card testID="settings-account">
      <CardHeader title="当前账号" description={description()} />
      <CardContent>
        <View style={{ flexDirection: "column", gap: space.md }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Text testID="settings-account-name" style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
              {name()}
            </Text>
            <If when={role() !== ""}>
              <Badge variant={store.identity()?.isSuperAdmin || localIdentity() ? "info" : "secondary"} label={role()} />
            </If>
            <If when={store.localMode()}>
              <Badge variant="secondary" label="本机部署" testID="settings-local-mode" />
            </If>
          </View>
          <If when={handle() !== ""}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{handle()}</Text>
          </If>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
            <LiveBadge testID="settings-live" />
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {transport()} · 租户 本部署
            </Text>
          </View>
          {/* The native shell has no logout or switch-account action (issue
              #189): the OS user owns the machine, so the local administrator is
              locked. Only a browser page renders these controls. */}
          <If when={!native()}>
            <View style={{ flexDirection: "row" }}>
              <Button
                testID="settings-logout"
                variant="outline"
                label={localAdmin() ? "退出 / 切换账号" : "退出登录"}
                accessibilityLabel={localAdmin() ? "退出本机管理员或切换账号" : "退出登录"}
                onPress={() => void store.logout()}
                style={touchStyle()}
              />
            </View>
            <If when={store.localLogoutPending()}>
              <Text testID="settings-logout-pending" style={{ fontSize: typeScale.sm, color: color.danger }}>
                退出没有完成：服务端尚未确认。请重试；下次启动会继续尝试。
              </Text>
            </If>
          </If>
        </View>
      </CardContent>
    </Card>
  );
}
// ---- 外观 -----------------------------------------------------------------
/** The one write for the appearance: `applyAppearance` calls nsh's
 * `setColorScheme` (the color scheme, the components' theme and the platform's
 * controls follow at once) and keeps the choice under `keel:appearance` — the
 * same value the app root restores at boot (`src/ui/appearance.ts`), so the
 * page and the boot can never disagree. */
function AppearanceSection() {
  const currentScheme = () =>
    colorScheme() === "dark" ? t("settings.appearance.dark") : t("settings.appearance.light");
  const languageLabel = () => {
    const preference = localePreference();
    if (preference === "zh-CN") return t("settings.language.zh");
    if (preference === "en") return t("settings.language.en");
    return t("settings.language.system");
  };
  return (
    <Card testID="settings-appearance">
      <CardHeader title={t("settings.appearance.title")} description={t("settings.appearance.description")} />
      <CardContent>
        <Field
          label={t("settings.appearance.preference")}
          hint={
            appearancePreference() === "system"
              ? t("settings.appearance.currentSystem", { value: currentScheme() })
              : t("settings.appearance.current", { value: currentScheme() })
          }
        >
          <RadioGroup
            value={appearancePreference()}
            options={[
              { value: "system", label: t("settings.appearance.system") },
              { value: "light", label: t("settings.appearance.light") },
              { value: "dark", label: t("settings.appearance.dark") },
            ]}
            onChange={(value) => applyAppearance(value as Appearance)}
            accessibilityLabel={t("settings.appearance.preference")}
            testID="settings-appearance-preference"
          />
        </Field>
        <Field
          label={t("settings.language.title")}
          hint={`${t("settings.language.hint")} ${t("settings.language.current", { language: languageLabel() })}`}
        >
          <RadioGroup
            value={localePreference()}
            options={[
              { value: "system", label: t("settings.language.system") },
              { value: "zh-CN", label: t("settings.language.zh") },
              { value: "en", label: t("settings.language.en") },
            ]}
            onChange={(value) => applyLocale(value as LocalePreference)}
            accessibilityLabel={t("settings.language.title")}
            testID="settings-language-preference"
          />
        </Field>
      </CardContent>
    </Card>
  );
}
// ---- 模型接入 ------------------------------------------------------------
//
// Two levels, and only two:
//
//   · The page — 当前默认模型 (one Card: what is in force, with「更换」「刷新」)
//     and one Card per provider (name, status badge, model chips,「配置」).
//     It answers the three questions a reader actually has: which model am I
//     using, which providers exist, and what do I do to add one.
//   · The dialogs — every write. A provider's protocol / endpoint / credential
//     reference / models are edited in a modal that covers one provider; the
//     default selection has its own small modal. The raw document stays at the
//     bottom behind one closed「高级」disclosure.
//
// The old long page is gone: 部署默认's inline form merged into 当前默认模型 and
// its「更换」dialog; 服务商接入's per-provider forms became the cards and their
// dialogs; 模型列表 and 服务商列表 became the model chips and status badges on
// those cards.
/** Below this window width the settings card is 288px wide (390 viewport, 68px
 * rail, 16px page + card padding): a model name and its facts cannot share a
 * row, so the facts stack and `参数` becomes a 44×44 icon button. */
const MODELS_COMPACT_MAX_WINDOW_PX = 640;
/** The provider card's footer stacks the credential line above the actions
 * below this width (the card's prose and its buttons cannot share a row). */
const PROVIDER_ACTIONS_STACK_MAX_WINDOW_PX = 560;

/** The four model facts, in the design's two layouts: capability / price /
 * unit on three lines when the card is narrow, one wrapping line otherwise.
 * The wide line is segment texts (never one string), so the `每 1M tokens`
 * unit is its own shrinking-free box and cannot break between `每` and `1M`.
 * No `numberOfLines` — a fact is never clipped to make room. The text is
 * `typeScale.sm` (12px) because it is Chinese prose; only numbers and IDs may
 * drop to `key`/`xs`/`2xs`. */
function ModelFactsBlock(props: { facts: ModelFacts; testID?: string; hint?: boolean; title?: string }) {
  const compact = () => windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX;
  const factStyle = () => ({
    fontSize: typeScale.sm,
    lineHeight: Math.round(typeScale.sm * lineHeight.normal),
    color: color.mutedForeground,
  });
  return (
    <View
      testID={props.testID}
      style={{ flexDirection: "column", gap: space.xxs, minWidth: 0 }}
    >
      <If when={!!props.title}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
          {props.title ?? ""}
        </Text>
      </If>
      <If
        when={compact()}
        else={
          <View
            style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "baseline", columnGap: space.sm, rowGap: space.xxs, minWidth: 0 }}
          >
            <Text style={{ ...factStyle(), flexShrink: 0 }}>{`${props.facts.capability} ·`}</Text>
            <Text style={{ ...factStyle(), flexShrink: 0 }}>{props.facts.price}</Text>
            <If when={props.facts.unit !== ""}>
              {/* The separator belongs to the unit box: a wrapped line then
                  starts with “· （…）”, never an orphaned trailing “·”. */}
              <Text style={{ ...factStyle(), flexShrink: 0 }}>{`· （${props.facts.unit}）`}</Text>
            </If>
          </View>
        }
      >
        <View style={{ flexDirection: "column", gap: space.xxs, minWidth: 0 }}>
          <Text style={factStyle()}>{props.facts.capability}</Text>
          {/* Narrow layout: the unit is part of the price sentence, not a
              third block of its own. A lone “per 1M tokens” line read like an
              orphaned fact even though it only qualifies the price above. */}
          <Text style={factStyle()}>
            {props.facts.unit === "" ? props.facts.price : `${props.facts.price} · ${props.facts.unit}`}
          </Text>
        </View>
      </If>
      <If when={props.hint === true && props.facts.unknown}>
        <Text style={factStyle()}>{t("settings.models.facts.unknownHint")}</Text>
      </If>
    </View>
  );
}

/** The catalog card's fact chips: published values only, each label complete
 * on its own (layout separates them; no separator-joined sentence). */
function catalogFactItems(facts: ModelCatalogFacts | undefined): Array<{ key: string; label: string }> {
  if (!facts) return [];
  const items: Array<{ key: string; label: string }> = [];
  if (facts.contextWindow !== undefined) {
    items.push({ key: "context", label: t("model.catalog.context", { tokens: formatTokens(facts.contextWindow) }) });
  }
  if (facts.maxOutput !== undefined) {
    items.push({ key: "output", label: t("model.catalog.output", { tokens: formatTokens(facts.maxOutput) }) });
  }
  if (facts.toolCall === true) items.push({ key: "tools", label: t("model.facts.tools") });
  if (facts.inputModalities?.includes("image") === true) {
    items.push({ key: "image", label: t("model.facts.media.image") });
  }
  if (facts.pricing) items.push({ key: "price", label: priceSummary(facts.pricing) });
  return items;
}

/** The models.csv catalog match card (issue #669): one matched catalog model
 * with its creator mark, creator provider, match method and the 参考值 badge.
 * `result` is the lookup answer; `reference` marks an approximate match.
 * The card never writes the document: the screen's explicit apply action does. */
function CatalogMatchCard(props: {
  result: ModelCatalogLookupResult;
  testID?: string;
  size?: "sm" | "md";
}) {
  const facts = () => props.result.facts;
  const reference = () => catalogMatchIsReference(props.result);
  const providerId = () => props.result.providerId ?? props.result.iconName ?? "";
  return (
    <View
      testID={props.testID ?? "catalog-match-card"}
      style={{
        borderWidth: 1,
        borderColor: color.border,
        borderRadius: radius.md, ...corners(),
        padding: space.sm,
        gap: space.xs,
        backgroundColor: color.muted,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <ProviderLogo
          providerId={providerId()}
          size={props.size ?? "md"}
          testID={props.testID ? `${props.testID}-logo` : undefined}
        />
        <View style={{ flex: 1, minWidth: 0, gap: space.xxs }}>
          <Text
            testID={props.testID ? `${props.testID}-name` : "catalog-match-name"}
            style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}
          >
            {props.result.displayName || props.result.modelId}
          </Text>
          <Text
            testID={props.testID ? `${props.testID}-provider` : "catalog-match-provider"}
            style={{ fontSize: typeScale.xs, color: color.mutedForeground }}
          >
            {t("settings.models.catalog.provider", { provider: props.result.providerId ?? t("settings.models.catalog.iconMark") })}
          </Text>
        </View>
        <Badge
          testID={`${props.testID ?? "catalog-match"}-${reference() ? "reference" : "confirmed"}`}
          variant={reference() ? "warning" : "success"}
          label={reference() ? t("settings.models.catalog.reference") : t("settings.models.catalog.confirmed")}
        />
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>
        <Badge
          testID={props.testID ? `${props.testID}-matched-by` : undefined}
          variant="outline"
          label={catalogMatchedByLabel(props.result.matchedBy)}
        />
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          {props.result.modelId}
        </Text>
        <If when={!!props.result.iconName}>
          <Text
            testID={props.testID ? `${props.testID}-icon` : undefined}
            style={{ fontSize: typeScale.xs, color: color.mutedForeground }}
          >
            {t("settings.models.catalog.creatorMark")}
          </Text>
        </If>
      </View>
      <If when={!!facts()}>
        <View
          testID={props.testID ? `${props.testID}-facts` : undefined}
          style={{ flexDirection: "row", flexWrap: "wrap", columnGap: space.sm, rowGap: space.xxs }}
        >
          <Each of={catalogFactItems(facts())} key={(row) => row.key}>
            {(row) => (
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{row().label}</Text>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}

/** The page's first level: what is in force right now. */
function CurrentModelCard() {
  const selection = () => store.tenantSelection();
  const defaultModel = () =>
    store
      .models()
      .find(
        (model) =>
          model.modelId === selection()?.modelId &&
          (!selection()?.providerId || model.providerId === selection()?.providerId),
      );
  const providerName = () => {
    const current = selection();
    if (!current) return "";
    const draft = draftProviders().find((provider) => provider.id === current.providerId);
    if (draft) return providerNameOf(draft);
    const resolved = store.providers().find((provider) => provider.providerId === current.providerId);
    if (resolved) return providerDisplayName(resolved);
    return current.providerId ? displayNameOf(current.providerId) : t("settings.models.providerUnspecified");
  };
  const actions = () => (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
      <Button
        testID="settings-change-default"
        variant="default"
        size="sm"
        label={t("settings.models.change")}
        accessibilityLabel={t("settings.models.changeA11y")}
        onPress={openReplaceDialog}
        style={touchStyle()}
      />
      {/* `重新读取` is the failure recovery, not the normal data path:
          a save already re-reads the registry. */}
      <If when={!!store.settingsError()}>
        <Button
          testID="settings-refresh-models"
          variant="ghost"
          size="sm"
          icon="refresh"
          label={t("settings.models.reload")}
          accessibilityLabel={t("settings.models.reloadA11y")}
          onPress={() => void store.loadModelsPanel()}
          style={touchStyle()}
        />
      </If>
    </View>
  );
  return (
    <Card testID="settings-current">
      <CardHeader
        title={t("settings.models.current.title")}
        description={t("settings.models.current.description")}
        // 390: the action moves below the heading so the purpose sentence keeps
        // the card's full width (it used to split 在飞 across lines).
        action={windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX ? undefined : actions()}
      />
      <If when={windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX}>
        <View style={{ flexDirection: "row", justifyContent: "flex-end" }}>{actions()}</View>
      </If>
      <CardContent>
        <If when={store.settingsLoading() && !store.settings()}>
          <Skeleton lines={2} accessibilityLabel={t("settings.models.loading")} testID="settings-models-loading" />
        </If>
        <If when={!!store.settingsError()}>
          <ErrorBlock
            text={store.settingsError() ?? ""}
            onRetry={() => void store.loadModelsPanel()}
          />
        </If>
        <If when={!!store.settings()}>
          <If
            when={!!selection()}
            else={
              <View style={{ gap: space.xs }}>
                <Text
                  style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.warning }}
                >
                   {t("settings.models.empty.title")}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("settings.models.empty.body")}
                </Text>
              </View>
            }
          >
            <View style={{ gap: space.xs }}>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                <ProviderLogo
                  providerId={selection()?.providerId}
                  size="md"
                  testID="settings-default-provider-logo"
                  terminalFallback={{ name: "brain", size: iconSize.sm, tint: color.brand }}
                />
                <Text
                  testID="settings-default-provider"
                  style={{ fontSize: typeScale.sm, color: color.mutedForeground }}
                >
                  {providerName()}
                </Text>
              </View>
              <Text
                testID="settings-default-model"
                style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}
              >
                {selectionDisplay(selection())}
              </Text>
              <Text
                testID="settings-default-wire"
                style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}
              >
                {selectionLabel(selection())}
              </Text>
              <If when={!!defaultModel()}>
                <View style={{ gap: space.xs }}>
                  <ModelFactsBlock
                    facts={modelFactsLines(defaultModel())}
                    testID="settings-default-facts"
                  />
                  <If when={isFree(defaultModel()?.pricing)}>
                    <Badge variant="success" label={t("settings.models.free")} style={{ alignSelf: "flex-start" }} />
                  </If>
                </View>
              </If>
            </View>
          </If>
          <Separator />
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
            <Badge
              variant={store.settings()?.source === "stored" ? "info" : "secondary"}
              label={store.settings()?.source === "stored" ? t("settings.models.source.stored") : t("settings.models.source.deployment")}
            />
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {t("settings.models.revision", { revision: store.settings()?.revision ?? 0 })}
            </Text>
          </View>
        </If>
      </CardContent>
    </Card>
  );
}

/** The one place a rejected save (or a conflict) is explained, so the dialogs
 * and the advanced editor say the same thing. */
function SaveFeedback() {
  return (
    <>
      <If when={saveAttempted() && store.settingsIssues().length > 0}>
        <Notice tone="danger" title={t("settings.models.save.rejected")} testID="settings-save-issues">
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.danger }}>
            {t("settings.models.save.rejectedCount", { count: store.settingsIssues().length })}
          </Text>
          <IssueList issues={() => store.settingsIssues()} />
        </Notice>
      </If>
      <If when={saveAttempted() && store.settingsConflict() !== null}>
        <Notice tone="warning" title={t("settings.models.save.conflictTitle")} testID="settings-save-conflict">
          <Text
            style={{
              fontSize: typeScale.sm,
              lineHeight: Math.round(typeScale.sm * lineHeight.normal),
              color: color.foreground,
            }}
          >
            {t("settings.models.save.conflictBody")}
          </Text>
          <View style={{ flexDirection: "row" }}>
            <Button
              variant="outline"
              size="sm"
              label={t("settings.models.save.conflictRefresh")}
              onPress={() => {
                rawDirty.set(false);
                void store.loadModelsPanel();
              }}
            />
          </View>
        </Notice>
      </If>
      <If when={saveAttempted() && !!saveFailure()}>
        <Notice tone="danger" title={t("settings.models.save.failed")} testID="settings-save-failure">
          <Text
            style={{
              fontSize: typeScale.sm,
              lineHeight: Math.round(typeScale.sm * lineHeight.normal),
              color: color.foreground,
            }}
          >
            {saveFailure() ?? ""}
          </Text>
        </Notice>
      </If>
    </>
  );
}

// ---- the dialogs' actions -------------------------------------------------

const closeProviderEditor = () => {
  providerEditorMode.set("closed");
  editingProviderId.set("");
  editorDocumentError.set(null);
  editorIdError.set(null);
  editorBaseUrlError.set(null);
  editorCredentialError.set(null);
  confirmDeleteProvider.set(false);
  editorDirectCredential.set("");
  editorCredentialPreview.set(null);
  editorLogoFileId.set("");
  editorLogoBusy.set(false);
  editorLogoError.set(null);
  editorLogoPicked.set("");
  editorLogoPickerOpen.set(false);
  editorLogoPickerQuery.set("");
  editorNoKey.set(false);
  editorCatalogConfigs.set({});
  editorCredentialMode.set("service-key");
  editorCredentialKind.set("env");
  saveFailure.set(null);
  saveAttempted.set(false);
};

/** Seed the credential control from the document. A stored provider_<id>
 * secret is the service-key path; every other reference is the explicit
 * reference path. With no secret box, a new provider starts on reference. */
const seedCredentialControl = (raw: string, providerId: string) => {
  const parts = parseCredentialReference(raw);
  if (parts?.kind === "secret" && parts.name === providerCredentialSecretName(providerId)) {
    editorCredentialMode.set("service-key");
    editorCredentialKind.set("secret");
    return;
  }
  if (parts) {
    editorCredentialMode.set("reference");
    editorCredentialKind.set(parts.kind);
    return;
  }
  editorCredentialMode.set(store.secretsAvailable() ? "service-key" : "reference");
  editorCredentialKind.set("env");
};

const seedEditor = (provider: DraftProvider) => {
  providerEditorMode.set("edit");
  editingProviderId.set(provider.id);
  editorId.set(provider.id);
  editorName.set(provider.name);
  editorApiType.set(provider.apiType || "openai-chat-completions");
  editorBaseUrl.set(provider.baseUrl);
  editorCredential.set(provider.credential);
  editorNoKey.set(provider.noKey);
  seedCredentialControl(provider.credential, provider.id);
  editorModelIds.set([...provider.modelIds]);
  editorModelInput.set("");
  editorIdError.set(null);
  editorBaseUrlError.set(null);
  editorCredentialError.set(null);
  editorDocumentError.set(null);
  editorDirectCredential.set("");
  editorCredentialPreview.set(store.providerCredentialPreview(provider.id) ?? null);
  editorLogoFileId.set(provider.logoFileId);
  editorLogoBusy.set(false);
  editorLogoError.set(null);
  editorLogoPicked.set("");
  editorLogoPickerOpen.set(false);
  editorLogoPickerQuery.set("");
  editorCatalogConfigs.set({});
  saveFailure.set(null);
  saveAttempted.set(false);
};

/** Environment names already used by the document, for the reference
 * completion. Env names cannot be enumerated from the server, so this is an
 * assist; the reader can still type any name. */
const editorEnvSuggestions = () => {
  const names = new Set<string>();
  for (const provider of draftProviders()) {
    const parts = parseCredentialReference(provider.credential);
    if (parts?.kind === "env") names.add(parts.name);
  }
  return [...names];
};

/** Tenant secret names plus the provider's derived secret, for the reference
 * completion. A name that is not in this list can still be typed; the server
 * decides whether it resolves. */
const editorSecretSuggestions = () => {
  const names = new Set(store.secrets().map((secret) => secret.name));
  const id = editorId().trim();
  if (id) names.add(providerCredentialSecretName(id));
  for (const provider of draftProviders()) {
    const parts = parseCredentialReference(provider.credential);
    if (parts?.kind === "secret") names.add(parts.name);
  }
  return [...names];
};

/** The add flow's completion sources: the document's env/secret names plus the
 * secret the server would mint for THIS provider id. */
const providerAddEnvSuggestions = (): string[] => editorEnvSuggestions();
const providerAddSecretSuggestions = (): string[] => {
  const names = new Set(store.secrets().map((secret) => secret.name));
  const id = providerAddId().trim();
  if (id) names.add(providerCredentialSecretName(id));
  for (const provider of draftProviders()) {
    const parts = parseCredentialReference(provider.credential);
    if (parts?.kind === "secret") names.add(parts.name);
  }
  return [...names];
};

const openProviderEditor = (providerId: string) => {
  void store.loadSecrets();
  const provider = draftProviders().find((row) => row.id === providerId);
  if (provider) seedEditor(provider);
};

const addEditorModel = () => {
  const value = editorModelInput().trim();
  if (!value) return;
  if (!editorModelIds().includes(value)) editorModelIds.set([...editorModelIds(), value]);
  editorModelInput.set("");
};

const removeEditorModel = (modelId: string) => {
  editorModelIds.set(editorModelIds().filter((row) => row !== modelId));
  const configs = { ...editorCatalogConfigs() };
  delete configs[modelId];
  editorCatalogConfigs.set(configs);
};

/** Apply one catalog match to the provider editor's draft: adds the matched
 * model to the list and queues its ready config as an exact providerModelRules
 * entry for this dialog's save. Nothing is saved until "保存并生效". */
const applyCatalogToProviderEditor = (result: ModelCatalogLookupResult) => {
  const config = catalogRuleConfig(result);
  if (!config || !result.matched) return;
  const modelId = result.modelId || result.query;
  if (!modelId) return;
  if (!editorModelIds().includes(modelId)) editorModelIds.set([...editorModelIds(), modelId]);
  editorCatalogConfigs.set({ ...editorCatalogConfigs(), [modelId]: config });
  editorModelInput.set("");
  editorIdError.set(null);
};

/**「从服务端拉取模型」: runs the existing provider probe
 * (POST /v1/providers/{id}/test, through the server's own credential
 * resolution) and merges its live line-up into the editor's list — deduped,
 * appended after the configured ids, nothing removed. A provider that is not
 * saved yet has no id the server knows, so the editor asks the reader to save
 * first instead of inventing a draft endpoint. */
const discoverEditorModels = async () => {
  const id = editorId().trim();
  if (!id) {
    editorModelInput.set("");
    editorIdError.set(t("settings.models.probe.needIdSaved"));
    return;
  }
  const configured = new Set(draftProviders().map((row) => row.id));
  if (!configured.has(id)) {
    editorIdError.set(t("settings.models.probe.needSaved"));
    return;
  }
  const probe = await store.probeProvider(id);
  if (!probe) {
    editorIdError.set(
      t("settings.models.probe.incomplete", { message: store.probeError()?.message ?? t("settings.models.probe.noAnswer") }),
    );
    return;
  }
  if (!probe.ok) {
    editorIdError.set(
      probe.error?.trim()
        ? t("settings.models.probe.failedWith", { status: probeStatusLabel(probe.status), error: probe.error })
        : t("settings.models.probe.failed", { status: probeStatusLabel(probe.status) }),
    );
    return;
  }
  const merged = mergeLiveModels(editorModelIds(), probe.models ?? []);
  editorModelIds.set(merged.models);
  if (merged.added.length === 0) {
    editorIdError.set(t("settings.models.probe.noNew"));
  } else {
    editorIdError.set(null);
    store.flash({
      tone: "success",
      text: tCount("settings.models.probe.merged", "settings.models.probe.mergedOne", merged.added.length, { latency: probe.latencyMs ?? 0 }),
    });
  }
};

/** The probe's status in the reader's words (never a raw token as the whole
 * sentence). */
const probeStatusLabel = (status: string): string => {
  switch (status) {
    case "ready":
      return t("settings.models.probe.status.ready");
    case "needs_auth":
      return t("settings.models.probe.status.needsAuth");
    case "unreachable":
      return t("settings.models.probe.status.unreachable");
    case "invalid_config":
      return t("settings.models.probe.status.invalidConfig");
    default:
      return status || t("settings.models.probe.status.unknown");
  }
};

// ---- the per-model metadata editor's actions -----------------------------

const openModelEditor = (providerId: string, modelId: string) => {
  // Seed from the resolved settings view (ProviderViews): it carries every
  // member model, including the ones /v1/models omits for an unresolved
  // credential or a disabled model. The executable registry is only a fallback
  // for a panel whose settings view failed to load.
  const model = resolvedModelOf(store.providers(), providerId, modelId) ??
    store.models().find((row) => row.providerId === providerId && row.modelId === modelId);
  const metadata = editorSeed(metadataOf(model));
  modelEditorProviderId.set(providerId);
  modelEditorModelId.set(modelId);
  modelEditorFamily.set(metadata.providerType ?? "inherit");
  modelEditorContextWindow.set(metadata.contextWindow !== undefined ? String(metadata.contextWindow) : "");
  modelEditorMaxOutput.set(metadata.maxOutputTokens !== undefined ? String(metadata.maxOutputTokens) : "");
  modelEditorInputs.set({
    text: metadata.inputFormat.text === true,
    image: metadata.inputFormat.image === true,
    video: metadata.inputFormat.video === true,
    audio: metadata.inputFormat.audio === true,
    pdf: metadata.inputFormat.pdf === true,
  });
  modelEditorOutputs.set({
    text: metadata.outputFormat.text === true,
    image: metadata.outputFormat.image === true,
    video: metadata.outputFormat.video === true,
    audio: metadata.outputFormat.audio === true,
  });
  modelEditorReasoningLevels.set(metadata.reasoningLevels ?? []);
  modelEditorReasoningMap.set(metadata.reasoningLevelMap ?? {});
  modelEditorToolCall.set(metadata.supportsToolCall === true);
  modelEditorJsonSchema.set(metadata.supportsJsonSchemaOutput === true);
  modelEditorWebSearch.set(metadata.supportsNativeWebSearch === true);
  const pricing = metadata.pricing;
  modelEditorCurrency.set(pricing?.currency ?? "");
  modelEditorInputPrice.set(pricing?.input !== undefined ? String(pricing.input) : "");
  modelEditorOutputPrice.set(pricing?.output !== undefined ? String(pricing.output) : "");
  modelEditorCacheRead.set(pricing?.cacheRead !== undefined ? String(pricing.cacheRead) : "");
  modelEditorCacheWrite.set(pricing?.cacheWrite !== undefined ? String(pricing.cacheWrite) : "");
  modelEditorFree.set(pricing?.free === true);
  modelEditorNotes.set(pricing?.notes ?? "");
  modelEditorBaseline.set(metadata);
  modelEditorTaxonomy.set(metadata.taxonomy ? { ...metadata.taxonomy } : undefined);
  modelEditorCatalogApplied.set(null);
  modelEditorError.set(null);
  modelAdvancedOpen.set(false);
  modelEditorOpen.set(true);
};

const closeModelEditor = () => {
  modelEditorOpen.set(false);
  modelAdvancedOpen.set(false);
  modelEditorError.set(null);
  modelEditorCatalogApplied.set(null);
};

/** Apply one catalog match to the open dialog's draft. Only the fields the
 * catalog published are written; the baseline stays the facts the form opened
 * with, so save still writes exactly what changed and an untouched dialog
 * remains a no-op. Nothing is saved to the document here. */
const applyCatalogToModelEditor = (result: ModelCatalogLookupResult) => {
  const draft = catalogMetadataFromMatch(result);
  if (draft.providerType !== undefined) modelEditorFamily.set(draft.providerType);
  if (draft.contextWindow !== undefined) modelEditorContextWindow.set(String(draft.contextWindow));
  if (draft.maxOutputTokens !== undefined) modelEditorMaxOutput.set(String(draft.maxOutputTokens));
  if (draft.inputFormat) {
    modelEditorInputs.set({
      ...modelEditorInputs(),
      text: draft.inputFormat.text === true,
      image: draft.inputFormat.image === true,
      video: draft.inputFormat.video === true,
      audio: draft.inputFormat.audio === true,
      pdf: draft.inputFormat.pdf === true,
    });
  }
  if (draft.outputFormat) {
    modelEditorOutputs.set({
      ...modelEditorOutputs(),
      text: draft.outputFormat.text === true,
      image: draft.outputFormat.image === true,
      video: draft.outputFormat.video === true,
      audio: draft.outputFormat.audio === true,
    });
  }
  if (draft.supportsToolCall !== undefined) modelEditorToolCall.set(draft.supportsToolCall === true);
  if (draft.supportsJsonSchemaOutput !== undefined) modelEditorJsonSchema.set(draft.supportsJsonSchemaOutput === true);
  if (draft.supportsNativeWebSearch !== undefined) modelEditorWebSearch.set(draft.supportsNativeWebSearch === true);
  if (draft.reasoningLevels) {
    modelEditorReasoningLevels.set(draft.reasoningLevels);
    modelEditorReasoningMap.set(draft.reasoningLevelMap ?? {});
  }
  if (draft.pricing) {
    modelEditorCurrency.set(draft.pricing.currency ?? "");
    modelEditorInputPrice.set(draft.pricing.input !== undefined ? String(draft.pricing.input) : "");
    modelEditorOutputPrice.set(draft.pricing.output !== undefined ? String(draft.pricing.output) : "");
    modelEditorCacheRead.set(draft.pricing.cacheRead !== undefined ? String(draft.pricing.cacheRead) : "");
    modelEditorCacheWrite.set(draft.pricing.cacheWrite !== undefined ? String(draft.pricing.cacheWrite) : "");
    modelEditorFree.set(draft.pricing.free === true);
    modelEditorNotes.set(draft.pricing.notes ?? "");
  }
  if (draft.taxonomy) {
    modelEditorTaxonomy.set({ ...draft.taxonomy });
  }
  modelEditorCatalogApplied.set({ reference: catalogMatchIsReference(result) });
};

/** A price input: blank → undefined (未声明); a non-number or negative → an
 * error sentence (the server would refuse it too, but the dialog must say why
 * before a round trip). */
const priceField = (raw: string, label: string): { value?: number; error?: string } => {
  const text = raw.trim();
  if (!text) return {};
  const value = Number(text);
  if (!Number.isFinite(value) || value < 0) {
    return { error: `${label}必须是非负数字（每 1M tokens）` };
  }
  return { value };
};

const saveModelMetadata = async () => {
  modelEditorError.set(null);
  const providerId = modelEditorProviderId();
  const modelId = modelEditorModelId();
  if (!providerId || !modelId) {
    modelEditorError.set("没有选定的模型");
    return;
  }
  const context = modelEditorContextWindow().trim()
    ? Number(modelEditorContextWindow().trim())
    : undefined;
  if (context !== undefined && (!Number.isFinite(context) || context <= 0)) {
    modelEditorError.set("上下文窗口必须是大于 0 的整数（tokens）");
    return;
  }
  const maxOutput = modelEditorMaxOutput().trim() ? Number(modelEditorMaxOutput().trim()) : undefined;
  if (maxOutput !== undefined && (!Number.isFinite(maxOutput) || maxOutput <= 0)) {
    modelEditorError.set("最大输出必须是大于 0 的整数（tokens）");
    return;
  }
  const prices = {
    input: priceField(modelEditorInputPrice(), "输入价格"),
    output: priceField(modelEditorOutputPrice(), "输出价格"),
    cacheRead: priceField(modelEditorCacheRead(), "缓存读取价格"),
    cacheWrite: priceField(modelEditorCacheWrite(), "缓存写入价格"),
  };
  for (const field of Object.values(prices)) {
    if (field.error) {
      modelEditorError.set(field.error);
      return;
    }
  }
  const currency = modelEditorCurrency().trim();
  if (currency && !/^[A-Z]{3}$/.test(currency)) {
    modelEditorError.set("币种必须是三位大写字母代码（例如 USD）");
    return;
  }
  const hasAnyPrice =
    prices.input.value !== undefined ||
    prices.output.value !== undefined ||
    prices.cacheRead.value !== undefined ||
    prices.cacheWrite.value !== undefined ||
    modelEditorFree() ||
    modelEditorNotes().trim() !== "" ||
    currency !== "";
  const reasoningLevels = normalizeReasoningLevels(modelEditorReasoningLevels());
  const metadata: ModelMetadata = {
    providerType: modelEditorFamily() === "inherit" ? undefined : modelEditorFamily(),
    contextWindow: context,
    maxOutputTokens: maxOutput,
    inputFormat: modelEditorInputs(),
    outputFormat: modelEditorOutputs(),
    supportsToolCall: modelEditorToolCall(),
    supportsJsonSchemaOutput: modelEditorJsonSchema(),
    supportsNativeWebSearch: modelEditorWebSearch(),
    reasoningLevels,
    reasoningLevelMap: modelEditorReasoningMap(),
    taxonomy: modelEditorTaxonomy(),
    pricing: hasAnyPrice
      ? {
          currency: currency || undefined,
          input: prices.input.value,
          output: prices.output.value,
          cacheRead: prices.cacheRead.value,
          cacheWrite: prices.cacheWrite.value,
          free: modelEditorFree() ? true : undefined,
          notes: modelEditorNotes().trim() || undefined,
        }
      : undefined,
  };
  // Only what the reader changed relative to the facts the form showed is
  // written. A blank field whose resolved value existed is a clear (null under
  // merge patch); a field the resolved view never showed stays absent. An
  // untouched save is therefore a no-op, which is what keeps the dialog from
  // overwriting capabilities it could not display.
  const patch = metadataEditPatch(modelEditorBaseline(), metadata);
  if (Object.keys(patch).length === 0) {
    closeModelEditor();
    return;
  }
  const candidate = currentDocument();
  if (!candidate.document) {
    modelEditorError.set(candidate.error ?? "配置不是合法的 JSON，先到「高级」修复原始文档。");
    return;
  }
  const document = applyModelMetadata(candidate.document, providerId, modelId, patch);
  const ok = await saveCandidate(document);
  if (ok) closeModelEditor();
};

const saveProvider = async () => {
  editorIdError.set(null);
  editorBaseUrlError.set(null);
  editorCredentialError.set(null);
  editorDocumentError.set(null);
  saveFailure.set(null);
  const isNew = providerEditorMode() === "new";
  const originalId = editingProviderId();
  const id = editorId().trim();
  const baseUrl = editorBaseUrl().trim();
  const credential = editorCredential().trim();
  const directCredential = editorDirectCredential();
  const noKey = editorNoKey();
  // A disabled secret box cannot save a service key; the control falls back to
  // the explicit reference mode even if the availability view arrived late.
  const credentialMode = store.secretsAvailable() ? editorCredentialMode() : "reference";
  let invalid = false;
  if (!id) {
    editorIdError.set("给这个 Provider 一个 id，例如 s2api。");
    invalid = true;
  } else if (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(id)) {
    editorIdError.set("id 只能包含字母、数字、点、下划线和连字符。");
    invalid = true;
  } else if (isNew && draftProviders().some((provider) => provider.id === id)) {
    editorIdError.set("这个 id 已经被另一个 Provider 使用。");
    invalid = true;
  }
  if (!baseUrl) {
    editorBaseUrlError.set("服务地址不能为空，例如 https://api.example.com/v1。");
    invalid = true;
  } else if (!/^https?:\/\/[^\s]+$/i.test(baseUrl)) {
    editorBaseUrlError.set("服务地址必须以 http:// 或 https:// 开头，且不含空白。");
    invalid = true;
  }
  // `access.type: "none"` declares a local, credential-free service; the
  // credential controls are hidden and neither a key nor a reference is
  // required. Every other provider still needs one.
  const derivedServiceRef = `secret:${providerCredentialSecretName(id)}`;
  const existingServiceRef = credential === derivedServiceRef;
  if (!noKey && credentialMode === "reference") {
    const referenceError = credentialReferenceError(credential);
    if (referenceError) {
      editorCredentialError.set(referenceError);
      invalid = true;
    }
  } else if (!noKey && !directCredential.trim() && !editorCredentialPreview() && !existingServiceRef) {
    editorCredentialError.set(
      store.secretsAvailable()
        ? "请粘贴服务密钥，或切换到「凭据引用」。"
        : "服务端尚未启用密钥存储；请切换到「凭据引用」，或联系管理员启用后重启。",
    );
    invalid = true;
  }
  if (invalid) return;

  // The service-key value is written to the encrypted tenant secret store
  // first, under the provider's stable name; the document then carries only the
  // reference the server answered. A blank field leaves the stored credential
  // alone (the input is one-shot and cleared after a successful write).
  let directRef: string | null = null;
  if (credentialMode === "service-key" && directCredential.trim()) {
    const saved = await store.saveProviderCredential(id, directCredential.trim());
    if (!saved) {
      editorCredentialError.set(
        `服务密钥没有保存：${store.credentialError()?.message ?? "未知原因"}`,
      );
      return;
    }
    directRef = saved.secretRef;
    editorCredentialPreview.set(saved.preview);
    editorDirectCredential.set("");
  }

  const candidate = currentDocument();
  if (!candidate.document) {
    editorDocumentError.set(candidate.error ?? "配置不是合法的 JSON，先到「高级」修复原始文档。");
    return;
  }
  const document = candidate.document;
  const rows = Array.isArray(document.providers) ? [...document.providers] : [];
  const index = rows.findIndex((raw) => asRecord(raw).id === originalId);
  const provider: Record<string, unknown> = index >= 0 ? { ...asRecord(rows[index]) } : { id };
  provider.id = id;
  if (editorName().trim()) provider.name = editorName().trim();
  else delete provider.name;
  provider.api = { ...asRecord(provider.api), type: editorApiType(), baseUrl };
  const access = { ...asRecord(provider.access) };
  if (noKey) {
    access.type = "none";
    delete access.env;
    delete access.ref;
  } else {
    access.type = "api-key";
    if (credentialMode === "reference") {
      applyCredential(access, credential);
    } else if (directRef) {
      // The just-written reference wins: a direct paste is the reader saying
      // "use this key now". The literal is not in `directRef` — it is a
      // `secret:NAME` reference the server minted.
      access.ref = directRef;
      delete access.env;
    } else if (editorCredentialPreview() || existingServiceRef) {
      // A stored service key keeps its derived reference; a hidden reference
      // draft from the other mode is never written here.
      access.ref = derivedServiceRef;
      delete access.env;
    }
  }
  provider.access = access;
  provider.modelIds = editorModelIds().map((modelId) => modelId.trim()).filter(Boolean);
  // Only the reference is persisted: the bytes are the platform blob store's
  // (the same pipeline as a project logo / Bot avatar). Removing the mark
  // deletes the key, so the builtin vendor mark applies again.
  const withLogo = withProviderLogo(provider, editorLogoFileId());
  if (index >= 0) rows[index] = withLogo;
  else rows.push(withLogo);
  document.providers = rows;
  // The exact rules the reader explicitly applied in this dialog's catalog
  // card: written only now, on save, and only for models still in the list.
  const savedModelIds = new Set((Array.isArray(provider.modelIds) ? provider.modelIds : []).map(String));
  for (const [modelId, config] of Object.entries(editorCatalogConfigs())) {
    if (savedModelIds.has(modelId)) applyModelMetadata(document, id, modelId, config);
  }
  if (originalId && originalId !== id) {
    const selection = asRecord(document.selection);
    if (selection.providerId === originalId) document.selection = { ...selection, providerId: id };
  }
  // An empty deployment has no default yet; the first provider that declares a
  // model becomes it, so "add a provider" alone leads to a working state. A
  // valid existing selection is never touched.
  const currentSelection = asRecord(document.selection);
  const selectionValid =
    typeof currentSelection.modelId === "string" &&
    currentSelection.modelId.length > 0 &&
    rows.some((raw) => {
      const row = asRecord(raw);
      return (
        row.id === currentSelection.providerId &&
        Array.isArray(row.modelIds) &&
        row.modelIds.map(String).includes(String(currentSelection.modelId))
      );
    });
  if (!selectionValid) {
    const modelIds = Array.isArray(provider.modelIds) ? provider.modelIds.map(String) : [];
    if (modelIds.length > 0) document.selection = { providerId: id, modelId: modelIds[0] };
  }
  const ok = await saveCandidate(document);
  if (ok) closeProviderEditor();
};

const deleteProvider = async () => {
  confirmDeleteProvider.set(false);
  const id = editingProviderId();
  const candidate = currentDocument();
  if (!candidate.document) {
    editorDocumentError.set(candidate.error ?? "配置不是合法的 JSON，先到「高级」修复原始文档。");
    return;
  }
  const document = candidate.document;
  const rows = (Array.isArray(document.providers) ? document.providers : []).filter(
    (raw) => asRecord(raw).id !== id,
  );
  document.providers = rows;
  const selection = asRecord(document.selection);
  if (selection.providerId === id) {
    const next = rows
      .map(asRecord)
      .find((row) => Array.isArray(row.modelIds) && row.modelIds.length > 0);
    if (next) {
      document.selection = { providerId: next.id, modelId: String((next.modelIds as unknown[])[0]) };
    } else {
      delete document.selection;
    }
  }
  const ok = await saveCandidate(document);
  if (ok) closeProviderEditor();
};

const openReplaceDialog = () => {
  const current = store.tenantSelection();
  const providers = draftProviders();
  const chosen = providers.find((provider) => provider.id === current?.providerId) ?? providers[0];
  const modelId =
    chosen && current && chosen.modelIds.includes(current.modelId)
      ? current.modelId
      : chosen?.modelIds[0];
  replaceProviderId.set(chosen?.id ?? null);
  replaceModelId.set(modelId ?? null);
  replaceReasoning.set(current?.reasoningLevel ?? "");
  replaceError.set(null);
  saveFailure.set(null);
  saveAttempted.set(false);
  replaceOpen.set(true);
};

const chooseReplaceProvider = (providerId: string) => {
  replaceProviderId.set(providerId);
  const provider = draftProviders().find((row) => row.id === providerId);
  const modelId = provider?.modelIds[0] ?? null;
  replaceModelId.set(modelId);
  const resolved = store
    .models()
    .find((model) => model.providerId === providerId && model.modelId === modelId);
  replaceReasoning.set(
    resolved ? defaultReasoningFor(resolved, store.tenantSelection()) ?? "" : "",
  );
  replaceError.set(null);
};

const chooseReplaceModel = (modelId: string) => {
  replaceModelId.set(modelId);
  const providerId = replaceProviderId();
  const resolved = store
    .models()
    .find((model) => model.providerId === providerId && model.modelId === modelId);
  replaceReasoning.set(
    resolved ? defaultReasoningFor(resolved, store.tenantSelection()) ?? "" : "",
  );
  replaceError.set(null);
};

const saveReplacement = async () => {
  replaceError.set(null);
  const providerId = replaceProviderId();
  const modelId = replaceModelId();
  if (!providerId || !modelId) {
    replaceError.set("先选择服务商与模型。");
    return;
  }
  const candidate = currentDocument();
  if (!candidate.document) {
    replaceError.set(candidate.error ?? "配置不是合法的 JSON");
    return;
  }
  const selection: Record<string, unknown> = { providerId, modelId };
  if (replaceReasoning()) selection.reasoningLevel = replaceReasoning();
  candidate.document.selection = selection;
  const ok = await saveCandidate(candidate.document);
  if (ok) replaceOpen.set(false);
};

// ---- the first level: provider cards --------------------------------------

function ProviderCard(props: { provider: () => DraftProvider }) {
  const status = () => providerStatusOf(props.provider());
  const resolved = () =>
    store.providers().find((provider) => provider.providerId === props.provider().id);
  const wire = () => {
    const provider = props.provider();
    const protocol = protocolLabel(provider.apiType) || t("settings.models.protocol.unset");
    return provider.baseUrl
      ? `${protocol} · ${provider.baseUrl}`
      : `${protocol} · ${t("settings.models.baseUrl.unset")}`;
  };
  // The card's facts come from the resolved settings view, which keeps every
  // member model. /v1/models omits a model whose credential does not resolve or
  // which is disabled; reading only it would print 未声明 for facts the server
  // did resolve and then seed the editor blank.
  const resolvedModel = (modelId: string) =>
    resolvedModelOf(store.providers(), props.provider().id, modelId) ??
    store.models().find((model) => model.providerId === props.provider().id && model.modelId === modelId);
  return (
    <Card
      testID={`provider-card-${props.provider().id}`}
      accessibilityLabel={`Provider ${providerNameOf(props.provider())}`}
    >
      <CardHeader
        leading={
          <ProviderLogo
            providerId={props.provider().id}
            logoFileId={props.provider().logoFileId}
            size="lg"
            testID={`provider-logo-${props.provider().id}`}
          />
        }
        title={providerNameOf(props.provider())}
        description={wire()}
        action={
          <Badge
            testID={`provider-status-${props.provider().id}`}
            variant={status().variant}
            label={status().label}
          />
        }
      />
      <CardContent>
        <View style={{ gap: space.xs }}>
          {/* The reason a provider is unusable belongs to the provider, once,
              before the model list (a per-row repeat would drown the facts). */}
          <IssueList issues={() => resolved()?.issues ?? []} availability />
          <If when={props.provider().modelIds.length === 0}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("settings.models.noModels")}</Text>
          </If>
          <Each of={props.provider().modelIds} key={(modelId) => modelId}>
            {(modelId) => (
              <View
                testID={`provider-model-row-${props.provider().id}-${modelId()}`}
                style={{
                  // 1280 keeps name + facts + 参数 on one row (§2.4); 390
                  // stacks the three-line facts under the name.
                  flexDirection: windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX ? "column" : "row",
                  alignItems: windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX ? "stretch" : "center",
                  gap: space.md,
                  flexWrap: "wrap",
                  minWidth: 0,
                  paddingVertical: space.xs,
                }}
              >
                <View
                  style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minWidth: 0, flexShrink: 1 }}
                >
                  <Text
                    testID={`provider-model-${props.provider().id}-${modelId()}`}
                    style={{
                      // flexGrow (not `flex`, whose 0 basis would collapse the
                      // name at desktop widths): shrink for long names, fill
                      // the row only on the phone.
                      flexGrow: windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX ? 1 : 0,
                      flexShrink: 1,
                      flexBasis: "auto",
                      minWidth: 0,
                      fontSize: typeScale.base,
                      fontWeight: weight.semibold,
                      color: color.foreground,
                      numberOfLines: 1,
                    }}
                  >
                    {displayNameOf(modelId())}
                  </Text>
                  <Badge
                    testID={`provider-model-state-${props.provider().id}-${modelId()}`}
                    variant={
                      modelAvailability(resolvedModel(modelId()), resolved()).variant
                    }
                    label={availabilityLabel(modelAvailability(resolvedModel(modelId()), resolved()).label)}
                    accessibilityLabel={
                      modelAvailability(resolvedModel(modelId()), resolved()).reason ??
                      availabilityLabel(modelAvailability(resolvedModel(modelId()), resolved()).label)
                    }
                    style={{ flexShrink: 0 }}
                  />
                  <If when={isFree(resolvedModel(modelId())?.pricing)}>
                    <Badge
                      testID={`provider-model-free-${props.provider().id}-${modelId()}`}
                      variant="success"
                      label={t("settings.models.free")}
                      style={{ flexShrink: 0 }}
                    />
                  </If>
                  <If when={windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX}>
                    <Button
                      testID={`provider-model-edit-${props.provider().id}-${modelId()}`}
                      variant="ghost"
                      size="icon"
                      icon="tool"
                      accessibilityLabel={t("settings.models.editModelA11y", { name: displayNameOf(modelId()) })}
                      onPress={() => openModelEditor(props.provider().id, modelId())}
                      style={touchSquare()}
                    />
                  </If>
                </View>
                <View
                  style={{
                    flex: windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX ? undefined : 1,
                    minWidth: windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX ? 0 : column.rail,
                    flexShrink: 1,
                  }}
                >
                  <ModelFactsBlock
                    facts={modelFactsLines(resolvedModel(modelId()))}
                    testID={`provider-model-facts-${props.provider().id}-${modelId()}`}
                    hint
                  />
                </View>
                <If when={windowSize().width >= MODELS_COMPACT_MAX_WINDOW_PX}>
                  <Button
                    testID={`provider-model-edit-${props.provider().id}-${modelId()}`}
                    variant="ghost"
                    size="sm"
                    icon="tool"
                    label={t("settings.models.parameters")}
                    accessibilityLabel={t("settings.models.editModelA11y", { name: displayNameOf(modelId()) })}
                    onPress={() => openModelEditor(props.provider().id, modelId())}
                    style={touchStyle()}
                  />
                </If>
              </View>
            )}
          </Each>
        </View>
      </CardContent>
      <If
        when={windowSize().width < PROVIDER_ACTIONS_STACK_MAX_WINDOW_PX}
        else={
          <CardFooter>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap", flex: 1, minWidth: 0 }}>
              <Text
                style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}
              >
                {props.provider().noKey
                  ? t("settings.models.credential.none")
                  : props.provider().credential
                    ? credentialReferenceDisplay(props.provider().credential)
                    : t("settings.models.credential.unset")}
              </Text>
              <If when={!!store.providerCredentialPreview(props.provider().id)}>
                <Text
                  testID={`provider-credential-preview-${props.provider().id}`}
                  style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}
                >
                  {`· ${store.providerCredentialPreview(props.provider().id) ?? ""}`}
                </Text>
              </If>
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexShrink: 0 }}>
              <Button
                testID={`provider-copy-${props.provider().id}`}
                variant="ghost"
                size="sm"
                icon="copy"
                label={t("settings.models.copy")}
                accessibilityLabel={`复制 ${providerNameOf(props.provider())}`}
                onPress={() => openAddProvider("copy", props.provider().id)}
                style={touchStyle()}
              />
              <Button
                testID={`provider-configure-${props.provider().id}`}
                variant="outline"
                size="sm"
                label={t("settings.models.configure")}
                accessibilityLabel={`配置 ${providerNameOf(props.provider())}`}
                onPress={() => openProviderEditor(props.provider().id)}
                style={touchStyle()}
              />
            </View>
          </CardFooter>
        }
      >
        {/* 390: the credential fact gets its own row; the actions stay one
            non-wrapping, right-aligned cluster (配置 never orphans below a
            left-aligned row), and 复制 is an icon button with a 44px hit
            area (§2.5). */}
        <CardFooter style={{ flexDirection: "column", alignItems: "stretch", gap: space.xs }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap", minWidth: 0 }}>
            <Text
              style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}
            >
              {props.provider().noKey
                ? t("settings.models.credential.none")
                : props.provider().credential
                  ? credentialReferenceDisplay(props.provider().credential)
                  : t("settings.models.credential.unset")}
            </Text>
            <If when={!!store.providerCredentialPreview(props.provider().id)}>
              <Text
                testID={`provider-credential-preview-${props.provider().id}`}
                style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}
              >
                {`· ${store.providerCredentialPreview(props.provider().id) ?? ""}`}
              </Text>
            </If>
          </View>
          <View style={{ flexDirection: "row", alignItems: "center", justifyContent: "flex-end", gap: space.md }}>
            <Button
              testID={`provider-copy-${props.provider().id}`}
              variant="ghost"
              size="icon"
              icon="copy"
              accessibilityLabel={`复制 ${providerNameOf(props.provider())}`}
              onPress={() => openAddProvider("copy", props.provider().id)}
              style={touchSquare()}
            />
            <Button
              testID={`provider-configure-${props.provider().id}`}
              variant="outline"
              size="sm"
              label={t("settings.models.configure")}
              accessibilityLabel={`配置 ${providerNameOf(props.provider())}`}
              onPress={() => openProviderEditor(props.provider().id)}
              style={touchStyle()}
            />
          </View>
        </CardFooter>
      </If>
    </Card>
  );
}

function ProvidersSection() {
  const providers = () => draftProviders();
  const loading = () =>
    (store.settingsLoading() && !store.settings()) ||
    (!store.registryLoaded() && !store.providersError() && !store.modelsError());
  return (
    <View style={{ gap: space.lg }}>
      <View style={{ flexDirection: "row", alignItems: "flex-end", gap: space.md, flexWrap: "wrap" }}>
        <View style={{ flex: 1, minWidth: column.prose, gap: space.xxs }}>
          <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
            {t("settings.models.providers.label")}
          </Text>
          <Text
            style={{
              fontSize: typeScale.sm,
              lineHeight: Math.round(typeScale.sm * lineHeight.normal),
              color: color.mutedForeground,
            }}
          >
            {t("settings.models.providers.description")}
          </Text>
        </View>
        <If when={!(providers().length === 0 && !!store.settings())}>
          <Button
            testID="provider-add"
            variant="outline"
            size="sm"
            icon="plus"
            label={t("settings.models.provider.add")}
            accessibilityLabel={t("settings.models.provider.add")}
            onPress={() => openAddProvider("preset")}
            style={touchStyle()}
          />
        </If>
      </View>
      <If when={!!providerAddCleanup()}>
        <Notice tone="warning" title={t("settings.models.cleanup.title")} testID="provider-add-cleanup-notice">
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.warning }}>
            {t("settings.models.cleanup.lead")}
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {t("settings.models.cleanup.body", { reason: providerAddCleanup()?.reason ?? "" })}
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("settings.models.cleanup.facts", { draft: providerAddCleanup()?.draftId || t("settings.common.none"), secrets: providerAddCleanup()?.secrets.join(" · ") || t("settings.common.none") })}
          </Text>
          <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
            <Button
              testID="provider-add-cleanup-retry"
              variant="outline"
              size="sm"
              icon="refresh"
              label={providerAddCleanupBusy() ? t("settings.models.cleanup.busy") : t("settings.models.cleanup.retry")}
              accessibilityLabel={t("settings.models.cleanup.retryA11y")}
              loading={providerAddCleanupBusy()}
              disabled={providerAddCleanupBusy()}
              onPress={() => void retryProviderAddCleanup()}
            />
          </View>
        </Notice>
      </If>
      <If when={loading()}>
        <Skeleton lines={3} accessibilityLabel={t("settings.models.providers.loading")} testID="providers-loading" />
      </If>
      <If when={!loading() && providers().length === 0 && !!store.settings()}>
        <Card testID="providers-empty">
          <Empty accessibilityLabel={t("settings.models.providers.emptyTitle")} icon="plus" title={t("settings.models.providers.emptyTitle")} description={t("settings.models.providers.emptyBody")} action={<><Button
                icon="plus"
                label={t("settings.models.provider.add")}
                accessibilityLabel={t("settings.models.provider.add")}
                onPress={() => openAddProvider("preset")}
              /></>} />
        </Card>
      </If>
      <Each of={providers()} key={(provider) => provider.id}>
        {(provider) => <ProviderCard provider={provider} />}
      </Each>
    </View>
  );
}

// ---- the second level: one provider ---------------------------------------

/** The probe's measured line in the editor: status, latency, the live count and
 * the failure reason. Never a credential; the server composes the reason from
 * field paths. */
function ProbeStatusLine() {
  const probe = () => store.providerProbes()[editorId().trim()];
  const running = () => store.probingProvider() === editorId().trim();
  const failed = () => {
    const error = store.probeError();
    return error && error.providerId === editorId().trim() ? error.message : null;
  };
  return (
    <>
      <If when={running()}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <Spinner size={iconSize.sm} tint={color.brand} />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("settings.models.probe.running")}</Text>
        </View>
      </If>
      <If when={!!failed()}>
        <Notice tone="danger" title={t("settings.models.probe.failedA11y")} testID="provider-probe-error">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{failed() ?? ""}</Text>
        </Notice>
      </If>
      <If when={!!probe()}>
        <View
          testID="provider-probe-status"
          style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}
        >
          <Badge
            variant={probe()?.ok ? "success" : "warning"}
            label={probeStatusLabel(probe()?.status ?? "")}
          />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("settings.models.probe.latency", { latency: probe()?.latencyMs ?? 0, count: probe()?.modelCount ?? 0 })}
          </Text>
          <If when={!probe()?.ok && !!probe()?.error}>
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.foreground,
              }}
            >
              {probe()?.error ?? ""}
            </Text>
          </If>
        </View>
      </If>
    </>
  );
}

/** A price input's value for the live preview: a parsable non-negative number,
 * else undefined (an unparsable draft must not print "NaN"). */
const previewPrice = (raw: string): number | undefined => {
  const text = raw.trim();
  if (!text) return undefined;
  const value = Number(text);
  return Number.isFinite(value) && value >= 0 ? value : undefined;
};

/** Write the pasted credential now (independent of the document save), so the
 * preview and the row appear before the reader saves the document. */
const saveDirectCredential = async () => {
  const id = editorId().trim();
  const value = editorDirectCredential();
  if (!id) {
    editorIdError.set(t("settings.models.providerId.required"));
    return;
  }
  if (!value.trim()) return;
  if (!store.secretsAvailable()) {
    editorCredentialError.set(t("settings.models.credential.storageOff"));
    return;
  }
  editorCredentialError.set(null);
  const saved = await store.saveProviderCredential(id, value);
  if (!saved) {
    editorCredentialError.set(t("settings.models.credential.saveFailed", { message: store.credentialError()?.message ?? t("settings.models.credential.unknownReason") }));
    return;
  }
  editorCredentialMode.set("service-key");
  editorCredentialPreview.set(saved.preview);
  editorDirectCredential.set("");
  // Saving a pasted key is the reader saying "use this now": the reference
  // field flips to the minted `secret:provider_<id>` (the document then stores
  // only that reference when it is next saved).
  editorCredential.set(saved.secretRef);
};

/** The ONE logo action every source goes through (issue #710): a builtin
 * mark, the auto-matched mark and an uploaded image are only shortcuts to
 * "rasterize a 128×128 transparent PNG, upload it, store its fileId". The
 * document receives only the returned `fileId`; the preview is `StoredIcon`
 * reading that same reference, so preview and saved state cannot diverge. */
const applyProviderLogoSourceTo = async (
  logo: ProviderLogoFieldState,
  source: ProviderLogoSource,
  pickedKey: string,
) => {
  logo.error.set(null);
  if (!providerLogoRasterAvailable()) {
    logo.error.set(t("settings.provider.logo.unsupported"));
    return;
  }
  logo.busy.set(true);
  try {
    const blob = await renderProviderLogoBlob(source);
    const uploaded = await uploadIconBlob(blob);
    if (!uploaded?.fileId) throw new Error(t("settings.provider.logo.noFileId"));
    logo.fileId.set(uploaded.fileId);
    logo.picked.set(pickedKey);
    logo.pickerOpen.set(false);
  } catch (error) {
    logo.error.set(
      t("settings.provider.logo.failed", { reason: errorMessageOf(error) || t("settings.provider.logo.unknown") }),
    );
  } finally {
    logo.busy.set(false);
  }
};

const applyProviderLogoSource = (source: ProviderLogoSource, pickedKey: string) =>
  applyProviderLogoSourceTo(editorLogo, source, pickedKey);

/** Pick one raster image and send it through the SAME rasterization pipeline
 * as a builtin mark (the uploaded bytes never bypass the 128×128 PNG). */
const uploadProviderLogoTo = async (logo: ProviderLogoFieldState) => {
  logo.error.set(null);
  if (!providerLogoRasterAvailable()) {
    logo.error.set(t("settings.provider.logo.unsupported"));
    return;
  }
  const picked = await Picker.pickFiles({
    multiple: false,
    limit: 1,
    filters: [{ name: "Image", extensions: ["png", "jpg", "jpeg", "webp", "gif"] }],
    maxSize: PROVIDER_LOGO_MAX_BYTES,
  });
  const file = picked[0];
  if (!file) return;
  const refusal = providerLogoPickError(file);
  if (refusal === "tooLarge") {
    logo.error.set(t("settings.provider.logo.tooLarge"));
    return;
  }
  if (refusal === "invalidType") {
    logo.error.set(t("settings.provider.logo.invalidType"));
    return;
  }
  if (refusal === "unreadable" || !file.file) {
    logo.error.set(t("settings.provider.logo.failed", { reason: t("settings.provider.logo.unknown") }));
    return;
  }
  await applyProviderLogoSourceTo(logo, { kind: "upload", blob: file.file }, "");
};

const uploadProviderLogo = () => uploadProviderLogoTo(editorLogo);

/** Apply one builtin mark (picker row or auto-match action). */
const applyBuiltinProviderLogoTo = async (logo: ProviderLogoFieldState, key: string) => {
  await applyProviderLogoSourceTo(logo, { kind: "builtin", key }, key);
};

const applyBuiltinProviderLogo = (key: string) => applyBuiltinProviderLogoTo(editorLogo, key);

/** The editor's automatic logo match, read from the provider id and the
 * store's existing catalog lookups for the editor's model ids. Pure decision,
 * reactive thunk so the state line follows the id/models the reader edits. */
const editorLogoMatch = () =>
  providerLogoMatchOf({
    providerId: editorId().trim() || editingProviderId(),
    modelIds: editorModelIds(),
    catalogLookups: store.catalogLookups(),
  });

/** The provider logo field (issue #710; shared by the editor and the
 * add-provider flow, review P2-4): preview, builtin picker, upload, remove and
 * the auto-match label. Every source goes through the one rasterize → upload →
 * fileId pipeline; only `logo.fileId()` is persisted. */
function ProviderLogoField(props: {
  prefix: string;
  logo: ProviderLogoFieldState;
  providerId: () => string;
  match: () => ProviderLogoMatch | undefined;
}) {
  const prefix = () => props.prefix;
  const logo = props.logo;
  const providerId = props.providerId;
  const match = props.match;
  return (
    <>
      <Field
        label={t("settings.provider.logo.title")}
        hint={t("settings.provider.logo.hint")}
        error={logo.error() ?? undefined}
      >
        <View
          testID={`${prefix()}-field`}
          style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}
        >
          <ProviderLogo
            providerId={providerId()}
            logoFileId={logo.fileId()}
            size="lg"
            testID={`${prefix()}-preview`}
            terminalFallback={{ name: "layers", tint: color.mutedForeground }}
          />
          <View style={{ flex: 1, minWidth: column.rail, gap: space.xs }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
              {/* 内置图标: opens the searchable grid of every bundled mark
                  (brand + agent). Picking a row goes through the same
                  rasterize → upload → fileId pipeline as an upload. */}
              <Button
                testID={`${prefix()}-builtin`}
                variant="outline"
                size="sm"
                icon="spark"
                label={t("settings.provider.logo.builtinPick")}
                accessibilityLabel={t("settings.provider.logo.builtinPick")}
                disabled={logo.busy()}
                selected={logo.pickerOpen()}
                onPress={() => {
                  logo.pickerOpen.set(!logo.pickerOpen());
                  logo.pickerQuery.set("");
                }}
                style={touchStyle()}
              />
              <Button
                testID={`${prefix()}-upload`}
                variant="outline"
                size="sm"
                icon="image"
                label={
                  logo.busy()
                    ? t("settings.provider.logo.uploading")
                    : t("settings.provider.logo.upload")
                }
                accessibilityLabel={t("settings.provider.logo.upload")}
                loading={logo.busy()}
                disabled={logo.busy()}
                onPress={() => void uploadProviderLogoTo(logo)}
                style={touchStyle()}
              />
              <If when={logo.fileId() !== ""}>
                <Button
                  testID={`${prefix()}-remove`}
                  variant="ghost"
                  size="sm"
                  icon="trash"
                  label={t("settings.provider.logo.remove")}
                  accessibilityLabel={t("settings.provider.logo.remove")}
                  disabled={logo.busy()}
                  onPress={() => {
                    logo.fileId.set("");
                    logo.picked.set("");
                    logo.error.set(null);
                  }}
                  style={touchStyle()}
                />
              </If>
            </View>
            <Text
              testID={`${prefix()}-state`}
              style={{ fontSize: typeScale.xs, color: color.mutedForeground }}
            >
              {logo.fileId() !== ""
                ? t("settings.provider.logo.custom")
                : t("settings.provider.logo.builtin")}
            </Text>
            {/* 自动匹配 (issue #710): the provider id/alias first, then the
                unique creator iconName among the editor's catalog lookups.
                Applying it goes through the SAME rasterization pipeline. */}
            <If when={logo.fileId() === "" && !!match()}>
              <View
                testID={`${prefix()}-automatch`}
                style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}
              >
                <Text
                  testID={`${prefix()}-automatch-label`}
                  style={{ fontSize: typeScale.xs, color: color.mutedForeground }}
                >
                  {t("settings.provider.logo.autoMatch", { name: match()?.name ?? "" })}
                </Text>
                <Button
                  testID={`${prefix()}-automatch-apply`}
                  variant="link"
                  size="sm"
                  label={t("settings.provider.logo.autoMatchApply")}
                  accessibilityLabel={t("settings.provider.logo.autoMatchApplyA11y", { name: match()?.name ?? "" })}
                  disabled={logo.busy()}
                  onPress={() => {
                    const picked = match();
                    if (picked) void applyBuiltinProviderLogoTo(logo, picked.key);
                  }}
                />
              </View>
            </If>
          </View>
        </View>
        <If when={logo.pickerOpen()}>
          <View
            testID={`${prefix()}-picker`}
            style={{
              borderWidth: 1,
              borderColor: color.border,
              borderRadius: radius.md, ...corners(),
              padding: space.sm,
              gap: space.sm,
              marginTop: space.sm,
            }}
          >
            <Input
              testID={`${prefix()}-picker-search`}
              accessibilityLabel={t("settings.provider.logo.pickerSearch")}
              icon="search"
              value={logo.pickerQuery()}
              placeholder={t("settings.provider.logo.pickerSearch")}
              size="field"
              onChange={(value) => logo.pickerQuery.set(value)}
            />
            <Text
              testID={`${prefix()}-picker-count`}
              style={{ fontSize: typeScale.xs, color: color.mutedForeground }}
            >
              {t("settings.provider.logo.pickerCount", { count: providerLogoPickerEntries(logo.pickerQuery()).length })}
            </Text>
            <If when={providerLogoPickerEntries(logo.pickerQuery()).length === 0}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {t("settings.provider.logo.pickerEmpty")}
              </Text>
            </If>
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
              <Each of={providerLogoPickerEntries(logo.pickerQuery())} key={(row) => row.key}>
                {(row) => (
                  <PressRow
                    testID={`${prefix()}-pick-${row().key}`}
                    accessibilityLabel={t("settings.provider.logo.pickA11y", { name: row().name })}
                    selected={logo.picked() === row().key}
                    disabled={logo.busy()}
                    onPress={() => void applyBuiltinProviderLogoTo(logo, row().key)}
                    style={{
                      width: column.field,
                      flexDirection: "column",
                      alignItems: "center",
                      justifyContent: "center",
                      gap: space.xxs,
                      padding: space.xs,
                      borderBottomWidth: 1,
                      borderColor: color.border,
                      borderRadius: radius.sm, ...corners(),
                    }}
                  >
                    <ProviderLogo
                      providerId={row().key}
                      size="md"
                      testID={`${prefix()}-pick-logo-${row().key}`}
                      terminalFallback={{ name: "layers", tint: color.mutedForeground }}
                    />
                    <Text
                      style={{
                        fontSize: typeScale.xs,
                        color: color.foreground,
                        numberOfLines: 1,
                        textAlign: "center",
                      }}
                    >
                      {row().name}
                    </Text>
                  </PressRow>
                )}
              </Each>
            </View>
          </View>
        </If>
      </Field>
    </>
  );
}

function ProviderConfigDialog() {
  const mode = () => providerEditorMode();
  const isNew = () => mode() === "new";
  // Ask the catalog for the editor's model ids once (issue #710): the
  // automatic logo match reads the same cached lookups the match cards use,
  // so opening a provider that declares models fills 自动匹配 without the
  // reader pressing 查询模型目录 for each model. Skips keys already answered
  // or in flight (the add flow's pattern), so a denied/missing catalog is
  // never re-asked in a loop.
  effect(() => {
    if (mode() === "closed") return;
    const timer = setTimeout(() => {
      // One batched request for every model id without a cached answer or an
      // in-flight lookup (issue #710 review P3: no per-model request burst).
      const pending = editorModelIds().map((id) => id.trim()).filter((id) => {
        if (!id) return false;
        if (store.catalogLookupPendingFor(id)) return false;
        if (store.catalogLookupFor(id) !== undefined || store.catalogLookupErrorFor(id) !== undefined) return false;
        return true;
      });
      if (pending.length > 0) void store.lookupModelCatalogBatch(pending);
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  const title = () =>
    isNew()
      ? t("settings.models.provider.add")
      : `配置 ${editorName().trim() || displayNameOf(editingProviderId())}`;
  return (
    <>
      <Dialog
        testID="provider-config-dialog"
        open={mode() !== "closed"}
        // sg Dialog centers itself; the cap keeps a long form on screen and the
        // body below scrolls inside it.
        maxHeight={overlay.form}
        title={title()}
        description={
          isNew()
            ? "填接口地址与凭据引用，再声明这个服务商可用的模型；保存后立即生效。"
            : "只编辑这一个 Provider；保存后回到列表，状态与徽标随之更新。"
        }
        onOpenChange={(open) => {
          if (!open) closeProviderEditor();
        }}
        footer={
          <>
            <If when={!isNew()}>
              <Button
                variant="destructive"
                size="field"
                icon="trash"
                label="删除该 Provider"
                accessibilityLabel="删除该 Provider"
                disabled={store.settingsSaving()}
                onPress={() => confirmDeleteProvider.set(true)}
                style={touchStyle()}
              />
            </If>
            <View style={{ flex: 1 }} />
            <Button
              variant="outline"
              size="field"
              label="取消"
              accessibilityLabel="取消"
              disabled={store.settingsSaving()}
              onPress={closeProviderEditor}
              style={touchStyle()}
            />
            <Button
              size="field"
              icon="check"
              label="保存并生效"
              accessibilityLabel="保存并生效"
              loading={store.settingsSaving()}
              disabled={store.settingsSaving()}
              onPress={() => void saveProvider()}
              style={touchStyle()}
            />
          </>
        }
      >
        <SaveFeedback />
        <If when={!!editorDocumentError()}>
          <Notice tone="danger" title="配置不可编辑">
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.foreground,
              }}
            >
              {editorDocumentError() ?? ""}
            </Text>
          </Notice>
        </If>
        <FieldGroup>
          <ProviderLogoField
            prefix="provider-logo"
            logo={editorLogo}
            providerId={() => editorId().trim() || editingProviderId()}
            match={editorLogoMatch}
          />
          <Field
            label="Provider ID"
            required
            hint="配置里唯一的标识，例如 s2api；改名会同步更新指向它的默认选择。"
            error={editorIdError() ?? undefined}
          >
            <Input
              testID="provider-config-id"
              accessibilityLabel="Provider ID"
              value={editorId()}
              placeholder="s2api"
              size="field"
              onChange={(value) => {
                editorId.set(value);
                editorIdError.set(null);
              }}
            />
          </Field>
          <Field label="显示名称" hint="给读者看的名字；留空则用 id。">
            <Input
              testID="provider-config-name"
              accessibilityLabel="显示名称"
              value={editorName()}
              placeholder="例如 S2API"
              size="field"
              onChange={(value) => editorName.set(value)}
            />
          </Field>
          <Field label="接口协议" hint="只列常用的三种；其它取值可在「高级」的原始配置里改。">
            <Select
              testID="provider-config-protocol"
              accessibilityLabel="接口协议"
              size="field"
              items={API_PROTOCOLS.map((item) => ({ ...item, title: protocolLabel(item.value) }))}
              value={editorApiType()}
              placeholder="选择协议"
              onChange={(value) => {
                if (value) editorApiType.set(value);
              }}
            />
          </Field>
          <Field
            label="服务地址"
            required
            hint="服务商的接口根地址，例如 https://api.example.com/v1。"
            error={editorBaseUrlError() ?? undefined}
          >
            <Input
              testID="provider-config-endpoint"
              accessibilityLabel="服务地址"
              value={editorBaseUrl()}
              placeholder="https://…"
              size="field"
              onChange={(value) => {
                editorBaseUrl.set(value);
                editorBaseUrlError.set(null);
              }}
            />
          </Field>
          <Checkbox
            testID="provider-config-no-key"
            checked={editorNoKey()}
            onChange={(checked) => {
              editorNoKey.set(checked);
              editorCredentialError.set(null);
            }}
            label="本机服务，无需密钥"
            disabled={store.settingsSaving()}
          />
          <If when={!editorNoKey()}>
            <CredentialField
              mode={store.secretsAvailable() ? editorCredentialMode() : "reference"}
              onModeChange={(mode) => {
                editorCredentialMode.set(mode);
                editorCredentialError.set(null);
                if (mode === "reference") editorDirectCredential.set("");
              }}
              kind={editorCredentialKind()}
              onKindChange={editorCredentialKind.set}
              reference={editorCredential()}
              onReferenceChange={(value) => {
                editorCredential.set(value);
                editorCredentialError.set(null);
              }}
              keyValue={editorDirectCredential()}
              onKeyValueChange={(value) => {
                editorDirectCredential.set(value);
                editorCredentialError.set(null);
              }}
              preview={editorCredentialPreview()}
              keySaving={store.credentialSaving() === editorId().trim()}
              onSaveKey={() => void saveDirectCredential()}
              secretStorageAvailable={store.secretsAvailable()}
              secretStorageReason={store.secretsReason()}
              envSuggestions={editorEnvSuggestions()}
              secretSuggestions={editorSecretSuggestions()}
              invalid={!!editorCredentialError()}
              error={editorCredentialError()}
              disabled={store.settingsSaving()}
              testID="provider-config-credential"
            />
          </If>
          <View style={{ gap: space.sm }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
              <Label label="模型列表" />
              <View style={{ flex: 1 }} />
              <Button
                testID="provider-config-discover"
                variant="outline"
                size="sm"
                icon="refresh"
                label={store.probingProvider() === editorId().trim() ? "拉取中…" : "从服务端拉取模型"}
                accessibilityLabel="从服务端拉取模型"
                loading={store.probingProvider() === editorId().trim()}
                disabled={store.probingProvider() !== null || store.settingsSaving()}
                onPress={() => void discoverEditorModels()}
              />
            </View>
            <ProbeStatusLine />
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
              <If when={editorModelIds().length === 0}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  还没有模型；在下面添加模型 ID，或从服务端拉取。
                </Text>
              </If>
              <Each of={editorModelIds()} key={(modelId) => modelId}>
                {(modelId) => (
                  <Badge
                    testID={`provider-config-model-${modelId()}`}
                    variant="secondary"
                    icon="x"
                    label={displayNameOf(modelId())}
                    accessibilityLabel={`移除模型 ${displayNameOf(modelId())}`}
                    onPress={() => removeEditorModel(modelId())}
                  />
                )}
              </Each>
            </View>
            <InputGroup orientation="inline">
              <InputGroupInput
                testID="provider-config-model-input"
                accessibilityLabel="要添加的模型 ID"
                value={editorModelInput()}
                placeholder="模型 ID，例如 deepseek-v4.1-flash"
                onChange={(value) => editorModelInput.set(value)}
                onSubmit={() => addEditorModel()}
              />
              <InputGroupAddon align="inline-end">
                <Button
                  variant="outline"
                  size="sm"
                  icon="plus"
                  label="添加模型"
                  accessibilityLabel="添加模型"
                  onPress={addEditorModel}
                />
              </InputGroupAddon>
            </InputGroup>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
              <Button
                testID="provider-config-model-catalog-ask"
                variant="outline"
                size="sm"
                icon="search"
                label={t("settings.models.catalog.ask")}
                accessibilityLabel={t("settings.models.catalog.askA11y")}
                disabled={!editorModelInput().trim() || store.catalogLookupPendingFor(editorModelInput().trim())}
                onPress={() => void store.lookupModelCatalog([editorModelInput().trim()], { force: true })}
              />
              <If when={store.catalogLookupPendingFor(editorModelInput().trim())}>
                <Spinner size={iconSize.sm} tint={color.brand} />
              </If>
              <If when={!!store.catalogLookupErrorFor(editorModelInput().trim())}>
                <Text style={{ fontSize: typeScale.xs, color: color.warning }}>
                  {t("settings.models.catalog.failed", { message: store.catalogLookupErrorFor(editorModelInput().trim()) ?? "" })}
                </Text>
              </If>
            </View>
            <If when={!!store.catalogLookupFor(editorModelInput().trim())}>
              <If
                when={store.catalogLookupFor(editorModelInput().trim())?.matched === true}
                else={
                  <Text testID="provider-config-model-catalog-miss" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                    {t("settings.models.catalog.noMatch")}
                  </Text>
                }
              >
                <CatalogMatchCard result={store.catalogLookupFor(editorModelInput().trim())!} testID="provider-config-model-catalog-card" />
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                  <Button
                    testID="provider-config-model-catalog-apply"
                    variant="outline"
                    size="sm"
                    icon="check"
                    label={t("settings.models.catalog.applyDraft")}
                    accessibilityLabel={t("settings.models.catalog.applyDraftA11y")}
                    onPress={() => {
                      const result = store.catalogLookupFor(editorModelInput().trim());
                      if (result?.matched) applyCatalogToProviderEditor(result);
                    }}
                  />
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                    {t("settings.models.catalog.hint")}
                  </Text>
                </View>
              </If>
            </If>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              模型 ID 必须与服务商的清单一致；保存后按凭据解析可执行性。拉取只并入新 ID，不会删除已配置的模型。
            </Text>
          </View>
        </FieldGroup>
      </Dialog>
      <AlertDialog
        testID="settings-provider-delete"
        open={confirmDeleteProvider()}
        title={`删除 Provider ${editorName().trim() || displayNameOf(editingProviderId())}？`}
        description="删除后指向它的默认选择会改到下一个可用 Provider；此操作不可撤销。"
        confirmLabel="确认删除"
        cancelLabel="取消删除"
        destructive
        onConfirm={() => void deleteProvider()}
        onCancel={() => confirmDeleteProvider.set(false)}
      />
    </>
  );
}

// ---- the add-provider sheet's actions -------------------------------------

const uniqueModelIds = (values: readonly string[]): string[] => {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const value of values) {
    const modelId = value.trim();
    if (!modelId || seen.has(modelId)) continue;
    seen.add(modelId);
    out.push(modelId);
  }
  return out;
};

const providerAddPreset = (): ProviderPreset | null => presetById(providerAddPresetId()) ?? null;

const providerAddRegion = (): ProviderPresetRegion | null => {
  const preset = providerAddPreset();
  return preset ? regionOf(preset, providerAddRegionId()) : null;
};

const providerAddPresetModelIds = (): string[] => {
  const preset = providerAddPreset();
  const region = providerAddRegion();
  return preset && region ? presetModelsOf(preset, region) : [];
};

/** The model a draft may declare: the seed field, else the first picked or
 * recommended id. The server's probe needs a complete provider (modelIds
 * non-empty), so one is required before the first probe. */
const providerAddSeed = (): string =>
  providerAddSeedModel().trim() || providerAddModelIds().find((modelId) => modelId.trim() !== "") || providerAddPresetModelIds()[0] || "";

const providerAddKeysUrl = (): string | undefined => {
  const preset = providerAddPreset();
  return preset ? presetKeysUrl(preset, providerAddRegion() ?? undefined) : undefined;
};

const providerAddWebsite = (): string | undefined => {
  const preset = providerAddPreset();
  return preset ? presetWebsite(preset, providerAddRegion() ?? undefined) : undefined;
};

const providerAddLoading = (): boolean => !store.settings() && !store.settingsError();
const providerAddUnavailable = (): boolean => !store.settings() || !!store.settingsError();
const providerAddDenied = (): boolean => {
  const error = store.settingsError() ?? "";
  return /403|forbidden|permission|not allowed|denied/i.test(error);
};
const providerAddActiveCredentialMode = () => (store.secretsAvailable() ? providerAddCredentialMode() : "reference");
/** Everything that must settle before the flow may close: a probe/save or a
 * direct key write. The cancel/close controls use this, not `providerAddBusy`
 * alone (the key write is a separate request). */
const providerAddFlowBusy = (): boolean => providerAddBusy() || providerAddKeySaving();

/** Does this document name `secret:<name>` anywhere? A document is data, so
 * every string shaped like the reference counts (the server's resolver walks
 * it the same way). Cleanup keeps a secret another row still references. */
const documentUsesSecret = (document: Record<string, unknown> | null | undefined, name: string): boolean => {
  const reference = `secret:${name}`;
  const walk = (value: unknown): boolean => {
    if (typeof value === "string") return value === reference;
    if (Array.isArray(value)) return value.some((item) => walk(item));
    if (value && typeof value === "object") {
      return Object.values(value as Record<string, unknown>).some((item) => walk(item));
    }
    return false;
  };
  return walk(document);
};

/** Canonical JSON (object keys sorted, arrays kept in order) so two reads of
 * the same provider row compare equal regardless of serializer key order. */
const canonicalJSONValue = (value: unknown): unknown => {
  if (Array.isArray(value)) return value.map((item) => canonicalJSONValue(item));
  if (value && typeof value === "object") {
    const record = value as Record<string, unknown>;
    return Object.fromEntries(
      Object.keys(record)
        .sort()
        .map((key) => [key, canonicalJSONValue(record[key])]),
    );
  }
  return value;
};

/** A provider row's exact content fingerprint; empty when the row is absent. */
const providerRowFingerprint = (row: Record<string, unknown> | null): string =>
  row ? JSON.stringify(canonicalJSONValue(row)) : "";

/** One provider row from a document, or null when the id is not declared. */
const documentProviderRow = (
  document: Record<string, unknown> | null | undefined,
  providerId: string,
): Record<string, unknown> | null => {
  const rows = document && Array.isArray(document.providers) ? document.providers : [];
  const found = rows.find((raw) => asRecord(raw).id === providerId);
  return found && typeof found === "object" && !Array.isArray(found)
    ? (found as Record<string, unknown>)
    : null;
};

/** The pending cleanup's target is still exactly the draft it recorded: the
 * document revision has not moved and the row's content is unchanged. */
const providerAddCleanupTargetUnchanged = (
  pending: ProviderAddCleanupPending,
  document: Record<string, unknown>,
): boolean => {
  const revision = store.settings()?.revision ?? null;
  if (pending.revision !== null && revision !== pending.revision) return false;
  if (pending.fingerprint !== "") {
    const row = pending.draftId ? documentProviderRow(document, pending.draftId) : null;
    if (providerRowFingerprint(row) !== pending.fingerprint) return false;
  }
  return true;
};

const trackProviderAddSecret = (name: string) => {
  const current = providerAddCreatedSecrets();
  if (!current.includes(name)) providerAddCreatedSecrets.set([...current, name]);
};

/** The provider already declaring this endpoint, excluding the current draft
 * (the provider being edited by this flow). */
const providerAddEndpointConflict = () =>
  endpointConflict(draftProviders(), providerAddBaseUrl(), providerAddDraftId() || undefined);

const providerAddIdConflict = (): DraftProvider | null => {
  const id = providerAddId().trim();
  if (!id) return null;
  return draftProviders().find((row) => row.id === id && row.id !== providerAddDraftId()) ?? null;
};

const providerAddTitle = (): string => {
  switch (providerAddStep()) {
    case "browse":
      return t("settings.models.provider.add");
    case "endpoint":
      return providerAddPreset() ? `添加 ${providerAddPreset()?.name ?? ""}` : "自定义 Provider";
    case "credential":
      return "填写凭据";
    case "discover":
      return "连接与模型";
    case "models":
      return "选择模型";
    case "import":
      return "导入 Provider";
    case "success":
      return providerAddSaved()?.kind === "import" ? "导入完成" : "已添加 Provider";
  }
};

const providerAddDescription = (): string => {
  switch (providerAddStep()) {
    case "browse":
      return "先选一个服务，或从自定义/导入开始；选中后再填凭据。";
    case "endpoint":
      return "确认这项服务的协议与地址；有多个区域时先选区域。";
    case "credential":
      return "服务密钥只写不读；也可以引用已有的环境变量或密钥。";
    case "discover":
      return "连接测试前会保存一份临时草稿；成功后用勾选的模型替换它。";
    case "models":
      return "勾选要启用的模型；至少一个。";
    case "import":
      return "粘贴 provider JSON；本期只导入 providers 数组。";
    case "success":
      return "已保存并生效；可以继续添加或打开配置。";
  }
};

const resetProviderAdd = () => {
  resetProviderLogoField(providerAddLogo);
  providerAddStep.set("browse");
  providerAddMode.set("preset");
  providerAddQuery.set("");
  providerAddPresetId.set("");
  providerAddRegionId.set("");
  providerAddApiType.set("openai-chat-completions");
  providerAddBaseUrl.set("");
  providerAddId.set("");
  providerAddName.set("");
  providerAddCredentialMode.set(store.secretsAvailable() ? "service-key" : "reference");
  providerAddCredentialKind.set("env");
  providerAddCredential.set("");
  providerAddDirectCredential.set("");
  providerAddCredentialPreview.set(null);
  providerAddNoKey.set(false);
  providerAddModelIds.set([]);
  providerAddManualModels.set([]);
  providerAddSeedModel.set("");
  providerAddModelInput.set("");
  providerAddModelQuery.set("");
  providerAddIdError.set(null);
  providerAddBaseUrlError.set(null);
  providerAddCredentialError.set(null);
  providerAddError.set(null);
  providerAddAllowSameEndpoint.set(false);
  providerAddDraftId.set("");
  providerAddCreatedSecrets.set([]);
  providerAddBusy.set(false);
  providerAddKeySaving.set(false);
  providerAddProbeFailed.set(false);
  providerAddCapabilityDrafts.set({});
  providerAddCapabilityOpen.set("");
  providerAddCatalogApplied.set({});
  providerAddCatalogBaselines.set({});
  providerAddImportText.set("");
  providerAddImportRows.set([]);
  providerAddImportErrors.set([]);
  providerAddImportFileName.set("");
  providerAddImportFileError.set(null);
  providerAddImportFileBusy.set(false);
  providerAddSaved.set(null);
  providerAddExtra.set({});
  providerAddCopyName.set(null);
};

const startProviderAddPreset = (preset: ProviderPreset) => {
  const region = defaultRegionOf(preset);
  const id = uniqueProviderId(preset.id, draftProviders().map((provider) => provider.id));
  const models = presetModelsOf(preset, region);
  providerAddMode.set("preset");
  resetProviderLogoField(providerAddLogo);
  providerAddPresetId.set(preset.id);
  providerAddRegionId.set(region.id);
  providerAddApiType.set(region.apiType);
  providerAddBaseUrl.set(region.baseUrl);
  providerAddId.set(id);
  providerAddName.set(preset.name);
  providerAddNoKey.set(preset.noKey === true);
  providerAddCredential.set("");
  providerAddDirectCredential.set("");
  providerAddCredentialPreview.set(null);
  providerAddCredentialMode.set(store.secretsAvailable() ? "service-key" : "reference");
  providerAddCredentialKind.set("env");
  providerAddModelIds.set(models);
  providerAddManualModels.set([]);
  providerAddSeedModel.set(models[0] ?? "");
  providerAddModelInput.set("");
  providerAddModelQuery.set("");
  providerAddIdError.set(null);
  providerAddBaseUrlError.set(null);
  providerAddCredentialError.set(null);
  providerAddError.set(null);
  providerAddAllowSameEndpoint.set(false);
  providerAddProbeFailed.set(false);
  providerAddSaved.set(null);
  providerAddExtra.set({});
  providerAddCopyName.set(null);
  providerAddStep.set("endpoint");
};

const startProviderAddCustom = () => {
  const draftId = providerAddDraftId();
  const secrets = providerAddCreatedSecrets();
  resetProviderAdd();
  providerAddDraftId.set(draftId);
  providerAddCreatedSecrets.set(secrets);
  providerAddMode.set("custom");
  providerAddStep.set("endpoint");
};

const startProviderAddImport = () => {
  const draftId = providerAddDraftId();
  const secrets = providerAddCreatedSecrets();
  resetProviderAdd();
  providerAddDraftId.set(draftId);
  providerAddCreatedSecrets.set(secrets);
  providerAddMode.set("import");
  providerAddStep.set("import");
};

const rawProviderRecord = (providerId: string): Record<string, unknown> | null => {
  const document = draftDocument();
  const rows = document && Array.isArray(document.providers) ? document.providers : [];
  const found = rows.find((raw) => asRecord(raw).id === providerId);
  return found ? (JSON.parse(JSON.stringify(found)) as Record<string, unknown>) : null;
};

const startProviderAddCopy = (providerId: string) => {
  const provider = draftProviders().find((row) => row.id === providerId);
  if (!provider) {
    providerAddMode.set("custom");
    providerAddStep.set("endpoint");
    providerAddError.set("找不到要复制的 Provider；已改为自定义添加。");
    return;
  }
  const raw = rawProviderRecord(providerId);
  const access = asRecord(raw?.access);
  const noKey = access.type === "none";
  providerAddMode.set("copy");
  providerAddExtra.set(raw ?? {});
  providerAddCopyName.set(providerNameOf(provider));
  providerAddBaseUrl.set(provider.baseUrl);
  providerAddApiType.set(provider.apiType as PresetApiType);
  providerAddId.set(uniqueProviderId(provider.id, draftProviders().map((row) => row.id), "copy"));
  providerAddName.set(`${providerNameOf(provider)} 副本`);
  providerAddNoKey.set(noKey);
  providerAddCredential.set(noKey ? "" : provider.credential);
  providerAddCredentialMode.set("reference");
  providerAddCredentialKind.set(provider.credential.startsWith("secret:") ? "secret" : "env");
  providerAddCredentialPreview.set(store.providerCredentialPreview(provider.id) ?? null);
  providerAddModelIds.set([...provider.modelIds]);
  providerAddSeedModel.set(provider.modelIds[0] ?? "");
  // A copy is intentionally the same address; acknowledge it up front.
  providerAddAllowSameEndpoint.set(true);
  resetProviderLogoField(providerAddLogo, providerLogoFileIdOf(raw));
  providerAddStep.set("endpoint");
};

const openAddProvider = (mode: ProviderAddMode, providerId?: string) => {
  providerAddFlowToken += 1;
  resetProviderAdd();
  providerAddOpen.set(true);
  void store.loadSecrets();
  if (mode === "preset") {
    providerAddMode.set("preset");
    providerAddStep.set("browse");
    return;
  }
  if (mode === "import") {
    providerAddMode.set("import");
    providerAddStep.set("import");
    return;
  }
  if (mode === "copy" && providerId) {
    startProviderAddCopy(providerId);
    return;
  }
  providerAddMode.set("custom");
  providerAddStep.set("endpoint");
};

const chooseProviderAddPreset = (preset: ProviderPreset) => {
  // The flow's own probe draft is not an "already added" provider: treating it
  // as one would close the sheet and asynchronously delete the very row the
  // editor is about to open.
  const draftId = providerAddDraftId();
  const existing = draftProviders().some((provider) => provider.id === preset.id && provider.id !== draftId);
  if (existing) {
    closeProviderAdd();
    openProviderEditor(preset.id);
    return;
  }
  startProviderAddPreset(preset);
};

const chooseProviderAddRegion = (region: ProviderPresetRegion) => {
  providerAddRegionId.set(region.id);
  providerAddApiType.set(region.apiType);
  providerAddBaseUrl.set(region.baseUrl);
  providerAddBaseUrlError.set(null);
  providerAddAllowSameEndpoint.set(false);
};

const validateProviderAddId = (): boolean => {
  const id = providerAddId().trim();
  if (!id) {
    providerAddIdError.set("给这个 Provider 一个 id，例如 local-gateway。");
    return false;
  }
  if (!isProviderIdValid(id)) {
    providerAddIdError.set("id 只能包含字母、数字、点、下划线和连字符，且以字母或数字开头。");
    return false;
  }
  const conflict = providerAddIdConflict();
  if (conflict) {
    providerAddIdError.set(`这个 id 已被 ${providerNameOf(conflict)} 使用。`);
    return false;
  }
  providerAddIdError.set(null);
  return true;
};

const validateProviderAddEndpoint = (): boolean => {
  const baseUrl = providerAddBaseUrl().trim();
  if (!baseUrl) {
    providerAddBaseUrlError.set("服务地址不能为空，例如 https://api.example.com/v1。");
    return false;
  }
  if (!/^https?:\/\/[^\s]+$/i.test(baseUrl)) {
    providerAddBaseUrlError.set("服务地址必须以 http:// 或 https:// 开头。");
    return false;
  }
  const conflict = providerAddEndpointConflict();
  if (conflict && !providerAddAllowSameEndpoint()) {
    providerAddBaseUrlError.set(`这个地址已被 ${conflict.name} 使用；改地址，或确认要共用同一地址。`);
    return false;
  }
  providerAddBaseUrlError.set(null);
  return true;
};

const validateProviderAddCredential = (): boolean => {
  if (providerAddNoKey()) {
    providerAddCredentialError.set(null);
    return true;
  }
  if (providerAddActiveCredentialMode() === "reference") {
    const referenceError = credentialReferenceError(providerAddCredential());
    if (referenceError) {
      providerAddCredentialError.set(referenceError);
      return false;
    }
    providerAddCredentialError.set(null);
    return true;
  }
  if (!providerAddDirectCredential().trim() && !providerAddCredentialPreview() && !providerAddCredential().startsWith("secret:")) {
    providerAddCredentialError.set("请粘贴服务密钥，或切换到「凭据引用」。");
    return false;
  }
  providerAddCredentialError.set(null);
  return true;
};

const saveProviderAddKeyNow = async () => {
  if (providerAddKeySaving()) return;
  const id = providerAddId().trim();
  const value = providerAddDirectCredential();
  if (!id) {
    providerAddIdError.set("先填写 Provider ID。");
    return;
  }
  if (!isProviderIdValid(id)) {
    providerAddIdError.set("id 只能包含字母、数字、点、下划线和连字符，且以字母或数字开头。");
    return;
  }
  if (!value.trim()) return;
  if (!store.secretsAvailable()) {
    providerAddCredentialError.set("服务端尚未启用密钥存储；请切换到「凭据引用」。");
    return;
  }
  providerAddKeySaving.set(true);
  const token = providerAddFlowToken;
  try {
    // The list `openAddProvider` starts is fire-and-forget. A write must decide
    // created vs overwritten from a list read that completed before it, or an
    // overwrite of an existing tenant secret would look like a creation and a
    // cancel would delete it.
    const listed = await store.loadSecrets();
    if (!listed) {
      providerAddCredentialError.set(
        `无法读取现有密钥列表：${store.secretsError() ?? "未知原因"}；请重试。`,
      );
      return;
    }
    const existed = store.secrets().some(
      (secret) => secret.name === providerCredentialSecretName(id),
    );
    const saved = await store.saveProviderCredential(id, value);
    if (!saved) {
      providerAddCredentialError.set(`服务密钥没有保存：${store.credentialError()?.message ?? "未知原因"}`);
      return;
    }
    // A flow that closed (or whose id changed) while the write was in flight
    // must not adopt its result: a secret this request created belongs to no
    // saved provider and is removed again.
    if (token !== providerAddFlowToken || !providerAddOpen() || providerAddId().trim() !== id) {
      if (!existed) {
        const deleted = await store.deleteSecret(saved.secretName);
        if (!deleted) {
          store.flash({
            tone: "warn",
            text: `临时密钥 ${saved.secretName} 没有删除；请到「密钥」清理。`,
          });
        }
      }
      if (token === providerAddFlowToken && providerAddOpen()) {
        providerAddCredentialError.set("Provider ID 在保存期间改变；请重新保存密钥。");
      }
      return;
    }
    if (!existed) trackProviderAddSecret(saved.secretName);
    providerAddCredentialMode.set("service-key");
    providerAddCredentialPreview.set(saved.preview);
    providerAddDirectCredential.set("");
    providerAddCredential.set(saved.secretRef);
    providerAddCredentialError.set(null);
  } finally {
    providerAddKeySaving.set(false);
  }
};

const continueProviderAddFromEndpoint = () => {
  providerAddError.set(null);
  if (!validateProviderAddEndpoint()) return;
  providerAddStep.set("credential");
};

const continueProviderAddFromCredential = () => {
  providerAddError.set(null);
  if (!validateProviderAddId() || !validateProviderAddEndpoint() || !validateProviderAddCredential()) return;
  providerAddStep.set("discover");
};

/** The provider record this flow writes. Copied unknown keys are preserved;
 * every known field is rebuilt from the form. */
const providerAddProviderRecord = (models: string[]): Record<string, unknown> => {
  const provider: Record<string, unknown> = { ...providerAddExtra() };
  const id = providerAddId().trim();
  provider.id = id;
  if (providerAddName().trim()) provider.name = providerAddName().trim();
  else delete provider.name;
  const api = asRecord(provider.api);
  provider.api = { ...api, type: providerAddApiType(), baseUrl: providerAddBaseUrl().trim() };
  const access = { ...asRecord(provider.access) };
  if (providerAddNoKey()) {
    access.type = "none";
    delete access.env;
    delete access.ref;
  } else {
    access.type = "api-key";
    if (providerAddActiveCredentialMode() === "reference") {
      applyCredential(access, providerAddCredential());
    } else {
      const savedRef = providerAddCredential().trim();
      access.ref = savedRef.startsWith("secret:") ? savedRef : `secret:${providerCredentialSecretName(id)}`;
      delete access.env;
    }
  }
  provider.access = access;
  provider.modelIds = [...models];
  if (provider.visibility === undefined) provider.visibility = "visible";
  // The logo field rides the same document shape as the editor (review P2-4):
  // only the uploaded raster's fileId; empty clears the key.
  return withProviderLogo(provider, providerAddLogo.fileId());
};

/** Write one provider row into the document. `replaceDraft` removes the row
 * this flow wrote earlier if the id changed; `selectModel` (the final save)
 * makes the first model the tenant default only when no valid selection
 * exists. */
const writeProviderAddDocument = async (
  provider: Record<string, unknown>,
  options: {
    replaceDraft: boolean;
    selectModel: string[];
    /** The capability facts the reader kept/edited in the models step. They
     * become exact `providerModelRules` entries for the new provider; an
     * untouched row contributes nothing. */
    capabilityEdits?: Array<{
      modelId: string;
      before: ProbeModelView | null;
      after: ProbeCapabilityDraft;
    }>;
    /** Models whose catalog config the reader explicitly applied: the ready
     * exact config written for each on this final save. */
    catalogApplied?: Record<string, Record<string, unknown>>;
  },
): Promise<boolean> => {
  const candidate = currentDocument();
  if (!candidate.document) {
    providerAddError.set(candidate.error ?? "配置不是合法的 JSON，先到「高级」修复原始文档。");
    return false;
  }
  const document = candidate.document;
  const rows = Array.isArray(document.providers) ? [...document.providers] : [];
  const id = String(provider.id);
  const draftId = providerAddDraftId();
  let next = rows;
  if (options.replaceDraft && draftId && draftId !== id) {
    next = next.filter((raw) => asRecord(raw).id !== draftId);
  }
  const index = next.findIndex((raw) => asRecord(raw).id === id);
  if (index >= 0) next[index] = provider;
  else next.push(provider);
  document.providers = next;
  const selection = asRecord(document.selection);
  if (options.selectModel.length > 0) {
    const valid =
      typeof selection.modelId === "string" &&
      selection.modelId.length > 0 &&
      next.some((raw) => {
        const row = asRecord(raw);
        return (
          row.id === selection.providerId &&
          Array.isArray(row.modelIds) &&
          row.modelIds.map(String).includes(String(selection.modelId))
        );
      });
    if (!valid) document.selection = { providerId: id, modelId: options.selectModel[0] };
  } else if (options.replaceDraft && draftId && draftId !== id && selection.providerId === draftId) {
    delete document.selection;
  }
  if (options.catalogApplied) {
    for (const [modelId, config] of Object.entries(options.catalogApplied)) {
      if (!Array.isArray(provider.modelIds) || !provider.modelIds.map(String).includes(modelId)) continue;
      if (config && Object.keys(config).length > 0) applyModelMetadata(document, id, modelId, config);
    }
  }
  if (options.capabilityEdits && options.capabilityEdits.length > 0) {
    applyCapabilityEdits(document, id, options.capabilityEdits);
  }
  const ok = await saveCandidate(document);
  if (!ok) {
    const issue = store.settingsIssues()[0];
    providerAddError.set(
      saveFailure() ??
        (issue ? `${issue.field ? `${issue.field}：` : ""}${issue.message}` : "保存没有生效：服务端没有确认。"),
    );
  }
  return ok;
};

const runProviderAddProbe = async () => {
  if (providerAddFlowBusy()) return;
  // Reserve the action synchronously: a second press in the same frame must
  // not run a second draft write/key save before the button re-renders.
  providerAddBusy.set(true);
  try {
    providerAddError.set(null);
    providerAddProbeFailed.set(false);
    const valid = validateProviderAddId() && validateProviderAddEndpoint() && validateProviderAddCredential();
    if (!valid) {
      providerAddError.set(
        providerAddIdError() ?? providerAddBaseUrlError() ?? providerAddCredentialError() ?? "先修正表单里的错误。",
      );
      return;
    }
    const seed = providerAddSeed();
    if (!seed) {
      providerAddError.set("先填写一个模型 ID：连接测试前 Provider 至少要声明一个模型。");
      return;
    }
    if (!providerAddNoKey() && providerAddActiveCredentialMode() === "service-key" && providerAddDirectCredential().trim()) {
      await saveProviderAddKeyNow();
      if (providerAddCredentialError()) return;
    }
    const id = providerAddId().trim();
    const ok = await writeProviderAddDocument(providerAddProviderRecord([seed]), {
      replaceDraft: true,
      selectModel: [],
    });
    if (!ok) return;
    providerAddDraftId.set(id);
    const probe = await store.probeProvider(id);
    if (!probe) {
      providerAddProbeFailed.set(true);
      providerAddError.set(t("settings.models.probe.incomplete", { message: store.probeError()?.message ?? t("settings.models.probe.noAnswer") }));
      return;
    }
    if (!probe.ok) {
      providerAddProbeFailed.set(true);
      providerAddError.set(
        probe.error?.trim()
          ? t("settings.models.probe.failedWith", { status: probeStatusLabel(probe.status), error: probe.error })
          : t("settings.models.probe.failed", { status: probeStatusLabel(probe.status) }),
      );
      return;
    }
    const live = probe.models ?? [];
    const liveSet = new Set(live);
    const picked = providerAddModelIds().filter((modelId) => liveSet.has(modelId));
    // The typed reference may be the upstream's display name rather than the
    // wire id (`free` labels the entry served as `group/free`, issue #82), or a
    // different case of the wire id. Resolve it against the answered lineup and
    // carry the ID into the selection: the saved document, the selection fact
    // and the request body all use the id. A resolved id that differs from the
    // typed reference is pushed even when matchedBy is "id" (a case-insensitive
    // id is still normalized to the exact wire id).
    const reference = resolveProbeReference(probe, seed);
    if (reference.ambiguous) {
      providerAddProbeFailed.set(true);
      providerAddError.set(
        `「${seed}」对应多个模型，请在下一步选择，或填写模型 ID。`,
      );
      providerAddStep.set("models");
      return;
    }
    const resolved = reference.matched?.modelId ?? "";
    if (resolved && liveSet.has(resolved) && !picked.includes(resolved)) picked.push(resolved);
    const recommended = providerAddPresetModelIds().filter((modelId) => liveSet.has(modelId));
    providerAddModelIds.set(picked.length > 0 ? picked : recommended);
    providerAddProbeFailed.set(false);
    providerAddError.set(null);
    if (resolved && resolved !== seed) {
      const label = reference.matched?.matchedBy === "display_name" ? "上游显示名" : "上游模型引用";
      store.flash({
        tone: "success",
        text: `${label}「${seed}」对应模型 ID ${resolved}，已按 ID 选中。`,
      });
    }
    // A new probe answers a new lineup: capability drafts belong to the models
    // the previous probe answered, so they are dropped (the rows re-seed from
    // the new probe).
    providerAddCapabilityDrafts.set({});
    providerAddCapabilityOpen.set("");
    providerAddStep.set("models");
  } finally {
    providerAddBusy.set(false);
  }
};

/** The probe row the step-4 editor seeds from: the draft provider's own probe,
 * never another provider's. */
const providerAddProbeRow = (modelId: string) =>
  probeRowOf(store.providerProbes()[providerAddDraftId()], modelId);

/** The single source of a model's capability draft in the models step: the
 * reader's edit when there is one, else the probe's own row. */
const providerAddCapabilityDraft = (modelId: string): ProbeCapabilityDraft =>
  providerAddCapabilityDrafts()[modelId] ?? draftOfProbeRow(providerAddProbeRow(modelId));

const setProviderAddCapabilityDraft = (modelId: string, draft: ProbeCapabilityDraft) => {
  providerAddCapabilityDrafts.set({ ...providerAddCapabilityDrafts(), [modelId]: draft });
};

/** Apply one catalog match to a models-step model's capability draft and
 * queue its ready config for the final save. Only published facts are written;
 * the reader still presses the explicit apply button. */
const applyCatalogToProviderAddModel = (modelId: string, result: ModelCatalogLookupResult) => {
  if (!result.matched || !result.facts) return;
  const patch = catalogCapabilityFromMatch(result);
  const current = providerAddCapabilityDraft(modelId);
  const next: ProbeCapabilityDraft = {
    contextWindow: patch.contextWindow ?? current.contextWindow,
    maxOutputTokens: patch.maxOutputTokens ?? current.maxOutputTokens,
    supportsReasoning: patch.supportsReasoning ?? current.supportsReasoning,
    reasoningLevels: patch.reasoningLevels ?? current.reasoningLevels,
    supportsImage: patch.supportsImage ?? current.supportsImage,
    supportsTools: patch.supportsTools ?? current.supportsTools,
  };
  setProviderAddCapabilityDraft(modelId, next);
  providerAddCatalogBaselines.set({ ...providerAddCatalogBaselines(), [modelId]: { ...next, reasoningLevels: [...next.reasoningLevels] } });
  const config = catalogRuleConfig(result);
  if (config) {
    providerAddCatalogApplied.set({ ...providerAddCatalogApplied(), [modelId]: config });
  }
  providerAddCapabilityOpen.set(modelId);
};

/** The capability `providerModelRules` entries the flow writes: one edit per
 * selected model. An untouched form produces an empty patch, which
 * applyCapabilityEdits skips, so the final save never invents a capability. */
const providerAddCapabilityEdits = () =>
  providerAddModelIds().map((modelId) => {
    const baseline = providerAddCatalogBaselines()[modelId];
    const probeRow = providerAddProbeRow(modelId);
    return {
      modelId,
      before: baseline !== undefined
        ? {
            modelId,
            contextWindow: baseline.contextWindow ?? 0,
            maxOutputTokens: baseline.maxOutputTokens ?? 0,
            supportsReasoning: baseline.supportsReasoning,
            reasoningLevels: baseline.reasoningLevels,
            supportsImage: baseline.supportsImage,
            supportsTools: baseline.supportsTools,
            source: probeRow?.source ?? ("catalog" as const),
          }
        : probeRow,
      after: providerAddCapabilityDraft(modelId),
    };
  });

const providerAddAvailableModels = (): string[] => {
  const probe = store.providerProbes()[providerAddDraftId()];
  return uniqueModelIds([
    ...(probe?.models ?? []),
    ...providerAddManualModels(),
    ...(providerAddProbeFailed() ? providerAddPresetModelIds() : []),
  ]);
};

const toggleProviderAddModel = (modelId: string, checked: boolean) => {
  const current = providerAddModelIds();
  providerAddModelIds.set(
    checked ? uniqueModelIds([...current, modelId]) : current.filter((value) => value !== modelId),
  );
};

const addProviderAddManualModel = () => {
  const modelId = providerAddModelInput().trim();
  if (!modelId) return;
  if (!providerAddManualModels().includes(modelId)) {
    providerAddManualModels.set([...providerAddManualModels(), modelId]);
  }
  if (!providerAddModelIds().includes(modelId)) {
    providerAddModelIds.set([...providerAddModelIds(), modelId]);
  }
  providerAddModelInput.set("");
};

const enterProviderAddManualModels = () => {
  const seed = providerAddSeed();
  const manual = uniqueModelIds([...providerAddManualModels(), ...providerAddPresetModelIds(), seed]);
  providerAddManualModels.set(manual);
  if (providerAddModelIds().length === 0) {
    providerAddModelIds.set(seed ? [seed] : []);
  }
  providerAddError.set(null);
  providerAddCapabilityDrafts.set({});
  providerAddCapabilityOpen.set("");
  providerAddStep.set("models");
};

const finishProviderAdd = async () => {
  if (providerAddFlowBusy()) return;
  providerAddBusy.set(true);
  try {
    providerAddError.set(null);
    const valid = validateProviderAddId() && validateProviderAddEndpoint() && validateProviderAddCredential();
    if (!valid) {
      providerAddError.set(
        providerAddIdError() ?? providerAddBaseUrlError() ?? providerAddCredentialError() ?? "先修正表单里的错误。",
      );
      return;
    }
    const models = uniqueModelIds(providerAddModelIds());
    if (models.length === 0) {
      providerAddError.set("至少选择一个模型；也可以手动添加一个模型 ID。");
      return;
    }
    if (!providerAddNoKey() && providerAddActiveCredentialMode() === "service-key" && providerAddDirectCredential().trim()) {
      await saveProviderAddKeyNow();
      if (providerAddCredentialError()) return;
    }
    const id = providerAddId().trim();
    const record = providerAddProviderRecord(models);
    const ok = await writeProviderAddDocument(record, {
      replaceDraft: true,
      selectModel: models,
      capabilityEdits: providerAddCapabilityEdits(),
      catalogApplied: providerAddCatalogApplied(),
    });
    if (!ok) return;
    // Every secret this flow created is kept only when the SAVED document names
    // exactly `secret:<name>`; a secret minted for an earlier candidate id is
    // removed with the draft it belonged to. Exact references — never a
    // substring (`provider_foo` must not match `secret:provider_foo2`).
    const savedDocument = store.settings()?.document ?? record;
    for (const secretName of providerAddCreatedSecrets()) {
      if (documentUsesSecret(savedDocument, secretName)) continue;
      const deleted = await store.deleteSecret(secretName);
      if (!deleted) {
        store.flash({ tone: "warn", text: `Provider 已保存，但临时密钥 ${secretName} 没有删除；请到「密钥」清理。` });
      }
    }
    providerAddDraftId.set("");
    providerAddCreatedSecrets.set([]);
    providerAddSaved.set({
      kind: "provider",
      ids: [id],
      name: providerAddName().trim() || displayNameOf(id),
      endpoint: providerAddBaseUrl().trim(),
      modelCount: models.length,
    });
    providerAddStep.set("success");
    store.flash({ tone: "success", text: `已添加 Provider ${providerAddName().trim() || displayNameOf(id)}` });
  } finally {
    providerAddBusy.set(false);
  }
};

const cleanupProviderAddDraft = async (
  draftId: string,
  secretNames: string[],
): Promise<{ ok: boolean; reason: string; draftRemoved: boolean }> => {
  let savedDocument: Record<string, unknown> | null = null;
  let draftRemoved = !draftId;
  if (draftId) {
    const candidate = currentDocument();
    if (!candidate.document) {
      // Keep the secret: the draft row is still there and may reference it.
      return { ok: false, reason: candidate.error ?? "配置不可读，草稿 Provider 未删除", draftRemoved: false };
    }
    const document = candidate.document;
    const rows = Array.isArray(document.providers) ? document.providers : [];
    const next = rows.filter((raw) => asRecord(raw).id !== draftId);
    if (next.length !== rows.length) {
      document.providers = next;
      const selection = asRecord(document.selection);
      if (selection.providerId === draftId) delete document.selection;
      if (!(await saveCandidate(document))) {
        // The draft row is still in the document and references
        // secret:provider_<draftId>: deleting the secret now would leave
        // exactly the "card remains, key gone" half-state this flow exists to
        // avoid. Keep it and let the reader retry.
        return { ok: false, reason: "删除草稿 Provider 失败（服务端未确认）", draftRemoved: false };
      }
    }
    // The row was removed by this save, or was already absent: either way the
    // target row no longer exists, so secret cleanup may proceed.
    draftRemoved = true;
    savedDocument = store.settings()?.document ?? document;
  } else {
    savedDocument = currentDocument().document ?? store.settings()?.document ?? null;
  }
  if (secretNames.length === 0) return { ok: true, reason: "", draftRemoved };
  if (!savedDocument) {
    return { ok: false, reason: "配置不可读，无法确认临时密钥的引用；密钥已保留", draftRemoved };
  }
  let ok = true;
  let reason = "";
  for (const secretName of secretNames) {
    // A secret another row references (including a provider saved by this
    // flow) is not this cleanup's to delete.
    if (documentUsesSecret(savedDocument, secretName)) continue;
    const deleted = await store.deleteSecret(secretName);
    if (!deleted) {
      // A retry after a partial cleanup can find the secret already gone; the
      // server's 404 is the desired end state, not a failure.
      const message = store.secretsActionError() ?? "";
      if (!/not found|404|不存在/i.test(message)) {
        ok = false;
        reason = `${reason ? `${reason}；` : ""}删除临时密钥 ${secretName} 失败`;
      }
    }
  }
  return { ok, reason, draftRemoved };
};

const closeProviderAdd = (skipCleanup = false) => {
  if (providerAddFlowBusy()) return;
  providerAddFlowToken += 1;
  const draftId = providerAddDraftId();
  const secrets = [...providerAddCreatedSecrets()];
  // Capture the target as it is before cleanup: a retry may only delete this
  // exact row while the document has not changed. Without this, a draft the
  // reader saved as a formal Provider would be deleted by the retry.
  const before = currentDocument();
  const draftRow = draftId && before.document ? documentProviderRow(before.document, draftId) : null;
  const revision = store.settings()?.revision ?? null;
  const fingerprint = providerRowFingerprint(draftRow);
  providerAddOpen.set(false);
  if (!skipCleanup && (draftId || secrets.length > 0)) {
    void cleanupProviderAddDraft(draftId, secrets).then((result) => {
      if (result.ok) return;
      const current = currentDocument().document ?? store.settings()?.document ?? null;
      const currentFingerprint =
        draftId && current
          ? providerRowFingerprint(documentProviderRow(current, draftId))
          : "";
      if (!result.draftRemoved && fingerprint !== "" && currentFingerprint !== fingerprint) {
        // The target was saved or edited while the cleanup was in flight: it
        // is not an abandoned draft anymore. Stop without deleting anything.
        providerAddCleanup.set(null);
        store.flash({
          tone: "warn",
          text: "临时草稿已被修改或保存为正式 Provider，已停止清理，未删除任何内容。",
        });
        return;
      }
      providerAddCleanup.set({
        draftId,
        secrets,
        reason: result.reason,
        // A failed draft delete is verified against the pre-cleanup state; a
        // successful row removal already advanced the revision, so the retry
        // starts from the current one (and only has secrets left to clean).
        revision: result.draftRemoved ? (store.settings()?.revision ?? null) : revision,
        fingerprint: result.draftRemoved ? "" : fingerprint,
      });
      store.flash({
        tone: "warn",
        text: `草稿没有完全清理：${result.reason}。临时密钥已保留；可在 Provider 列表点「重试清理」。`,
      });
    });
  }
  resetProviderAdd();
};

const retryProviderAddCleanup = async () => {
  const pending = providerAddCleanup();
  if (!pending || providerAddCleanupBusy() || providerAddFlowBusy() || store.settingsSaving()) return;
  providerAddCleanupBusy.set(true);
  try {
    const candidate = currentDocument();
    if (!candidate.document) {
      providerAddCleanup.set({ ...pending, reason: candidate.error ?? "配置不可读" });
      store.flash({ tone: "warn", text: `仍无法读取配置：${candidate.error ?? "未知原因"}。` });
      return;
    }
    // The row may have become a formal Provider (or been edited) since the
    // cleanup failed. Only an unchanged, exact draft is safe to delete.
    if (pending.draftId && !providerAddCleanupTargetUnchanged(pending, candidate.document)) {
      providerAddCleanup.set(null);
      store.flash({
        tone: "warn",
        text: "临时草稿已被修改或保存为正式 Provider，已停止清理，未删除任何内容；如仍需要，请到 Provider 列表手动处理。",
      });
      return;
    }
    const result = await cleanupProviderAddDraft(pending.draftId, pending.secrets);
    if (result.ok) {
      providerAddCleanup.set(null);
      store.flash({ tone: "success", text: "遗留的草稿 Provider 与临时密钥已清理。" });
    } else {
      providerAddCleanup.set({
        ...pending,
        reason: result.reason,
        revision: result.draftRemoved ? (store.settings()?.revision ?? null) : pending.revision,
        fingerprint: result.draftRemoved ? "" : pending.fingerprint,
      });
      store.flash({ tone: "warn", text: `清理仍未完成：${result.reason}。` });
    }
  } finally {
    providerAddCleanupBusy.set(false);
  }
};

const addAnotherProvider = () => {
  providerAddFlowToken += 1;
  resetProviderAdd();
  providerAddOpen.set(true);
};

const openProviderAddSavedConfig = () => {
  const id = providerAddSaved()?.ids[0];
  closeProviderAdd(true);
  if (id) openProviderEditor(id);
};

const parseProviderAddImport = () => {
  const result = parseProviderImport(providerAddImportText());
  // A manual parse is a deliberate replacement: a stale file-read error no
  // longer describes what the reader is about to import.
  providerAddImportFileError.set(null);
  // This flow's own probe draft is replaced by the import, so it is not an
  // "already exists" row; every other provider still blocks a duplicate id.
  const draftId = providerAddDraftId();
  const existing = new Set(
    draftProviders()
      .filter((provider) => provider.id !== draftId)
      .map((provider) => provider.id),
  );
  const rows: ImportedProviderRow[] = [];
  const errors = [...result.errors];
  for (const row of result.rows) {
    if (existing.has(row.id)) {
      errors.push(`id「${row.id}」已经存在；导入不会覆盖已有 Provider。`);
    } else {
      rows.push(row);
    }
  }
  providerAddImportRows.set(rows);
  providerAddImportErrors.set(errors);
  providerAddError.set(null);
};

/** The import step offers the platform's file chooser on GUI hosts. A
 * terminal has none: it keeps the paste path and says so, rather than showing
 * an action that cannot work. */
const providerImportFilePickerSupported = () => platform.idiom !== "terminal";

/** Apply one picked or dropped file through the SAME parse/preview pipeline as
 * pasted text: the file only replaces the textarea's content. A result that
 * settles after this flow closed (or left the import step) is dropped, so it
 * cannot attach to the next flow. */
const applyProviderImportFile = async (entry: ProviderImportPickedFile) => {
  const token = providerAddFlowToken;
  const result = await readProviderImportFile(entry);
  if (token !== providerAddFlowToken || !providerAddOpen() || providerAddStep() !== "import") return;
  if (result.error) {
    providerAddImportFileError.set(result.error);
    return;
  }
  providerAddImportFileError.set(null);
  providerAddImportFileName.set(entry.name);
  providerAddImportText.set(result.text);
  parseProviderAddImport();
};

const pickProviderAddImportFile = async () => {
  if (providerAddImportFileBusy() || providerAddFlowBusy()) return;
  if (!providerImportFilePickerSupported()) {
    providerAddImportFileError.set("终端宿主不支持系统文件选择；请把 JSON 粘贴到下方。");
    return;
  }
  const token = providerAddFlowToken;
  providerAddImportFileBusy.set(true);
  providerAddImportFileError.set(null);
  try {
    const picked = await Picker.pickFiles({
      multiple: false,
      limit: 1,
      filters: PROVIDER_IMPORT_FILE_FILTERS,
      maxSize: PROVIDER_IMPORT_MAX_BYTES,
    });
    // A cancelled pick is a normal state: no file, no error, nothing changes.
    if (picked.length === 0) return;
    if (token !== providerAddFlowToken || !providerAddOpen() || providerAddStep() !== "import") return;
    await applyProviderImportFile(picked[0]!);
  } catch (cause) {
    if (token !== providerAddFlowToken || !providerAddOpen() || providerAddStep() !== "import") return;
    providerAddImportFileError.set(providerImportPickFailure(cause));
  } finally {
    providerAddImportFileBusy.set(false);
  }
};

const dropProviderAddImportFile = (event: { files: ProviderImportPickedFile[]; uris: string[] }) => {
  if (providerAddFlowBusy() || providerAddImportFileBusy() || providerAddStep() !== "import") return;
  const first = event.files[0];
  if (!first) {
    // NSH hands file bytes only where the platform can (the web, and promised
    // macOS drags); native desktop drops carry paths only. Never drop that on
    // the floor: name the action that does work.
    if (event.uris.length > 0) {
      providerAddImportFileError.set(
        "这台宿主的拖放只提供文件路径，不能直接读取；请用「选择 JSON 文件…」读取。",
      );
    }
    return;
  }
  providerAddImportFileError.set(null);
  providerAddImportFileBusy.set(true);
  void applyProviderImportFile(first).finally(() => providerAddImportFileBusy.set(false));
};

const importProviderAdd = async () => {
  if (providerAddFlowBusy()) return;
  providerAddBusy.set(true);
  try {
    providerAddError.set(null);
    const rows = providerAddImportRows();
    const errors = providerAddImportErrors();
    if (rows.length === 0) {
      providerAddError.set("没有可导入的 Provider。");
      return;
    }
    if (errors.length > 0) {
      providerAddError.set("先修正导入内容里的错误。");
      return;
    }
    const candidate = currentDocument();
    if (!candidate.document) {
      providerAddError.set(candidate.error ?? "配置不是合法的 JSON，先到「高级」修复原始文档。");
      return;
    }
    const document = candidate.document;
    const draftId = providerAddDraftId();
    const draftSecrets = [...providerAddCreatedSecrets()];
    const allRows = Array.isArray(document.providers) ? [...document.providers] : [];
    // An import started after a probe replaces that temporary draft in the
    // same write, so no half-added row survives the switch.
    const existing = draftId ? allRows.filter((raw) => asRecord(raw).id !== draftId) : allRows;
    const fresh = rows.filter((row) => !existing.some((raw) => asRecord(raw).id === row.id));
    if (fresh.length !== rows.length) {
      providerAddError.set("文档在导入期间发生了变化，请重新解析预览。");
      return;
    }
    document.providers = [...existing, ...fresh.map((row) => JSON.parse(JSON.stringify(row.provider)) as Record<string, unknown>)];
    const selection = asRecord(document.selection);
    const valid =
      typeof selection.modelId === "string" &&
      selection.modelId.length > 0 &&
      (document.providers as unknown[]).some((raw) => {
        const row = asRecord(raw);
        return (
          row.id === selection.providerId &&
          Array.isArray(row.modelIds) &&
          row.modelIds.map(String).includes(String(selection.modelId))
        );
      });
    if (!valid) {
      const first = fresh.find((row) => row.modelIds.length > 0);
      if (first) document.selection = { providerId: first.id, modelId: first.modelIds[0] };
    }
    if (!(await saveCandidate(document))) {
      const issue = store.settingsIssues()[0];
      providerAddError.set(
        saveFailure() ??
          (issue ? `${issue.field ? `${issue.field}：` : ""}${issue.message}` : "导入没有生效：服务端没有确认。"),
      );
      return;
    }
    // The draft row is gone (replaced in the same write); remove only the
    // secrets this flow created that the SAVED document does not reference.
    const savedDocument = store.settings()?.document ?? document;
    for (const secretName of draftSecrets) {
      if (documentUsesSecret(savedDocument, secretName)) continue;
      const deleted = await store.deleteSecret(secretName);
      if (!deleted) {
        store.flash({ tone: "warn", text: `导入成功，但临时密钥 ${secretName} 没有删除；请到「密钥」清理。` });
      }
    }
    providerAddDraftId.set("");
    providerAddCreatedSecrets.set([]);
    providerAddSaved.set({
      kind: "import",
      ids: fresh.map((row) => row.id),
      modelCount: fresh.reduce((count, row) => count + row.modelIds.length, 0),
    });
    providerAddStep.set("success");
    store.flash({ tone: "success", text: `已导入 ${fresh.length} 个 Provider` });
  } finally {
    providerAddBusy.set(false);
  }
};

// ---- the add-provider sheet's UI ------------------------------------------

function ProviderAddStepTrail() {
  const index = (): number => {
    switch (providerAddStep()) {
      case "endpoint":
        return 1;
      case "credential":
        return 2;
      case "discover":
        return 3;
      case "models":
        return 4;
      default:
        return 0;
    }
  };
  const label = (): string => {
    switch (providerAddStep()) {
      case "endpoint":
        return "区域与地址";
      case "credential":
        return "凭据";
      case "discover":
        return "连接测试";
      case "models":
        return "模型";
      default:
        return "";
    }
  };
  return (
    <If when={index() > 0}>
      <Text testID="provider-add-step" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {`第 ${index()} / 4 步 · ${label()}`}
      </Text>
    </If>
  );
}

function ProviderAddPresetTile(props: { preset: () => ProviderPreset }) {
  const added = () => {
    const draftId = providerAddDraftId();
    return draftProviders().some(
      (provider) => provider.id === props.preset().id && provider.id !== draftId,
    );
  };
  const region = () => props.preset().regions[0];
  return (
    <PressRow
      testID={`provider-add-preset-${props.preset().id}`}
      accessibilityLabel={
        added() ? `打开已添加的 ${props.preset().name}` : `添加 ${props.preset().name}`
      }
      disabled={providerAddUnavailable()}
      onPress={() => chooseProviderAddPreset(props.preset())}
      style={{
        flexGrow: windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX ? 0 : 1,
        flexBasis: windowSize().width < MODELS_COMPACT_MAX_WINDOW_PX ? "100%" : column.prose,
        minWidth: 0,
        alignItems: "flex-start",
        padding: space.md,
        borderWidth: 1,
        borderBottomWidth: 1,
        borderColor: color.border,
        borderRadius: radius.lg, ...corners(),
        backgroundColor: color.card,
        gap: space.md,
      }}
    >
      <ProviderLogo
        providerId={props.preset().id}
        size="lg"
        testID={`provider-add-preset-logo-${props.preset().id}`}
        terminalFallback={{ name: props.preset().icon, size: iconSize.md, tint: color.brand }}
      />
      <View style={{ flex: 1, minWidth: 0, gap: space.xxs }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, minWidth: 0 }}>
          <Text
            style={{
              flexShrink: 1,
              minWidth: 0,
              fontSize: typeScale.base,
              fontWeight: weight.semibold,
              color: color.foreground,
              numberOfLines: 1,
              textOverflow: "ellipsis",
            }}
          >
            {props.preset().name}
          </Text>
          <If when={added()}>
            <Badge variant="secondary" label="已添加" />
          </If>
        </View>
        <Text
          style={{
            fontSize: typeScale.sm,
            color: color.mutedForeground,
            numberOfLines: 2,
            textOverflow: "ellipsis",
          }}
        >
          {props.preset().note}
        </Text>
        <Text
          style={{
            fontFamily: font.mono,
            fontSize: typeScale["2xs"],
            color: color.mutedForeground,
            numberOfLines: 1,
            textOverflow: "ellipsis",
          }}
        >
          {endpointHost(region().baseUrl)}
        </Text>
      </View>
    </PressRow>
  );
}

function ProviderAddBrowseStep() {
  const results = () => searchPresets(providerAddQuery());
  return (
    <View style={{ gap: space.lg }}>
      {/* Retained-migration gap: sg InputGroupInput has no autoFocus host prop,
          so the search field uses the sg-backed kit Input with its native icon slot. */}
      <Input
        testID="provider-add-search"
        accessibilityLabel="搜索 Provider 预设"
        icon="search"
        autoFocus
        value={providerAddQuery()}
        placeholder="搜索服务商、地址或模型…"
        onChange={(value) => providerAddQuery.set(value)}
      />
      <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
        <Button
          testID="provider-add-custom"
          variant="outline"
          size="sm"
          icon="plus"
          label="自定义 Provider"
          accessibilityLabel="自定义 Provider"
          onPress={startProviderAddCustom}
          disabled={providerAddUnavailable()}
          style={touchStyle()}
        />
        <Button
          testID="provider-add-import"
          variant="outline"
          size="sm"
          icon="download"
          label="导入…"
          accessibilityLabel="导入 Provider"
          onPress={startProviderAddImport}
          disabled={providerAddUnavailable()}
          style={touchStyle()}
        />
      </View>
      <If when={providerAddLoading()}>
        <Skeleton lines={4} accessibilityLabel={t("settings.models.loading")} testID="provider-add-loading" />
      </If>
      <If when={!providerAddLoading() && !!store.settingsError()}>
        <Notice tone="danger" title={providerAddDenied() ? "没有权限读取模型配置" : "模型配置不可用"} testID="provider-add-settings-error">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {store.settingsError() ?? ""}
          </Text>
          <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
            <Button
              variant="outline"
              size="sm"
              icon="refresh"
              label={t("common.retry")}
              accessibilityLabel={t("settings.models.permission.retryA11y")}
              onPress={() => void store.loadModelsPanel()}
            />
          </View>
        </Notice>
      </If>
      <If
        when={!providerAddLoading() && !store.settingsError() && results().length === 0}
      >
        <Empty accessibilityLabel="没有匹配的 Provider 预设" icon="search" title={`没有找到「${providerAddQuery().trim()}」`} description="可以换一个词，或把它作为自定义 Provider 添加。" action={<><Button
              variant="outline"
              size="sm"
              icon="plus"
              label="自定义 Provider"
              accessibilityLabel="自定义 Provider"
              onPress={startProviderAddCustom}
            /></>} />
      </If>
      <If when={!providerAddLoading() && !store.settingsError() && results().length > 0}>
        <Each of={PRESET_GROUPS} key={(group) => group.kind}>
          {(group) => {
            const rows = () => results().filter((preset) => preset.kind === group().kind);
            return (
              <If when={rows().length > 0}>
                <View style={{ gap: space.sm }}>
                  <View style={{ flexDirection: "row", alignItems: "baseline", gap: space.sm, flexWrap: "wrap" }}>
                    <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                      {group().title}
                    </Text>
                    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                      {group().hint}
                    </Text>
                  </View>
                  <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
                    <Each of={rows()} key={(preset) => preset.id}>
                      {(preset) => <ProviderAddPresetTile preset={preset} />}
                    </Each>
                  </View>
                </View>
              </If>
            );
          }}
        </Each>
      </If>
    </View>
  );
}

function ProviderAddEndpointStep() {
  const preset = () => providerAddPreset();
  const region = () => providerAddRegion();
  const conflict = () => providerAddEndpointConflict();
  return (
    <View style={{ gap: space.lg }}>
      <If when={!!preset()}>
        <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md }}>
          <Icon name={preset()?.icon ?? "spark"} size={iconSize.lg} tint={color.brand} />
          <View style={{ flex: 1, gap: space.xxs }}>
            <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>
              {preset()?.name ?? ""}
            </Text>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{preset()?.note ?? ""}</Text>
          </View>
        </View>
        <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
          <If when={!!providerAddWebsite()}>
            <Button
              variant="link"
              size="sm"
              icon="external"
              label={endpointHost(providerAddWebsite() ?? "")}
              accessibilityLabel="打开服务商主页"
              onPress={() => {
                const url = providerAddWebsite();
                if (url) void openUrl(url).catch(() => {});
              }}
              style={touchStyle()}
            />
          </If>
          <If when={!!providerAddKeysUrl()}>
            <Button
              testID="provider-add-keys-url"
              variant="link"
              size="sm"
              icon="key"
              iconTrailing="external"
              label="获取密钥"
              accessibilityLabel="打开获取密钥页面"
              onPress={() => {
                const url = providerAddKeysUrl();
                if (url) void openUrl(url).catch(() => {});
              }}
              style={touchStyle()}
            />
          </If>
        </View>
      </If>
      <If when={providerAddMode() === "copy"}>
        <Text testID="provider-add-copy-note" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {`复制自 ${providerAddCopyName() ?? "已有 Provider"}；凭据只复制引用，不复制密钥值。`}
        </Text>
      </If>
      <If when={(preset()?.regions.length ?? 0) > 1}>
        <Field label="区域 / 端点" hint="同一个服务在不同区域的端点不同；密钥通常也按区域签发。">
          <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
            <Each of={preset()?.regions ?? []} key={(item) => item.id}>
              {(item) => (
                <Button
                  testID={`provider-add-region-${item().id}`}
                  variant={item().id === region()?.id ? "default" : "outline"}
                  size="sm"
                  selected={item().id === region()?.id}
                  label={item().name}
                  accessibilityLabel={`选择区域 ${item().name}`}
                  onPress={() => chooseProviderAddRegion(item())}
                  style={touchStyle()}
                />
              )}
            </Each>
          </View>
          <If when={!!region()?.note}>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{region()?.note ?? ""}</Text>
          </If>
        </Field>
      </If>
      <Field
        label="接口协议"
        hint={preset() ? "预设决定协议；要换协议请用「自定义 Provider」。" : "选择服务商支持的协议；不确定时用 OpenAI 兼容。"}
      >
        <If
          when={!!preset()}
          else={
            <Select
              testID="provider-add-protocol"
              accessibilityLabel="接口协议"
              size="field"
              items={API_PROTOCOLS.map((item) => ({ ...item, title: protocolLabel(item.value) }))}
              value={providerAddApiType()}
              placeholder="选择协议"
              onChange={(value) => {
                if (value) providerAddApiType.set(value as PresetApiType);
              }}
            />
          }
        >
          <Text testID="provider-add-protocol" style={{ fontSize: typeScale.base, color: color.foreground }}>
            {protocolLabel(providerAddApiType())}
          </Text>
        </If>
      </Field>
      <Field
        label="服务地址"
        required
        error={providerAddBaseUrlError() ?? undefined}
        hint="服务商的接口根地址，例如 https://api.example.com/v1。"
      >
        <Input
          testID="provider-add-endpoint"
          accessibilityLabel="服务地址"
          value={providerAddBaseUrl()}
          placeholder="https://…"
          invalid={!!providerAddBaseUrlError()}
          size="field"
          onChange={(value) => {
            providerAddBaseUrl.set(value);
            providerAddBaseUrlError.set(null);
            providerAddAllowSameEndpoint.set(false);
          }}
        />
      </Field>
      <If when={!!conflict() && !providerAddAllowSameEndpoint()}>
        <Notice tone="warning" title="服务地址重复" testID="provider-add-endpoint-conflict">
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.warning }}>
            这个地址已被 {conflict()?.name ?? ""} 使用
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            如果这是同一个服务的另一把密钥，可以确认共用地址；否则请改地址。
          </Text>
          <Checkbox
            testID="provider-add-endpoint-ack"
            checked={providerAddAllowSameEndpoint()}
            onChange={(checked) => {
              providerAddAllowSameEndpoint.set(checked);
              providerAddBaseUrlError.set(null);
            }}
            label="仍然使用相同地址"
          />
        </Notice>
      </If>
      <If when={providerAddMode() === "copy" && !!conflict()}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          复制会与原 Provider 共用这个地址；id 已改为不冲突的值。
        </Text>
      </If>
    </View>
  );
}

function ProviderAddSummary() {
  const preset = () => providerAddPreset();
  const credential = () => {
    if (providerAddNoKey()) return t("settings.models.credential.none");
    if (providerAddActiveCredentialMode() === "service-key") {
      return providerAddCredentialPreview()
        ? `服务密钥 · ${providerAddCredentialPreview() ?? ""}`
        : "服务密钥（尚未保存）";
    }
    return credentialReferenceDisplay(providerAddCredential()) || "凭据引用未填写";
  };
  return (
    <Card testID="provider-add-summary">
      <CardContent>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <Icon name={preset()?.icon ?? "spark"} size={iconSize.md} tint={color.brand} />
          <View style={{ flex: 1, minWidth: 0 }}>
            <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
              {providerAddName().trim() || displayNameOf(providerAddId())}
            </Text>
            <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
              {providerAddId()}
            </Text>
          </View>
        </View>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          {`${protocolLabel(providerAddApiType())} · ${providerAddBaseUrl()}`}
        </Text>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          {credential()}
        </Text>
      </CardContent>
    </Card>
  );
}

function ProviderAddCredentialStep() {
  const mode = () => (store.secretsAvailable() ? providerAddCredentialMode() : "reference");
  // The logo field's auto-match reads the cached catalog lookups for the
  // flow's declared model ids; fill them with one batched request (issue #710
  // review P2-4/P3) so a returning reader from the probe step sees 自动匹配.
  effect(() => {
    const timer = setTimeout(() => {
      const pending = providerAddModelIds().map((id) => id.trim()).filter((id) => {
        if (!id) return false;
        if (store.catalogLookupPendingFor(id)) return false;
        if (store.catalogLookupFor(id) !== undefined || store.catalogLookupErrorFor(id) !== undefined) return false;
        return true;
      });
      if (pending.length > 0) void store.lookupModelCatalogBatch(pending);
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  return (
    <View style={{ gap: space.lg }}>
      <ProviderAddSummary />
      <FieldGroup>
        <Field
          label="Provider ID"
          required
          error={providerAddIdError() ?? undefined}
          hint="配置里唯一的标识；之后会话选择模型时会用到。"
        >
          <Input
            testID="provider-add-id"
            accessibilityLabel="Provider ID"
            value={providerAddId()}
            placeholder="例如 local-gateway"
            size="field"
            invalid={!!providerAddIdError()}
            disabled={providerAddFlowBusy() || store.settingsSaving()}
            onChange={(value) => {
              providerAddId.set(value);
              providerAddIdError.set(null);
            }}
          />
        </Field>
        <Field label="显示名称" hint="给读者看的名字；留空则用 id。">
          <Input
            testID="provider-add-name"
            accessibilityLabel="显示名称"
            value={providerAddName()}
            placeholder="例如 Local Gateway"
            size="field"
            disabled={providerAddFlowBusy() || store.settingsSaving()}
            onChange={(value) => providerAddName.set(value)}
          />
        </Field>
      </FieldGroup>
      {/* The add flow's logo field (issue #710 review P2-4): same field and
          rasterize → upload → fileId pipeline as the editor; the saved row
          carries only `logo: { fileId }`. */}
      <ProviderLogoField
        prefix="provider-add-logo"
        logo={providerAddLogo}
        providerId={() => providerAddId().trim() || providerAddPresetId()}
        match={() =>
          providerLogoMatchOf({
            providerId: providerAddId().trim() || providerAddPresetId(),
            modelIds: providerAddModelIds(),
            catalogLookups: store.catalogLookups(),
          })
        }
      />
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          {providerAddBaseUrl()}
        </Text>
        <View style={{ flex: 1 }} />
        <Button
          variant="link"
          size="sm"
          label="修改地址"
          accessibilityLabel="返回修改服务地址"
          onPress={() => providerAddStep.set("endpoint")}
        />
      </View>
      <If when={!!providerAddKeysUrl()}>
        <Button
          testID="provider-add-credential-keys-url"
          variant="link"
          size="sm"
          icon="key"
          iconTrailing="external"
          label="获取密钥"
          accessibilityLabel="打开获取密钥页面"
          onPress={() => {
            const url = providerAddKeysUrl();
            if (url) void openUrl(url).catch(() => {});
          }}
          style={[{ alignSelf: "flex-start" }, touchStyle()]}
        />
      </If>
      <Checkbox
        testID="provider-add-no-key"
        checked={providerAddNoKey()}
        onChange={(checked) => {
          providerAddNoKey.set(checked);
          providerAddCredentialError.set(null);
        }}
        label="本机服务，无需密钥"
        disabled={providerAddFlowBusy() || store.settingsSaving()}
      />
      <If when={!providerAddNoKey()}>
        <CredentialField
          mode={mode()}
          onModeChange={(next) => {
            providerAddCredentialMode.set(next);
            providerAddCredentialError.set(null);
            if (next === "reference") providerAddDirectCredential.set("");
          }}
          kind={providerAddCredentialKind()}
          onKindChange={providerAddCredentialKind.set}
          reference={providerAddCredential()}
          onReferenceChange={(value) => {
            providerAddCredential.set(value);
            providerAddCredentialError.set(null);
          }}
          keyValue={providerAddDirectCredential()}
          onKeyValueChange={(value) => {
            providerAddDirectCredential.set(value);
            providerAddCredentialError.set(null);
          }}
          preview={providerAddCredentialPreview()}
          keySaving={store.credentialSaving() === providerAddId().trim()}
          onSaveKey={() => void saveProviderAddKeyNow()}
          secretStorageAvailable={store.secretsAvailable()}
          secretStorageReason={store.secretsReason()}
          envSuggestions={providerAddEnvSuggestions()}
          secretSuggestions={providerAddSecretSuggestions()}
          invalid={!!providerAddCredentialError()}
          error={providerAddCredentialError()}
          disabled={providerAddFlowBusy() || store.settingsSaving()}
          testID="provider-add-credential"
        />
      </If>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        密钥只写不读：保存后输入框清空，界面只留下掩码预览。也可以引用已有的 env / secret 名字。
      </Text>
    </View>
  );
}

function ProviderAddDiscoverStep() {
  const probe = () => store.providerProbes()[providerAddDraftId()];
  const running = () => providerAddBusy() || store.probingProvider() === providerAddDraftId();
  const probeError = () => {
    const error = store.probeError();
    return error && error.providerId === providerAddDraftId() ? error.message : null;
  };
  return (
    <View style={{ gap: space.lg }}>
      <ProviderAddSummary />
      <Notice tone="warning" title="连接测试会保存草稿" testID="provider-add-draft-note">
        <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
          连接测试通过 <Text style={{ fontFamily: font.mono }}>POST /v1/providers/{providerAddId() || "…"}/test</Text>{" "}
          探测服务端模型清单。该接口只接受已保存且完整的 Provider，所以会先把这项配置保存为草稿；完成时用勾选的模型替换，取消时移除草稿与本次写入的临时密钥。
        </Text>
      </Notice>
      <Field
        label="探测用模型 ID"
        required
        hint="探测要求 Provider 至少声明一个模型；成功后会在下一步换成服务端返回的清单。可以填上游清单里的 ID，也可以填它发布的显示名（例如 free），探测后会自动换成 ID。"
      >
        <Input
          testID="provider-add-seed-model"
          accessibilityLabel="探测用模型 ID"
          value={providerAddSeedModel()}
          placeholder="例如 deepseek-v4.1-flash"
          size="field"
          onChange={(value) => providerAddSeedModel.set(value)}
        />
      </Field>
      <If when={running()}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <Spinner size={iconSize.sm} tint={color.brand} />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            正在保存草稿并探测模型清单…
          </Text>
        </View>
      </If>
      <If when={!!probe() && !running()}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <Badge variant={probe()?.ok ? "success" : "warning"} label={probeStatusLabel(probe()?.status ?? "")} />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("settings.models.probe.latency", { latency: probe()?.latencyMs ?? 0, count: probe()?.modelCount ?? 0 })}
          </Text>
        </View>
      </If>
      <If when={!!probeError()}>
        <Notice tone="danger" title="探测请求失败" testID="provider-add-probe-error">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{probeError() ?? ""}</Text>
        </Notice>
      </If>
      <If when={providerAddProbeFailed()}>
        <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
          <Button
            testID="provider-add-manual-models"
            variant="outline"
            size="sm"
            icon="file"
            label="手动填写模型"
            accessibilityLabel="手动填写模型"
            onPress={enterProviderAddManualModels}
            style={touchStyle()}
          />
          <Button
            variant="link"
            size="sm"
            label="返回修改凭据"
            accessibilityLabel="返回修改凭据"
            onPress={() => providerAddStep.set("credential")}
          />
        </View>
      </If>
    </View>
  );
}

function ProviderAddModelsStep() {
  const selected = () => providerAddModelIds();
  const available = () => providerAddAvailableModels();
  // A manual / unprobed model has no probe row; ask the catalog for it so the
  // match card and 参考值 badge are reachable without an extra click. The
  // effect only fires for keys without a completed lookup or an in-flight
  // request, so a reader who was not authenticated / denied (the cached miss
  // or error) is not re-asked in a loop.
  effect(() => {
    if (providerAddStep() !== "models") return;
    const timer = setTimeout(() => {
      // One batched request for the unprobed models that have no cached
      // answer yet (issue #710 review P3: no per-model request burst).
      const pending = providerAddAvailableModels().filter((modelId) => {
        if (providerAddProbeRow(modelId) !== null) return false;
        if (store.catalogLookupPendingFor(modelId)) return false;
        if (store.catalogLookupFor(modelId) !== undefined || store.catalogLookupErrorFor(modelId) !== undefined) return false;
        return true;
      });
      if (pending.length > 0) void store.lookupModelCatalogBatch(pending);
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  // The filter matches both the wire id and the upstream's published label: a
  // reader who knows the model as `free` finds `group/free` without typing the
  // id (issue #82).
  const filtered = () =>
    available().filter((modelId) =>
      probeModelMatchesQuery(providerAddProbeRow(modelId), modelId, providerAddModelQuery()),
    );
  const recommended = () => providerAddPresetModelIds();
  return (
    <View style={{ gap: space.lg }}>
      <ProviderAddSummary />
      <If when={providerAddProbeFailed()}>
        <Notice tone="warning" title={t("settings.models.probe.manualA11y")} testID="provider-add-manual-note">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {t("settings.models.probe.manualNote")}
          </Text>
        </Notice>
      </If>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text testID="provider-add-model-count" style={{ fontSize: typeScale.sm, color: color.foreground }}>
          {`已选 ${selected().length} / ${available().length}`}
        </Text>
        <View style={{ flex: 1 }} />
        <Button
          variant="link"
          size="sm"
          label="全选"
          accessibilityLabel="全选所有模型"
          onPress={() => providerAddModelIds.set(available())}
        />
        <Button
          variant="link"
          size="sm"
          label="清空"
          accessibilityLabel="清空已选模型"
          onPress={() => providerAddModelIds.set([])}
        />
        <If when={recommended().length > 0}>
          <Button
            variant="link"
            size="sm"
            label="仅推荐"
            accessibilityLabel="只选择预设推荐模型"
            onPress={() => {
              const live = new Set(available());
              providerAddModelIds.set(recommended().filter((modelId) => live.has(modelId)));
            }}
          />
        </If>
      </View>
      <If when={available().length > 8}>
        <Input
          testID="provider-add-model-search"
          accessibilityLabel="搜索模型"
          value={providerAddModelQuery()}
          placeholder="搜索模型 ID 或上游显示名…"
          size="field"
          onChange={(value) => providerAddModelQuery.set(value)}
        />
      </If>
      <If when={filtered().length === 0}>
        <Empty accessibilityLabel="没有匹配的模型" icon="search" title={available().length === 0 ? "服务端没有返回模型" : "没有匹配的模型"} description="可以在下面手动添加一个模型 ID；服务端的清单会按实际配置生效。" />
      </If>
      <If when={filtered().length > 0}>
        <View
          testID="provider-add-model-list"
          style={{
            borderWidth: 1,
            borderColor: color.border,
            borderRadius: radius.md, ...corners(),
            padding: space.sm,
            gap: space.xxs,
          }}
        >
          <Each of={filtered()} key={(modelId) => modelId}>
            {(modelId) => {
              const row = () => providerAddProbeRow(modelId());
              return (
                <View style={{ gap: space.xxs, paddingVertical: space.xxs }}>
                  <Checkbox
                    testID={`provider-add-model-${modelId()}`}
                    checked={selected().includes(modelId())}
                    label={probeModelLabel(row(), modelId())}
                    onChange={(checked) => toggleProviderAddModel(modelId(), checked)}
                  />
                  <If when={probeModelLabel(row(), modelId()) !== modelId()}>
                    <Text
                      testID={`provider-add-model-id-${modelId()}`}
                      style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground, paddingLeft: space.lg }}
                    >
                      {modelId()}
                    </Text>
                  </If>
                  <View
                    testID={`provider-add-model-facts-${modelId()}`}
                    style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", paddingLeft: space.lg }}
                  >
                    <Badge
                      testID={`provider-add-model-source-${modelId()}`}
                      variant={row()?.source === "user" || row()?.source === "upstream" ? "success" : row()?.source === "catalog" ? "secondary" : "warning"}
                      label={probeSourceLabel(row()?.source)}
                      accessibilityLabel={`参数来源 ${probeSourceLabel(row()?.source)}`}
                    />
                    <Text
                      testID={`provider-add-model-summary-${modelId()}`}
                      style={{ fontSize: typeScale.xs, color: color.mutedForeground }}
                    >
                      {probeCapabilitySummary(row())}
                    </Text>
                    <Button
                      testID={`provider-add-model-capability-${modelId()}`}
                      variant="link"
                      size="sm"
                      label={row() ? "参数…" : "填写参数…"}
                      accessibilityLabel={t("settings.models.editModelA11y", { name: modelId() })}
                      onPress={() => {
                        providerAddCapabilityOpen.set(modelId());
                        providerAddError.set(null);
                      }}
                    />
                    <Button
                      testID={`provider-add-model-catalog-${modelId()}`}
                      variant="link"
                      size="sm"
                      label={t("settings.models.catalog.ask")}
                      accessibilityLabel={t("settings.models.catalog.askA11y")}
                      disabled={store.catalogLookupPendingFor(modelId())}
                      onPress={() => void store.lookupModelCatalog([modelId()], { force: true })}
                    />
                  </View>
                  <If when={!!store.catalogLookupFor(modelId())?.matched}>
                    <View style={{ paddingLeft: space.lg, gap: space.xs }}>
                      <CatalogMatchCard
                        result={store.catalogLookupFor(modelId())!}
                        testID={`provider-add-model-catalog-card-${modelId()}`}
                        size="sm"
                      />
                      <Button
                        testID={`provider-add-model-catalog-apply-${modelId()}`}
                        variant="outline"
                        size="sm"
                        icon="check"
                        label={t("settings.models.catalog.rowApply")}
                        accessibilityLabel={t("settings.models.catalog.applyDraftA11y")}
                        onPress={() => {
                          const result = store.catalogLookupFor(modelId());
                          if (result?.matched) applyCatalogToProviderAddModel(modelId(), result);
                        }}
                      />
                    </View>
                  </If>
                  <If when={row()?.source === "heuristic"}>
                    <Text
                      testID={`provider-add-model-unrecognized-${modelId()}`}
                      style={{ fontSize: typeScale.xs, color: color.warning, paddingLeft: space.lg }}
                    >
                      未识别：上游与内置目录都没有这个模型的参数，下面是保守默认值，可编辑。
                    </Text>
                  </If>
                </View>
              );
            }}
          </Each>
        </View>
      </If>
      <InputGroup orientation="inline">
        <InputGroupInput
          testID="provider-add-model-input"
          accessibilityLabel="要手动添加的模型 ID"
          value={providerAddModelInput()}
          placeholder="模型 ID，例如 deepseek-v4.1-flash"
          onChange={(value) => providerAddModelInput.set(value)}
          onSubmit={() => addProviderAddManualModel()}
        />
        <InputGroupAddon align="inline-end">
          <Button
            variant="outline"
            size="sm"
            icon="plus"
            label="添加模型"
            accessibilityLabel="添加模型"
            onPress={addProviderAddManualModel}
          />
        </InputGroupAddon>
      </InputGroup>
      <ProviderAddCapabilityPanel />
    </View>
  );
}

/** One model's capability editor inside the models step (issue #76): the six
 * facts the probe reported, editable, with the source spelled out. The "no
 * parameters discovered" state is an explicit empty-state notice: the form
 * opens empty and the reader fills what they know; nothing is pre-filled as if
 * it had been discovered. */
function ProviderAddCapabilityPanel() {
  const modelId = () => providerAddCapabilityOpen();
  const row = () => providerAddProbeRow(modelId());
  const draft = () => providerAddCapabilityDraft(modelId());
  const update = (patch: Partial<ProbeCapabilityDraft>) =>
    setProviderAddCapabilityDraft(modelId(), { ...draft(), ...patch });
  return (
    <If when={!!modelId()}>
      <Card testID="provider-add-capability-panel">
        <CardHeader
          title={`模型参数 · ${modelId()}`}
          description={probeSourceHint(row()?.source)}
          action={
            <Button
              testID="provider-add-capability-close"
              variant="outline"
              size="sm"
              label="收起"
              accessibilityLabel="收起模型参数"
              onPress={() => providerAddCapabilityOpen.set("")}
              style={touchStyle()}
            />
          }
        />
        <CardContent>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
            <Badge
              testID="provider-add-capability-source"
              variant={row()?.source === "heuristic" ? "warning" : "secondary"}
              label={probeSourceLabel(row()?.source)}
              accessibilityLabel={`参数来源 ${probeSourceLabel(row()?.source)}`}
            />
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {probeCapabilitySummary(row())}
            </Text>
          </View>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
            <Button
              testID="provider-add-capability-catalog-ask"
              variant="outline"
              size="sm"
              icon="search"
              label={t("settings.models.catalog.ask")}
              accessibilityLabel={t("settings.models.catalog.askA11y")}
              disabled={store.catalogLookupPendingFor(modelId())}
              onPress={() => void store.lookupModelCatalog([modelId()], { force: true })}
            />
            <If when={store.catalogLookupPendingFor(modelId())}>
              <Spinner size={iconSize.sm} tint={color.brand} />
            </If>
            <If when={!!store.catalogLookupErrorFor(modelId())}>
              <Text style={{ fontSize: typeScale.xs, color: color.warning }}>
                {t("settings.models.catalog.failed", { message: store.catalogLookupErrorFor(modelId()) ?? "" })}
              </Text>
            </If>
          </View>
          <If when={!!store.catalogLookupFor(modelId())}>
            <If
              when={store.catalogLookupFor(modelId())?.matched === true}
              else={
                <Text testID="provider-add-capability-catalog-miss" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {t("settings.models.catalog.noMatch")}
                </Text>
              }
            >
              <CatalogMatchCard
                result={store.catalogLookupFor(modelId())!}
                testID="provider-add-capability-catalog-card"
                size="sm"
              />
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                <Button
                  testID="provider-add-capability-catalog-apply"
                  variant="outline"
                  size="sm"
                  icon="check"
                  label={t("settings.models.catalog.applyDraft")}
                  accessibilityLabel={t("settings.models.catalog.applyDraftA11y")}
                  onPress={() => {
                    const result = store.catalogLookupFor(modelId());
                    if (result?.matched) applyCatalogToProviderAddModel(modelId(), result);
                  }}
                />
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {t("settings.models.catalog.hint")}
                </Text>
              </View>
            </If>
          </If>
          <If when={!row()}>
            <Notice tone="warning" title="没有探测到参数" testID="provider-add-capability-empty">
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
                没有探测到这个模型的参数（它可能是手动添加的，或上游清单里没有它）。下面的字段是空的：填写你确认的能力，留空则按未声明处理。
              </Text>
            </Notice>
          </If>
          <FieldGroup>
            <View style={{ flexDirection: "row", gap: space.md, flexWrap: "wrap" }}>
              <View style={{ flex: 1, minWidth: column.wide }}>
                <Field label="上下文窗口（tokens）" hint="留空 = 未声明。">
                  <Input
                    testID="provider-add-capability-context"
                    accessibilityLabel="模型上下文窗口 tokens"
                    value={draft().contextWindow !== undefined ? String(draft().contextWindow) : ""}
                    placeholder="例如 128000"
                    size="field"
                    onChange={(value) => {
                      const text = value.trim();
                      const parsed = Number(text);
                      update({ contextWindow: text && Number.isFinite(parsed) && parsed > 0 ? Math.floor(parsed) : undefined });
                    }}
                  />
                </Field>
              </View>
              <View style={{ flex: 1, minWidth: column.wide }}>
                <Field label="最大输出（tokens）" hint="留空 = 未声明。">
                  <Input
                    testID="provider-add-capability-max-output"
                    accessibilityLabel="模型最大输出 tokens"
                    value={draft().maxOutputTokens !== undefined ? String(draft().maxOutputTokens) : ""}
                    placeholder="例如 8192"
                    size="field"
                    onChange={(value) => {
                      const text = value.trim();
                      const parsed = Number(text);
                      update({ maxOutputTokens: text && Number.isFinite(parsed) && parsed > 0 ? Math.floor(parsed) : undefined });
                    }}
                  />
                </Field>
              </View>
            </View>
            <Field label={t("settings.models.enforcement.capability")}>
              <View style={{ flexDirection: "row", gap: space.md, flexWrap: "wrap" }}>
                <FlagRow
                  testID="provider-add-capability-tools"
                  label={t("settings.models.enforcement.tools")}
                  checked={draft().supportsTools}
                  onChange={(checked) => update({ supportsTools: checked })}
                />
                <FlagRow
                  testID="provider-add-capability-image"
                  label="图片输入"
                  checked={draft().supportsImage}
                  onChange={(checked) => update({ supportsImage: checked })}
                />
                <FlagRow
                  testID="provider-add-capability-reasoning"
                  label="思考"
                  checked={draft().supportsReasoning}
                  onChange={(checked) =>
                    update({
                      supportsReasoning: checked,
                      reasoningLevels: checked ? normalizeReasoningLevels(draft().reasoningLevels.length > 0 ? draft().reasoningLevels : ["off", "low", "medium", "high"]) : [],
                    })
                  }
                />
              </View>
            </Field>
            <If when={draft().supportsReasoning}>
              <Field label="思考档" hint="该模型接受的档位（升序）；选「无」档表示不支持思考。">
                <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
                  <Each of={CAPABILITY_REASONING_LEVELS} key={(level) => level}>
                    {(level) => {
                      const checked = () => draft().reasoningLevels.includes(level());
                      return (
                        <Badge
                          testID={`provider-add-capability-level-${level()}`}
                          variant={checked() ? "default" : "outline"}
                          label={reasoningLabel(level())}
                          accessibilityLabel={`思考档 ${reasoningLabel(level())}`}
                          onPress={() => {
                            const current = draft().reasoningLevels;
                            update({
                              reasoningLevels: checked()
                                ? current.filter((value) => value !== level())
                                : normalizeReasoningLevels([...current, level()]),
                            });
                          }}
                        />
                      );
                    }}
                  </Each>
                </View>
              </Field>
            </If>
            <Text testID="provider-add-capability-preview" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {`预览：${capabilityDraftSummary(draft())}`}
            </Text>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              保存时只写你改动过的字段：一项都不改就不写规则。
            </Text>
          </FieldGroup>
        </CardContent>
      </Card>
    </If>
  );
}

function ProviderAddImportStep() {
  return (
    <View style={{ gap: space.lg }} onFileDrop={(event) => dropProviderAddImportFile(event)}>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        接受一个 provider 对象、一个 provider 数组，或带 providers 数组的文档；只会追加 providers，不导入 selection / rules。
      </Text>
      <If when={providerImportFilePickerSupported()}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
          <Button
            testID="provider-add-import-file"
            variant="outline"
            size="sm"
            icon="download"
            label="选择 JSON 文件…"
            accessibilityLabel="选择 Provider JSON 文件"
            loading={providerAddImportFileBusy()}
            disabled={providerAddFlowBusy() || providerAddImportFileBusy()}
            onPress={() => void pickProviderAddImportFile()}
          />
          <Text testID="provider-add-import-file-hint" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {platform.os === "web" && platform.desktop
              ? "读取后自动解析预览；也可以直接粘贴 JSON，或把文件拖到这里。"
              : "读取后自动解析预览；也可以直接粘贴 JSON。文件请用「选择 JSON 文件…」读取。"}
          </Text>
        </View>
      </If>
      <If when={!providerImportFilePickerSupported()}>
        <Text testID="provider-add-import-file-unsupported" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          终端宿主不支持系统文件选择；请把 JSON 粘贴到下方。
        </Text>
      </If>
      <If when={!!providerAddImportFileName()}>
        <Text testID="provider-add-import-file-name" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {`已读取文件：${providerAddImportFileName()}`}
        </Text>
      </If>
      <If when={!!providerAddImportFileError()}>
        <Notice tone="danger" title="文件导入失败" testID="provider-add-import-file-error">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {providerAddImportFileError() ?? ""}
          </Text>
        </Notice>
      </If>
      <Textarea
        testID="provider-add-import-text"
        accessibilityLabel="粘贴 Provider JSON"
        rows={7}
        value={providerAddImportText()}
        placeholder={`{\n  "id": "local-gw",\n  "api": { "type": "openai-chat-completions", "baseUrl": "https://gw.example/v1" },\n  "access": { "type": "api-key", "env": "LOCAL_KEY" },\n  "modelIds": ["deepseek-v4.1-flash"]\n}`}
        onChange={(value) => {
          providerAddImportText.set(value);
          providerAddImportRows.set([]);
          providerAddImportErrors.set([]);
          providerAddImportFileName.set("");
          providerAddImportFileError.set(null);
          providerAddError.set(null);
        }}
      />
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Button
          testID="provider-add-import-parse"
          variant="outline"
          size="sm"
          icon="search"
          label="解析预览"
          accessibilityLabel="解析导入内容"
          onPress={parseProviderAddImport}
        />
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {providerAddImportRows().length > 0 ? `${providerAddImportRows().length} 个可导入` : "尚未解析"}
        </Text>
      </View>
      <If when={providerAddImportErrors().length > 0}>
        <Notice tone="danger" title="导入内容有错误" testID="provider-add-import-errors">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {providerAddImportErrors().join("\n")}
          </Text>
        </Notice>
      </If>
      <If when={providerAddImportRows().length > 0}>
        <Card testID="provider-add-import-preview">
          <CardContent>
            <Each of={providerAddImportRows()} key={(row) => row.id}>
              {(row) => (
                <View style={{ gap: space.xxs, paddingVertical: space.xs }}>
                  <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>
                    {row().name ?? row().id}
                  </Text>
                  <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
                    {`${row().id} · ${protocolLabel(row().apiType)} · ${row().baseUrl} · ${row().modelIds.length} 个模型`}
                  </Text>
                </View>
              )}
            </Each>
          </CardContent>
        </Card>
      </If>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        支持 .json 文件；其它应用的配置目录导入将在后续版本提供。
      </Text>
    </View>
  );
}

function ProviderAddSuccessStep() {
  const saved = () => providerAddSaved();
  return (
    <View style={{ gap: space.lg, alignItems: "center" }}>
      <View
        style={{
          width: box.success,
          height: box.success,
          borderRadius: radius.pill,
          backgroundColor: color.successTint,
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        <Icon name="check" size={24} tint={color.success} />
      </View>
      <Text
        testID="provider-add-success-title"
        style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}
      >
        {saved()?.kind === "import"
          ? `已导入 ${saved()?.ids.length ?? 0} 个 Provider`
          : `已添加 ${saved()?.name ?? ""}`}
      </Text>
      <Card testID="provider-add-success-summary" style={{ alignSelf: "stretch" }}>
        <CardContent>
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
            {(saved()?.ids ?? []).join("、")}
          </Text>
          <If when={!!saved()?.endpoint}>
            <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
              {saved()?.endpoint ?? ""}
            </Text>
          </If>
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {saved()?.kind === "import"
              ? `${saved()?.modelCount ?? 0} 个模型随导入写入；没有模型的 Provider 会显示「未配置」。`
              : `${saved()?.modelCount ?? 0} 个模型已启用；密钥只写不读。`}
          </Text>
        </CardContent>
      </Card>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        卡片上的「配置」可以继续改模型、探测或删除；「复制」会新建一个不冲突的副本。
      </Text>
    </View>
  );
}

function ProviderAddFooter() {
  const step = () => providerAddStep();
  return (
    <>
      <If when={step() === "browse"}>
        <Button variant="outline" label="关闭" accessibilityLabel="关闭添加 Provider" disabled={providerAddFlowBusy()} onPress={() => closeProviderAdd()} style={touchStyle()} />
      </If>
      <If when={step() === "endpoint"}>
        <Button variant="outline" size="field" icon="chevron-left" label="返回" accessibilityLabel="返回预设列表" disabled={providerAddFlowBusy()} onPress={() => providerAddStep.set("browse")} style={touchStyle()} />
        <Button variant="outline" size="field" label="取消" accessibilityLabel="取消添加" disabled={providerAddFlowBusy()} onPress={() => closeProviderAdd()} style={touchStyle()} />
        <Button testID="provider-add-next" size="field" icon="chevron-right" label="继续" accessibilityLabel="继续填写凭据" disabled={providerAddFlowBusy()} onPress={continueProviderAddFromEndpoint} style={touchStyle()} />
      </If>
      <If when={step() === "credential"}>
        <Button variant="outline" size="field" icon="chevron-left" label="返回" accessibilityLabel="返回区域与地址" disabled={providerAddFlowBusy()} onPress={() => providerAddStep.set("endpoint")} style={touchStyle()} />
        <Button variant="outline" size="field" label="取消" accessibilityLabel="取消添加" disabled={providerAddFlowBusy()} onPress={() => closeProviderAdd()} style={touchStyle()} />
        <Button testID="provider-add-continue" size="field" icon="chevron-right" label="下一步" accessibilityLabel="进入连接测试" disabled={providerAddFlowBusy()} onPress={continueProviderAddFromCredential} style={touchStyle()} />
      </If>
      <If when={step() === "discover"}>
        <Button variant="outline" size="field" icon="chevron-left" label="返回" accessibilityLabel="返回凭据" disabled={providerAddFlowBusy()} onPress={() => providerAddStep.set("credential")} style={touchStyle()} />
        <Button variant="outline" size="field" label="取消" accessibilityLabel="取消添加" disabled={providerAddFlowBusy()} onPress={() => closeProviderAdd()} style={touchStyle()} />
        <Button
          testID="provider-add-probe"
          size="field"
          icon="refresh"
          label={providerAddProbeFailed() ? "重试连接测试" : "保存草稿并连接测试"}
          accessibilityLabel="保存草稿并连接测试"
          loading={providerAddBusy()}
          disabled={providerAddFlowBusy()}
          onPress={() => void runProviderAddProbe()}
          style={touchStyle()}
        />
      </If>
      <If when={step() === "models"}>
        <Button variant="outline" size="field" icon="chevron-left" label="返回" accessibilityLabel="返回连接测试" disabled={providerAddFlowBusy()} onPress={() => providerAddStep.set("discover")} style={touchStyle()} />
        <Button variant="outline" size="field" label="取消" accessibilityLabel="取消添加" disabled={providerAddFlowBusy()} onPress={() => closeProviderAdd()} style={touchStyle()} />
        <Button
          testID="provider-add-finish"
          size="field"
          icon="check"
          label="保存并完成"
          accessibilityLabel="保存所选模型并完成"
          loading={providerAddBusy()}
          disabled={providerAddFlowBusy()}
          onPress={() => void finishProviderAdd()}
          style={touchStyle()}
        />
      </If>
      <If when={step() === "import"}>
        <Button variant="outline" size="field" icon="chevron-left" label="返回" accessibilityLabel="返回预设列表" disabled={providerAddFlowBusy()} onPress={() => providerAddStep.set("browse")} style={touchStyle()} />
        <Button variant="outline" size="field" label="取消" accessibilityLabel="取消导入" disabled={providerAddFlowBusy()} onPress={() => closeProviderAdd()} style={touchStyle()} />
        <Button
          testID="provider-add-import-save"
          size="field"
          icon="check"
          label="导入并保存"
          accessibilityLabel="导入并保存"
          loading={providerAddBusy()}
          disabled={providerAddFlowBusy() || providerAddImportFileBusy() || providerAddImportRows().length === 0 || providerAddImportErrors().length > 0}
          onPress={() => void importProviderAdd()}
          style={touchStyle()}
        />
      </If>
      <If when={step() === "success"}>
        <Button variant="outline" size="field" label="完成" accessibilityLabel="完成添加" onPress={() => closeProviderAdd(true)} style={touchStyle()} />
        <Button variant="outline" size="field" icon="plus" label="再添加一个" accessibilityLabel="再添加一个 Provider" onPress={addAnotherProvider} style={touchStyle()} />
        <Button size="field" label="查看配置" accessibilityLabel="查看刚添加的 Provider 配置" onPress={openProviderAddSavedConfig} style={touchStyle()} />
      </If>
    </>
  );
}

function ProviderAddStateNotices() {
  return (
    <>
      <If when={providerAddStep() !== "browse" && !!store.settingsError()}>
        <Notice tone="danger" title={providerAddDenied() ? "没有权限读取模型配置" : "模型配置不可用"} testID="provider-add-settings-error">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{store.settingsError() ?? ""}</Text>
          <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
            <Button variant="outline" size="sm" icon="refresh" label={t("common.retry")} accessibilityLabel={t("settings.models.permission.retryA11y")} onPress={() => void store.loadModelsPanel()} />
          </View>
        </Notice>
      </If>
      <If when={providerAddStep() !== "browse" && !!providerAddError()}>
        <Notice tone="danger" title="添加 Provider 失败" testID="provider-add-error">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{providerAddError() ?? ""}</Text>
        </Notice>
      </If>
    </>
  );
}

function ProviderAddDialog() {
  return (
    <Dialog
      testID="provider-add-dialog"
      open={providerAddOpen()}
      // sg Dialog takes its width from `width`/`size` (`maxWidth` only caps).
      // `width` carries the product's dialog width: the browse grid keeps its
      // columns at 1440, and sg's own 92% cap still fits the panel inside 390.
      width={overlay.dialog}
      maxHeight={overlay.tall}
      title={providerAddTitle()}
      description={providerAddDescription()}
      // The busy flow refuses native Escape/backdrop/close-button dismissal
      // through the adapter guard: the sg layer re-opens while closeProviderAdd
      // would early-return (the base dialog's closeOnEscape={!busy} guard).
      closeGuard={providerAddFlowBusy}
      onOpenChange={(open) => {
        if (!open) closeProviderAdd();
      }}
      footer={<ProviderAddFooter />}
    >
      <ProviderAddStepTrail />
      <ProviderAddStateNotices />
      <If when={providerAddStep() === "browse"}>
        <ProviderAddBrowseStep />
      </If>
      <If when={providerAddStep() === "endpoint"}>
        <ProviderAddEndpointStep />
      </If>
      <If when={providerAddStep() === "credential"}>
        <ProviderAddCredentialStep />
      </If>
      <If when={providerAddStep() === "discover"}>
        <ProviderAddDiscoverStep />
      </If>
      <If when={providerAddStep() === "models"}>
        <ProviderAddModelsStep />
      </If>
      <If when={providerAddStep() === "import"}>
        <ProviderAddImportStep />
      </If>
      <If when={providerAddStep() === "success"}>
        <ProviderAddSuccessStep />
      </If>
    </Dialog>
  );
}

// ---- the second level: one model's metadata -------------------------------

/** A checkbox row that writes a modality/capability flag. */
function FlagRow(props: { testID: string; label: string; checked: boolean; onChange: (checked: boolean) => void }) {
  return (
    <View style={{ minWidth: column.metric, flexGrow: 1, flexBasis: "auto" }}>
      <Switch
        testID={props.testID}
        checked={props.checked}
        onChange={props.onChange}
        label={props.label}
      />
    </View>
  );
}

/** The per-model metadata editor (change keel-model-catalog C): family, context
 * window / max output, input/output modalities, the three capability flags and
 * the price list. It writes ONE `providerModelRules` entry (the node whose match
 * is the exact (providerId, modelId)), so a save cannot alter another model.
 * Never a raw JSON editor. */
function ModelMetadataDialog() {
  const open = () => modelEditorOpen();
  // The resolved settings view, not the executable registry: it is the only
  // projection that carries the models this editor exists to fix.
  const model = () =>
    resolvedModelOf(store.providers(), modelEditorProviderId(), modelEditorModelId());
  const provider = () =>
    store.providers().find((row) => row.providerId === modelEditorProviderId());
  /** Why this model is not (fully) available, or null when it is. A model the
   * settings view does not carry has no facts to seed: the dialog says so
   * instead of showing a blank form whose save would overwrite capabilities. */
  const availability = (): string | null => {
    if (!store.registryLoaded()) return "正在读取服务端解析结果…";
    const row = model();
    const resolved = provider();
    // The server leaves a complete provider Executable when its credential
    // cannot be resolved; the issue is the fact that says so.
    const credentialIssue = resolved?.issues?.find((issue) =>
      /^access(\.(env|ref))?$/.test(issue.field),
    );
    if (credentialIssue) {
      // The copy sentences end with 。 already; the template owns the sentence
      // break, so strip one rather than printing 。。.
      const reason = issueCopy(credentialIssue).replace(/。$/, "");
      return `尚不可用（缺少凭据）：${reason}。未修改的字段不会被写回。`;
    }
    // Provider completeness is its own fact on the server: a fully-described
    // model can still be `executable: true` under a provider missing its API
    // base URL or a usable access declaration (ProviderViews keeps it). The
    // summary must not claim the model is unusable only for credentials.
    if (resolved && resolved.executable === false) {
      const issue = resolved.issues?.[0];
      const copy = issue ? issueCopy(issue).replace(/。$/, "") : "接口地址或凭据声明没有通过校验";
      return `尚不可用（Provider 配置不完整）：${copy}。未修改的字段不会被写回。`;
    }
    if (!row) {
      const issue = resolved?.issues?.[0]?.message;
      return issue
        ? `尚不可用：${issue}。未修改的字段不会被写回。`
        : "尚不可用：服务端没有返回这个模型的解析结果（Provider 可能被隐藏或配置未生效）。未修改的字段不会被写回。";
    }
    if (row.enabled === false) {
      return "已停用：这个模型当前不会被执行，事实仍可编辑；未修改的字段不会被写回。";
    }
    if (row.executable === false) {
      const issue = row.issues?.[0]?.message ?? resolved?.issues?.[0]?.message;
      return `当前不可执行${issue ? `：${issue}` : "（能力声明不完整）"}；未修改的字段不会被写回。`;
    }
    return null;
  };
  const title = () => `模型参数 · ${displayNameOf(modelEditorModelId())}`;
  /** The summary at the dialog's top: the same four facts as the card, from
   * the draft so an edit is reflected before it is saved. */
  const editorFacts = (): ModelFacts => {
    const context = Number(modelEditorContextWindow().trim());
    const maxOutput = Number(modelEditorMaxOutput().trim());
    return modelFactsOf({
      contextWindow:
        modelEditorContextWindow().trim() !== "" && Number.isFinite(context) && context > 0
          ? context
          : undefined,
      maxOutputTokens:
        modelEditorMaxOutput().trim() !== "" && Number.isFinite(maxOutput) && maxOutput > 0
          ? maxOutput
          : undefined,
      pricing: {
        currency: modelEditorCurrency().trim() || undefined,
        input: previewPrice(modelEditorInputPrice()),
        output: previewPrice(modelEditorOutputPrice()),
        free: modelEditorFree() ? true : undefined,
      },
    });
  };
  const familyItems = (): SelectItem[] => [
    { value: "inherit", title: "继承 Provider 的家族" },
    ...MODEL_FAMILIES.map((family) => ({ value: family.value, title: family.title })),
  ];
  const currencyItems = (): SelectItem[] => {
    const declared = modelEditorCurrency().trim();
    const items: SelectItem[] = [{ value: "", title: "未声明" }];
    for (const code of PRICING_CURRENCIES) items.push({ value: code, title: code });
    if (declared && !PRICING_CURRENCIES.includes(declared)) {
      items.push({ value: declared, title: declared });
    }
    return items;
  };
  return (
    <Dialog
      testID="model-metadata-dialog"
      open={open()}
      maxHeight={overlay.settings}
      title={title()}
      description="改这一个模型的事实并立即生效。"
      onOpenChange={(open) => {
        if (!open) closeModelEditor();
      }}
      footer={
        <>
          <Button
            testID="model-metadata-cancel"
            variant="outline"
            label="取消"
            accessibilityLabel="取消模型参数编辑"
            disabled={store.settingsSaving()}
            onPress={closeModelEditor}
          />
          <Button
            testID="model-metadata-save"
            icon="check"
            label="保存并生效"
            accessibilityLabel="保存模型参数"
            loading={store.settingsSaving()}
            disabled={store.settingsSaving()}
            onPress={() => void saveModelMetadata()}
          />
        </>
      }
    >
      <SaveFeedback />
      <If when={!!modelEditorError()}>
        <Notice tone="danger" title="模型参数不可保存">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{modelEditorError() ?? ""}</Text>
        </Notice>
      </If>
      <Text
        style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}
      >
        {`${modelEditorProviderId()}/${modelEditorModelId()}`}
      </Text>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Button
          testID="model-catalog-ask"
          variant="outline"
          size="sm"
          icon="search"
          label={t("settings.models.catalog.ask")}
          accessibilityLabel={t("settings.models.catalog.askA11y")}
          disabled={store.catalogLookupPendingFor(modelEditorModelId())}
          onPress={() => void store.lookupModelCatalog([modelEditorModelId()], { force: true })}
        />
        <If when={store.catalogLookupPendingFor(modelEditorModelId())}>
          <Spinner size={iconSize.sm} tint={color.brand} />
        </If>
      </View>
      <If when={!!store.catalogLookupErrorFor(modelEditorModelId())}>
        <Notice tone="warning" title={t("settings.models.catalog.title")} testID="model-catalog-error">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {t("settings.models.catalog.failed", { message: store.catalogLookupErrorFor(modelEditorModelId()) ?? "" })}
          </Text>
        </Notice>
      </If>
      <If when={!!store.catalogLookupFor(modelEditorModelId())}>
        <View style={{ gap: space.xs }}>
          <If
            when={store.catalogLookupFor(modelEditorModelId())?.matched === true}
            else={
              <Text testID="model-catalog-miss" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {t("settings.models.catalog.noMatch")}
              </Text>
            }
          >
            <CatalogMatchCard result={store.catalogLookupFor(modelEditorModelId())!} testID="model-editor-catalog-card" />
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
              <Button
                testID="model-editor-catalog-apply"
                variant="outline"
                size="sm"
                icon="check"
                label={t("settings.models.catalog.applyDraft")}
                accessibilityLabel={t("settings.models.catalog.applyDraftA11y")}
                onPress={() => {
                  const result = store.catalogLookupFor(modelEditorModelId());
                  if (result?.matched) applyCatalogToModelEditor(result);
                }}
              />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {modelEditorCatalogApplied() ? t("settings.models.catalog.applied") : t("settings.models.catalog.hint")}
              </Text>
            </View>
          </If>
        </View>
      </If>
      <ModelFactsBlock facts={editorFacts()} testID="model-editor-facts" title="摘要" />
      <If when={availability() !== null}>
        <Notice
          tone="warning"
          title="模型尚不可用"
          testID="model-unavailable-note"
        >
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {availability() ?? ""}
          </Text>
        </Notice>
      </If>
      <FieldGroup>
        <View style={{ flexDirection: "row", gap: space.md, flexWrap: "wrap" }}>
          <View style={{ flex: 1, minWidth: column.wide }}>
            <Field label="上下文窗口（tokens）">
              <Input
                testID="model-context-window"
                accessibilityLabel="上下文窗口 tokens"
                value={modelEditorContextWindow()}
                placeholder="例如 128000（留空为未声明）"
                onChange={(value) => modelEditorContextWindow.set(value)}
              />
            </Field>
          </View>
          <View style={{ flex: 1, minWidth: column.wide }}>
            <Field label="最大输出（tokens）">
              <Input
                testID="model-max-output"
                accessibilityLabel="最大输出 tokens"
                value={modelEditorMaxOutput()}
                placeholder="例如 8192（留空为未声明）"
                onChange={(value) => modelEditorMaxOutput.set(value)}
              />
            </Field>
          </View>
        </View>

        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
          <Label label="价格（每 1M tokens）" />
          <View style={{ flex: 1 }} />
          <Switch
            testID="model-pricing-free"
            checked={modelEditorFree()}
            onChange={(checked) => modelEditorFree.set(checked)}
            label="免费 / 零价"
          />
          <Button
            testID="model-pricing-clear"
            variant="ghost"
            size="sm"
            icon="x"
            label="清除价格"
            accessibilityLabel="清除价格声明"
            onPress={() => {
              modelEditorCurrency.set("");
              modelEditorInputPrice.set("");
              modelEditorOutputPrice.set("");
              modelEditorCacheRead.set("");
              modelEditorCacheWrite.set("");
              modelEditorFree.set(false);
              modelEditorNotes.set("");
            }}
          />
        </View>
        <View style={{ flexDirection: "row", gap: space.md, flexWrap: "wrap" }}>
          <View style={{ flex: 1, minWidth: column.prose }}>
            <Field label="币种" hint="ISO-4217 三位代码；留空只显示数字。">
              <Select
                testID="model-pricing-currency"
                accessibilityLabel="价格币种"
                items={currencyItems()}
                value={modelEditorCurrency()}
                onChange={(value) => modelEditorCurrency.set(value ?? "")}
              />
            </Field>
          </View>
          <View style={{ flex: 1, minWidth: column.field }}>
            <Field label="输入">
              <Input
                testID="model-pricing-input"
                accessibilityLabel="输入价格每 1M tokens"
                value={modelEditorInputPrice()}
                placeholder="例如 0.27"
                onChange={(value) => modelEditorInputPrice.set(value)}
              />
            </Field>
          </View>
          <View style={{ flex: 1, minWidth: column.field }}>
            <Field label="输出">
              <Input
                testID="model-pricing-output"
                accessibilityLabel="输出价格每 1M tokens"
                value={modelEditorOutputPrice()}
                placeholder="例如 1.10"
                onChange={(value) => modelEditorOutputPrice.set(value)}
              />
            </Field>
          </View>
        </View>
        <View style={{ flexDirection: "row", gap: space.md, flexWrap: "wrap" }}>
          <View style={{ flex: 1, minWidth: column.field }}>
            <Field label="缓存读取">
              <Input
                testID="model-pricing-cache-read"
                accessibilityLabel="缓存读取价格每 1M tokens"
                value={modelEditorCacheRead()}
                placeholder="例如 0.07"
                onChange={(value) => modelEditorCacheRead.set(value)}
              />
            </Field>
          </View>
          <View style={{ flex: 1, minWidth: column.field }}>
            <Field label="缓存写入">
              <Input
                testID="model-pricing-cache-write"
                accessibilityLabel="缓存写入价格每 1M tokens"
                value={modelEditorCacheWrite()}
                placeholder="例如 0.27"
                onChange={(value) => modelEditorCacheWrite.set(value)}
              />
            </Field>
          </View>
          <View style={{ flex: 2, minWidth: column.prose }}>
            <Field label="备注" hint="例如 off-peak 折扣、价格来源；只用于展示。">
              <Input
                testID="model-pricing-notes"
                accessibilityLabel="价格备注"
                value={modelEditorNotes()}
                placeholder="例如 list price"
                maxLength={200}
                onChange={(value) => modelEditorNotes.set(value)}
              />
            </Field>
          </View>
        </View>
        <Text
          testID="model-pricing-preview"
          style={{ fontSize: typeScale.sm, color: color.mutedForeground }}
        >
          {`预览：${priceSummary({
            currency: modelEditorCurrency().trim() || undefined,
            input: previewPrice(modelEditorInputPrice()),
            output: previewPrice(modelEditorOutputPrice()),
            free: modelEditorFree(),
            notes: modelEditorNotes().trim() || undefined,
          })}`}
        </Text>

        {/* sg-v2.11.0: this disclosure sits in ModelMetadataDialog's
            FieldGroup (a dialog, not a Card), so it keeps the default
            `framed` face — the one outer face here is the disclosure's own
            panel. The four Card-hosted disclosures use `variant="bare"`. */}
        <Collapsible
          open={modelAdvancedOpen()}
          accessibilityLabel="高级模型参数"
          title={t("settings.models.advanced.modelTitle")}
          description={t("settings.models.advanced.modelDescription")}
          icon="sliders-horizontal"
          testID="model-advanced"
          onOpenChange={(next) => modelAdvancedOpen.set(next)}
        >
            <View style={{ gap: space.md }}>
        <Field label="模型家族">
          <Select
            testID="model-family"
            accessibilityLabel="模型家族"
            items={familyItems()}
            value={modelEditorFamily()}
            onChange={(value) => {
              if (value !== null) modelEditorFamily.set(value);
            }}
          />
        </Field>
        <Field label="可接受的输入" hint="按此声明分发附件；未声明的模型按纯文本处理。">
          <View style={{ flexDirection: "row", gap: space.md, flexWrap: "wrap" }}>
            <Each of={INPUT_MODALITIES} key={(row) => row.key}>
              {(row) => (
                <FlagRow
                  testID={`model-input-${row().key}`}
                  label={row().label}
                  checked={modelEditorInputs()[row().key] === true}
                  onChange={(checked) => modelEditorInputs.set({ ...modelEditorInputs(), [row().key]: checked })}
                />
              )}
            </Each>
          </View>
        </Field>
        <Field label="输出模态" hint="模型产出的类型；文本模型只声明文本。">
          <View style={{ flexDirection: "row", gap: space.md, flexWrap: "wrap" }}>
            <Each of={OUTPUT_MODALITIES} key={(row) => row.key}>
              {(row) => (
                <FlagRow
                  testID={`model-output-${row().key}`}
                  label={row().label}
                  checked={modelEditorOutputs()[row().key] === true}
                  onChange={(checked) => modelEditorOutputs.set({ ...modelEditorOutputs(), [row().key]: checked })}
                />
              )}
            </Each>
          </View>
        </Field>
        <Field label="思考档" hint="该模型接受的思考档位（升序）；全不选 = 未声明。请求补丁由文档保留。">
          <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
            <Each of={REASONING_LEVELS} key={(level) => level}>
              {(level) => {
                const checked = () => modelEditorReasoningLevels().includes(level());
                return (
                  <Badge
                    testID={`model-reasoning-${level()}`}
                    variant={checked() ? "default" : "outline"}
                    label={reasoningLabel(level())}
                    accessibilityLabel={`思考档 ${reasoningLabel(level())}`}
                    onPress={() => {
                      const current = modelEditorReasoningLevels();
                      modelEditorReasoningLevels.set(
                        checked()
                          ? current.filter((value) => value !== level())
                          : normalizeReasoningLevels([...current, level()]),
                      );
                    }}
                  />
                );
              }}
            </Each>
          </View>
        </Field>
        <Field label={t("settings.models.enforcement.capability")} hint={t("settings.models.enforcement.capabilityHint")}>
          <View style={{ flexDirection: "row", gap: space.md, flexWrap: "wrap" }}>
            <FlagRow
              testID="model-capability-tool"
              label={t("settings.models.enforcement.tools")}
              checked={modelEditorToolCall()}
              onChange={(checked) => modelEditorToolCall.set(checked)}
            />
            <FlagRow
              testID="model-capability-json"
              label="JSON Schema 输出"
              checked={modelEditorJsonSchema()}
              onChange={(checked) => modelEditorJsonSchema.set(checked)}
            />
            <FlagRow
              testID="model-capability-websearch"
              label="原生联网搜索"
              checked={modelEditorWebSearch()}
              onChange={(checked) => modelEditorWebSearch.set(checked)}
            />
          </View>
        </Field>
            </View>
        </Collapsible>
      </FieldGroup>
    </Dialog>
  );
}

// ---- the second level: the default selection ------------------------------

function ChangeDefaultDialog() {
  const providers = () => draftProviders();
  const modelItems = (): SelectItem[] => {
    const provider = providers().find((row) => row.id === replaceProviderId());
    return (provider?.modelIds ?? []).map((modelId) => {
      const resolved = store
        .models()
        .find((model) => model.providerId === provider?.id && model.modelId === modelId);
      const unavailable = resolved?.selectable === false;
      // The row's label carries the facts a reader compares by: context/max
      // output and the price summary. The id is never the primary label.
      const facts = resolved
        ? ` · ${windowSummary(resolved)} · ${priceSummary(resolved.pricing)}`
        : "";
      const free = isFree(resolved?.pricing) ? "（免费）" : "";
      return {
        value: modelId,
        title: `${displayNameOf(modelId)}${free}${facts}${unavailable ? "（不可执行）" : ""}`,
        disabled: unavailable,
      };
    });
  };
  const reasoningItems = (): SelectItem[] => {
    const model = store
      .models()
      .find(
        (row) =>
          row.providerId === replaceProviderId() && row.modelId === replaceModelId(),
      );
    const levels = model?.options?.reasoningLevel?.values ?? [];
    return [
      { value: "", title: "不指定" },
      ...levels.map((level) => ({ value: level, title: reasoningLabel(level) })),
    ];
  };
  return (
    <Dialog
      testID="default-model-dialog"
      open={replaceOpen()}
      maxHeight={overlay.dialog}
      title={t("settings.models.changeA11y")}
      description="保存后新的默认选择立即生效；在飞的任务继续用旧配置跑完。"
      onOpenChange={(open) => {
        if (!open) replaceOpen.set(false);
      }}
      footer={
        <>
          <Button
            variant="outline"
            size="field"
            label="取消"
            accessibilityLabel="取消更换默认模型"
            disabled={store.settingsSaving()}
            onPress={() => replaceOpen.set(false)}
            style={touchStyle()}
          />
          <Button
            size="field"
            icon="check"
            label="保存并生效"
            accessibilityLabel="保存默认模型"
            loading={store.settingsSaving()}
            disabled={store.settingsSaving() || providers().length === 0}
            onPress={() => void saveReplacement()}
            style={touchStyle()}
          />
        </>
      }
    >
      <SaveFeedback />
      <If when={providers().length === 0}>
        <Notice tone="warning" title={t("settings.models.providers.emptyTitle")}>
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            先在列表里添加一个，再选默认模型。
          </Text>
        </Notice>
      </If>
      <If when={!!replaceError()}>
        <Notice tone="danger" title="默认模型未保存">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{replaceError() ?? ""}</Text>
        </Notice>
      </If>
      <FieldGroup>
        <Field label="服务商" hint="来自当前配置的服务商。">
          <Select
            testID="default-provider"
            accessibilityLabel="默认服务商"
            size="field"
            items={providers().map((provider) => ({
              value: provider.id,
              title: providerNameOf(provider),
            }))}
            value={replaceProviderId()}
            placeholder="选择服务商"
            onChange={(value) => {
              if (value) chooseReplaceProvider(value);
            }}
          />
        </Field>
        <Field
          label="模型"
          hint={
            modelItems().length === 0
              ? "该服务商还没有声明模型。"
              : "不可执行的模型会标明原因并禁用。"
          }
        >
          <Select
            testID="default-model"
            accessibilityLabel="默认模型"
            size="field"
            items={modelItems()}
            value={replaceModelId()}
            disabled={modelItems().length === 0}
            placeholder="选择模型"
            onChange={(value) => {
              if (value) chooseReplaceModel(value);
            }}
          />
        </Field>
        <Field label="思考档" hint="只列出该模型声明的档位；不指定则用模型默认。">
          <Select
            testID="default-reasoning"
            accessibilityLabel="默认思考档"
            size="field"
            items={reasoningItems()}
            value={replaceReasoning()}
            disabled={reasoningItems().length <= 1}
            onChange={(value) => replaceReasoning.set(value ?? "")}
          />
        </Field>
      </FieldGroup>
    </Dialog>
  );
}

// ---- 高级 -----------------------------------------------------------------

const saveRawDocument = () => {
  const parsed = parseDocument(rawDocument());
  if (!parsed.document) {
    rawParseError.set(parsed.error ?? "配置不是合法的 JSON");
    return;
  }
  void saveCandidate(parsed.document);
};

/** The raw document, behind one closed disclosure at the bottom: the escape
 * hatch, never the primary surface. */
function AdvancedCard() {
  const diagnostics = () => [...(store.settings()?.issues ?? []), ...store.providersIssues()];
  return (
    <Card testID="settings-advanced-card">
      {/* sg-v2.11.0: the Card is the one outer face; a framed disclosure
          would paint a second card inside it (#713 Q7). */}
      <Collapsible
        variant="bare"
        open={rawOpen()}
        accessibilityLabel={t("settings.models.advanced.rawTitle")}
        title={t("settings.models.advanced.rawTitle")}
        description={t("settings.models.advanced.description")}
        icon="file-text"
        testID="settings-advanced"
        onOpenChange={(next) => rawOpen.set(next)}
      >
          <View style={{ gap: space.md }}>
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.mutedForeground,
              }}
            >
              直接编辑整份配置，保存后立即生效。服务商列表、模型规则与默认选择都在这里；服务端按字段列出拒绝原因。
            </Text>
            <Textarea
              testID="settings-raw-document"
              accessibilityLabel={t("settings.models.advanced.rawA11y")}
              value={rawDocument()}
              onChange={(value) => {
                rawDocument.set(value);
                rawDirty.set(true);
                rawParseError.set(parseDocument(value).error ?? null);
              }}
              rows={10}
              invalid={rawParseError() !== null}
              placeholder={'{\n  "schemaVersion": 1,\n  "providers": [],\n  "selection": {}\n}'}
            />
            <If when={!!rawParseError()}>
              <Text
                style={{
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  fontFamily: font.mono,
                  color: color.foreground,
                }}
              >
                {t("settings.models.advanced.invalidJson", { message: rawParseError() ?? "" })}
              </Text>
            </If>
            <SaveFeedback />
            <If when={diagnostics().length > 0}>
              <View style={{ gap: space.sm }}>
                <Label label={t("settings.models.advanced.diagnostics")} />
                <IssueList issues={diagnostics} />
              </View>
            </If>
            <ModelsDiagnostics />
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
              <Button
                icon="check"
                label={t("settings.models.advanced.save")}
                accessibilityLabel={t("settings.models.advanced.save")}
                loading={store.settingsSaving()}
                disabled={store.settingsSaving() || !!rawParseError() || !rawDocument().trim()}
                onPress={saveRawDocument}
              />
              <Button
                variant="outline"
                icon="refresh"
                label={t("settings.models.advanced.reset")}
                accessibilityLabel={t("settings.models.advanced.reset")}
                disabled={store.settingsSaving()}
                onPress={() => confirmReset.set(true)}
              />
              <View style={{ flex: 1 }} />
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {rawDirty() ? t("settings.models.advanced.dirty") : t("settings.models.advanced.clean")}
              </Text>
            </View>
          </View>
      </Collapsible>
      <AlertDialog
        testID="settings-reset"
        open={confirmReset()}
        title={t("settings.models.advanced.reset")}
        description={t("settings.models.advanced.resetBody")}
        confirmLabel={t("settings.models.advanced.resetConfirm")}
        cancelLabel="取消"
        destructive
        onConfirm={() => {
          confirmReset.set(false);
          rawDirty.set(false);
          void store.resetModelsSettings();
        }}
        onCancel={() => confirmReset.set(false)}
      />
    </Card>
  );
}
/** The capability gate's diagnostics: one table, closed until asked for. */
function ModelsDiagnostics() {
  const enforcement = () => store.enforcement();
  return (
    <If when={!!enforcement()}>
      {/* sg-v2.11.0: nested in AdvancedCard's Card — bare, no second face. */}
      <Collapsible
        variant="bare"
        open={modelsDiagnosticsOpen()}
        accessibilityLabel={t("settings.models.diagnostics")}
        title={t("settings.models.diagnostics.trigger")}
        description={t("settings.models.diagnostics.description")}
        icon="tool"
        testID="settings-models-diagnostics"
        onOpenChange={(next) => modelsDiagnosticsOpen.set(next)}
      >
          <View style={{ gap: space.md }}>
            <Label label={t("settings.models.enforcement")} />
            <Table bare accessibilityLabel={t("settings.models.enforcement")}>
              <TableHeaderRow>
                <Th>
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("settings.models.enforcement.capability")}</Text>
                </Th>
                <Th>
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("settings.models.enforcement.enforcement")}</Text>
                </Th>
              </TableHeaderRow>
              <TableBody>
                <TableBodyRow>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("settings.models.enforcement.tools")}</Text>
                  </Td>
                  <Td>
                    <Badge
                      variant={enforcement()?.toolCall ? "success" : "warning"}
                      label={enforcement()?.toolCall ? t("settings.models.enforcement.enforced") : t("settings.models.enforcement.notEnforced")}
                    />
                  </Td>
                </TableBodyRow>
                <TableBodyRow>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("settings.models.enforcement.media")}</Text>
                  </Td>
                  <Td>
                    <Badge
                      variant={enforcement()?.media ? "success" : "warning"}
                      label={enforcement()?.media ? t("settings.models.enforcement.enforced") : t("settings.models.enforcement.recorded")}
                    />
                  </Td>
                </TableBodyRow>
              </TableBody>
            </Table>
          </View>
      </Collapsible>
    </If>
  );
}
export function ModelsSection() {
  // The editor follows the loaded document until the reader types in it; every
  // successful write and reload makes the server's document authoritative.
  effect(() => {
    const loaded = store.settings();
    if (!loaded) return;
    if (!rawDirty()) rawDocument.set(JSON.stringify(loaded.document, null, 2));
  });
  effect(() => {
    cleanup(() => {
      providerEditorMode.set("closed");
      replaceOpen.set(false);
      confirmDeleteProvider.set(false);
      modelEditorOpen.set(false);
      editorDirectCredential.set("");
      const draftId = providerAddDraftId();
      const secrets = [...providerAddCreatedSecrets()];
      if (draftId || secrets.length > 0) void cleanupProviderAddDraft(draftId, secrets);
      providerAddFlowToken += 1;
      resetProviderAdd();
      providerAddOpen.set(false);
    });
  });
  // The permission face (`model.read` gates both /v1/settings/models and
  // /v1/providers). A set the client has not read yet is not a denial:
  // `finishSignIn` publishes the account before whoami, with an empty map, so
  // gating on `identity() !== null` would flash "no permission" at a permitted
  // reader. A deployment without the identity surface never marks the set
  // loaded and keeps the normal content and its own error face.
  const denied = () => permissionsLoaded() && !can("model.read");
  return (
    // The outer gap stays one column; the section's purpose sentence is the
    // first thing a reader sees, then the default card and the providers.
    <If when={denied()} else={<ModelsBody />}>
      <Card testID="settings-models-permission">
        <Empty accessibilityLabel={t("settings.models.permission.title")} icon="key" title={t("settings.models.permission.title")} description={t("settings.models.permission.body")} action={<><Button
              testID="settings-models-permission-retry"
              variant="outline"
              icon="refresh"
              label={t("common.retry")}
              accessibilityLabel={t("settings.models.permission.retryA11y")}
              onPress={() => void store.loadModelsPanel()}
              style={touchStyle()}
            /></>} />
      </Card>
    </If>
  );
}
function ModelsBody() {
  return (
    <View style={{ gap: space["3xl"] }}>
      <View style={{ gap: space.xs }}>
        <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>
          {t("settings.models.title")}
        </Text>
        <Text
          style={{
            fontSize: typeScale.sm,
            lineHeight: Math.round(typeScale.sm * lineHeight.normal),
            color: color.mutedForeground,
          }}
        >
          {t("settings.models.body")}
        </Text>
      </View>
      <CurrentModelCard />
      <ProvidersSection />
      <AdvancedCard />
      <ProviderConfigDialog />
      <ProviderAddDialog />
      <ModelMetadataDialog />
      <ChangeDefaultDialog />
    </View>
  );
}
/** The secret form's draft: the value lives only in this signal, and is
 * cleared the moment the server accepts it. */
const secretName = signal("");
const secretValue = signal("");
// ---- 密钥 -----------------------------------------------------------------
function SecretRow(props: { secret: () => SecretMeta }) {
  return (
    <View
      style={{
        flexDirection: "column",
        gap: space.sm,
        padding: space.md,
        borderRadius: radius.md, ...corners(),
        borderWidth: 1,
        borderColor: color.border,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", minWidth: 0 }}>
        <Icon name="key" size={iconSize.sm} tint={color.mutedForeground} />
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {props.secret().name}
        </Text>
        {/* The masked preview: first6…last6 for a long credential, the fixed
            mask otherwise, 「已保存」 for a row that predates the column. Never
            a value and never a length. */}
        <Badge
          testID={`secret-preview-${props.secret().name}`}
          variant="secondary"
          label={secretPreviewLabel(props.secret().preview)}
        />
        <View style={{ flex: 1 }} />
        {/* Delete lives on the name line, not under the timestamps: at 390 the
            timestamps plus a labelled Delete do not share a row, and the
            destructive action used to wrap onto its own third line. The phone
            keeps the 44px icon-only form; a pointer layout keeps the word. */}
        <Button
          variant="ghost"
          size="sm"
          icon="trash"
          label={isMobile() ? undefined : t("settings.secrets.delete")}
          accessibilityLabel={t("settings.secrets.deleteA11y", { name: props.secret().name })}
          disabled={store.secretsBusy()}
          onPress={() => confirmingSecret.set(props.secret().name)}
          style={[{ flexShrink: 0 }, isMobile() ? touchSquare() : null]}
        />
      </View>
      <View style={{ flexDirection: isMobile() ? "column" : "row", alignItems: isMobile() ? "flex-start" : "baseline", gap: space.xs, flexWrap: "wrap", minWidth: 0 }}>
        {/* The reference is what a model document writes: dropping it as
            “redundant” made the row stop saying how to use the secret. It
            stays on the meta line so the name line never wraps at 390; the
            phone stacks it above the timestamps, and the separator travels
            with the timestamps instead of ending a wrapped line alone. */}
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          secret:{props.secret().name}
        </Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {isMobile()
            ? t("settings.secrets.rowTimes", { created: formatTime(props.secret().createdAt), updated: formatTime(props.secret().updatedAt) })
            : `· ${t("settings.secrets.rowTimes", { created: formatTime(props.secret().createdAt), updated: formatTime(props.secret().updatedAt) })}`}
        </Text>
      </View>
    </View>
  );
}

/** The loading face of the list: the same two-line card a real row renders,
 * so the section does not jump when the read lands. A spinner would put the
 * promise in a different shape from the answer. */
function SecretRowsSkeleton() {
  return (
    <View
      testID="settings-secrets-loading"
      accessibilityLabel={t("settings.secrets.loading")}
      style={{ flexDirection: "column", gap: space.sm }}
    >
      <Each of={[0, 1, 2]} key={(index) => index}>
        {(index) => (
          <View
            testID={`settings-secrets-skeleton-${index()}`}
            style={{
              flexDirection: "column",
              gap: space.sm,
              padding: space.md,
              borderRadius: radius.md, ...corners(),
              borderWidth: 1,
              borderColor: color.border,
            }}
          >
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
              <Skeleton width={16} height={16} accessibilityLabel={t("settings.secrets.loading")} />
              <Skeleton width="36%" height={14} accessibilityLabel={t("settings.secrets.loading")} />
              <Skeleton width={96} height={18} radius={radius.pill} accessibilityLabel={t("settings.secrets.loading")} />
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <Skeleton width="54%" height={10} accessibilityLabel={t("settings.secrets.loading")} />
              <View style={{ flex: 1 }} />
              <Skeleton width={64} height={12} accessibilityLabel={t("settings.secrets.loading")} />
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}
/** The 密钥 section (exported for its harness: the section owns the write form
 * and the row previews, and the harness mounts it alone). */
export function SecretsSection() {
  const available = () => store.secretsAvailable();
  /** Why the box is off, in the reader's words: the server names its own
   * configuration key, and that name is not the reader's business. */
  const reasonText = () => {
    const raw = store.secretsReason();
    if (!raw || /KEEL_SECRET_KEY/.test(raw)) return t("settings.secrets.unavailable.reason");
    return raw;
  };
  const isOverwrite = () =>
    store.secrets().some((item) => item.name === secretName().trim() && !!secretName().trim());
  const submit = () => {
    const name = secretName().trim();
    const value = secretValue();
    if (!name || !value) {
      store.flash({ tone: "warn", text: t("settings.secrets.error.empty") });
      return;
    }
    void store.saveSecret(name, value).then((ok) => {
      if (!ok) return;
      // The value is done the moment it is accepted: clear it, keep nothing.
      secretValue.set("");
      confirmingSecret.set(null);
    });
  };
  return (
    <View style={{ gap: space["3xl"] }}>
      <Card testID="settings-secrets">
        <CardHeader
          title={t("settings.secrets.title")}
          description={t("settings.secrets.description")}
        />
        <CardContent>
          <If when={!available()}>
            <Notice tone="warning" title={t("settings.secrets.unavailable.title")}>
              <Text
                style={{
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  color: color.foreground,
                }}
              >
                {reasonText()}
              </Text>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {t("settings.secrets.unavailable.note")}
              </Text>
            </Notice>
          </If>
          <If when={store.secretsLoading()}>
            <SecretRowsSkeleton />
          </If>
          <If when={!!store.secretsError()}>
            <ErrorBlock text={store.secretsError() ?? ""} onRetry={() => void store.loadSecrets()} />
          </If>
          <If when={!store.secretsError() && !store.secretsLoading() && store.secrets().length === 0}>
            <Empty accessibilityLabel={t("settings.secrets.empty.title")} icon="key" title={t("settings.secrets.empty.title")} description={t("settings.secrets.empty.body")} />
          </If>
          <Each of={store.secrets()} key={(secret) => secret.name}>
            {(secret) => <SecretRow secret={secret} />}
          </Each>
          <Separator />
          <View style={{ gap: space.md }}>
            <Label label={available() ? t("settings.secrets.form.write") : t("settings.secrets.form.writeUnavailable")} />
            <FieldGroup>
              <Field label={t("settings.secrets.form.name")} hint={t("settings.secrets.form.nameHint")}>
                <Input
                  testID="secret-name"
                  accessibilityLabel={t("settings.secrets.form.nameA11y")}
                  value={secretName()}
                  onChange={(value) => secretName.set(value)}
                  placeholder={t("settings.secrets.form.namePlaceholder")}
                  maxLength={128}
                  disabled={!available()}
                  size="field"
                />
              </Field>
              <Field label={t("settings.secrets.form.value")} hint={t("settings.secrets.form.valueHint")}>
                <Input
                  testID="secret-value"
                  accessibilityLabel={t("settings.secrets.form.valueA11y")}
                  value={secretValue()}
                  onChange={(value) => secretValue.set(value)}
                  placeholder={t("settings.secrets.form.valuePlaceholder")}
                  masked
                  maxLength={4096}
                  disabled={!available()}
                  size="field"
                />
              </Field>
            </FieldGroup>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
              <Button
                testID="settings-secret-save"
                icon="check"
                label={isOverwrite() ? t("settings.secrets.form.overwrite") : t("settings.secrets.form.save")}
                accessibilityLabel={t("settings.secrets.form.save")}
                loading={store.secretsBusy()}
                disabled={!available() || store.secretsBusy() || !secretName().trim() || !secretValue()}
                onPress={submit}
                style={touchStyle()}
              />
              <If when={!!store.secretsActionError()}>
                <Text style={{ fontSize: typeScale.sm, color: color.danger }}>
                  {store.secretsActionError() ?? ""}
                </Text>
              </If>
            </View>
          </View>
        </CardContent>
      </Card>
      <AlertDialog
        testID="settings-secret-delete"
        open={!!confirmingSecret()}
        title={t("settings.secrets.delete.title", { name: confirmingSecret() ?? "" })}
        description={t("settings.secrets.delete.body")}
        confirmLabel={t("settings.secrets.delete.confirm", { name: confirmingSecret() ?? "" })}
        cancelLabel={t("settings.secrets.delete.cancel", { name: confirmingSecret() ?? "" })}
        destructive
        onConfirm={() => {
          const name = confirmingSecret();
          confirmingSecret.set(null);
          if (name) void store.deleteSecret(name);
        }}
        onCancel={() => confirmingSecret.set(null)}
      />
    </View>
  );
}
// ---- 插件 -----------------------------------------------------------------
const pluginStateVariant = (state: string | undefined) => {
  switch (state) {
    case "enabled":
      return "success" as const;
    case "installed":
    case "disabled":
    case "uninstalled":
      return "secondary" as const;
    case "failed":
    case "invalid":
      return "destructive" as const;
    default:
      return "outline" as const;
  }
};
/** The plugin page's route (`App.tsx` renders it). SEAM: the store's `Route`
 * union grows `plugins` with the parallel plugin entry; this is the same narrow
 * cast the app root makes at its own boundary, so the two agree the moment the
 * union grows. */
const openPluginPage = () => {
  (store.route as unknown as { set: (route: "plugins") => void }).set("plugins");
};
function PluginRow(props: { plugin: () => PluginStatusView }) {
  return (
    <View
      style={{
        gap: space.sm,
        padding: space.md,
        borderRadius: radius.md, ...corners(),
        borderWidth: 1,
        borderColor: color.border,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {props.plugin().id}
        </Text>
        <If when={!!props.plugin().version}>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>v{props.plugin().version}</Text>
        </If>
        <Badge
          variant={pluginStateVariant(props.plugin().state)}
          label={pluginStateLabel(props.plugin().state)}
        />
        <View style={{ flex: 1 }} />
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {props.plugin().startedAt ? t("settings.plugins.row.started", { when: formatTime(props.plugin().startedAt) }) : ""}
          {props.plugin().stoppedAt ? ` · ${t("settings.plugins.row.stopped", { when: formatTime(props.plugin().stoppedAt) })}` : ""}
        </Text>
      </View>
      <If
        when={
          (props.plugin().provides?.tools ?? []).length > 0 ||
          (props.plugin().provides?.cli ?? []).length > 0 ||
          (props.plugin().requires ?? []).length > 0
        }
      >
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("settings.plugins.row.facts", {
            provides: (props.plugin().provides?.tools ?? []).join("/") || "—",
            requires: (props.plugin().requires ?? []).join("/") || t("settings.plugins.row.none"),
            cli: (props.plugin().provides?.cli ?? []).length > 0 ? t("settings.plugins.row.cli", { count: (props.plugin().provides?.cli ?? []).length }) : "",
          })}
        </Text>
      </If>
      <If when={(props.plugin().tools ?? []).length > 0}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("settings.plugins.row.tools", { tools: (props.plugin().tools ?? []).join(" · ") })}
        </Text>
      </If>
      <If when={(props.plugin().hooks ?? []).length > 0}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("settings.plugins.row.hooks", { hooks: (props.plugin().hooks ?? []).join(" · ") })}
        </Text>
      </If>
      <If when={(props.plugin().triggers ?? []).length > 0}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("settings.plugins.row.triggers", { triggers: (props.plugin().triggers ?? []).map((trigger) => trigger.id).join(" · ") })}
        </Text>
      </If>
      <Each of={props.plugin().diagnostics ?? []} key="index">
        {(line) => (
          <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm }}>
            <Icon name="alert" size={iconSize.xs} tint={color.warning} />
            <Text
              style={{
                flex: 1,
                fontFamily: font.mono,
                fontSize: typeScale.xs,
                lineHeight: Math.round(typeScale.xs * lineHeight.normal),
                color: color.warning,
              }}
            >
              {line()}
            </Text>
          </View>
        )}
      </Each>
    </View>
  );
}
function TriggerRow(props: { trigger: () => TriggerStatusView }) {
  const firing = () => store.firingTrigger() === props.trigger().id;
  const outcome = () =>
    store.fireOutcome()?.triggerId === props.trigger().id ? store.fireOutcome() : null;
  const canFire = () => props.trigger().enabled !== false;
  return (
    <View
      style={{
        gap: space.sm,
        padding: space.md,
        borderRadius: radius.md, ...corners(),
        borderWidth: 1,
        borderColor: color.border,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Icon name="clock" size={iconSize.xs} tint={color.mutedForeground} />
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {props.trigger().id}
        </Text>
        <Badge variant="secondary" label={props.trigger().kind ?? "trigger"} />
        <If when={props.trigger().enabled === false}>
          <Badge variant="warning" label={t("settings.plugins.trigger.disabledBadge")} />
        </If>
        <View style={{ flex: 1 }} />
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontVariant: ["tabular-nums"] }}>
          {t("settings.plugins.trigger.counts", { fires: props.trigger().fires ?? 0, failures: props.trigger().failures ?? 0 })}
        </Text>
        <Button
          testID={`trigger-fire-${props.trigger().id}`}
          variant="outline"
          size="sm"
          icon="play"
          label={firing() ? t("settings.plugins.trigger.firing") : t("settings.plugins.trigger.fire")}
          accessibilityLabel={t("settings.plugins.trigger.fireA11y", { id: props.trigger().id })}
          loading={firing()}
          disabled={!canFire() || firing()}
          onPress={() => void store.fireTrigger(props.trigger().id)}
        />
      </View>
      <Text
        style={{
          fontSize: typeScale.xs,
          lineHeight: Math.round(typeScale.xs * lineHeight.normal),
          color: color.mutedForeground,
        }}
      >
        {t("settings.plugins.trigger.detail", {
          schedule: props.trigger().schedule ? t("settings.plugins.trigger.schedule", { schedule: props.trigger().schedule ?? "" }) : "",
          prompt: props.trigger().prompt ? t("settings.plugins.trigger.prompt", { prompt: props.trigger().prompt ?? "" }) : "",
          last: formatTime(props.trigger().lastFireAt) ?? t("settings.plugins.trigger.never"),
          status: props.trigger().lastStatus ? ` (${props.trigger().lastStatus})` : "",
          next: props.trigger().nextFireAt ? t("settings.plugins.trigger.next", { when: formatTime(props.trigger().nextFireAt) ?? "" }) : "",
        })}
      </Text>
      <If when={!!outcome()}>
        <Text
          style={{
            fontFamily: font.mono,
            fontSize: typeScale.xs,
            lineHeight: Math.round(typeScale.xs * lineHeight.normal),
            color: outcome()?.ok ? color.success : color.danger,
          }}
        >
          {outcome()?.ok ? t("settings.plugins.trigger.result") : t("settings.plugins.trigger.failed")}
          {outcome()?.text ?? ""}
        </Text>
      </If>
    </View>
  );
}
/** The hook pipeline's counters: a table, collapsed, with the health as one
 * Badge — a number nobody can read at a glance is not a status. */
function PluginDiagnostics() {
  const hooks = () => store.plugins()?.hookStats ?? store.plugins()?.hooks;
  const degraded = () => (hooks()?.dropped ?? 0) > 0 || (hooks()?.failed ?? 0) > 0;
  return (
    <If when={!!hooks()}>
      {/* sg-v2.11.0: nested in the settings-plugins CardContent — bare, no
          second face. */}
      <Collapsible
        variant="bare"
        open={pluginDiagnosticsOpen()}
        accessibilityLabel={t("settings.plugins.diagnostics")}
        title={t("settings.plugins.diagnostics.trigger")}
        description={t("settings.plugins.diagnostics.description")}
        icon="tool"
        testID="settings-plugin-diagnostics"
        onOpenChange={(next) => pluginDiagnosticsOpen.set(next)}
      >
          <View style={{ gap: space.md }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
              <Label label={t("settings.plugins.hook.pipeline")} />
              <Badge
                variant={degraded() ? "destructive" : "success"}
                label={degraded() ? t("settings.plugins.hook.degraded") : t("settings.plugins.hook.healthy")}
              />
            </View>
            <Table bare accessibilityLabel={t("settings.plugins.hook.diagnostics")}>
              <TableHeaderRow>
                <Th>
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{t("settings.plugins.hook.metric")}</Text>
                </Th>
                <Th>
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{t("settings.plugins.hook.value")}</Text>
                </Th>
              </TableHeaderRow>
              <TableBody>
                <TableBodyRow>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("settings.plugins.hook.subscriptions")}</Text>
                  </Td>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground, fontVariant: ["tabular-nums"] }}>
                      {hooks()?.subscriptions ?? 0}
                    </Text>
                  </Td>
                </TableBodyRow>
                <TableBodyRow>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("settings.plugins.hook.emitted")}</Text>
                  </Td>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground, fontVariant: ["tabular-nums"] }}>
                      {hooks()?.emitted ?? 0}
                    </Text>
                  </Td>
                </TableBodyRow>
                <TableBodyRow>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("settings.plugins.hook.delivered")}</Text>
                  </Td>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground, fontVariant: ["tabular-nums"] }}>
                      {hooks()?.delivered ?? 0}
                    </Text>
                  </Td>
                </TableBodyRow>
                <TableBodyRow>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("settings.plugins.hook.dropped")}</Text>
                  </Td>
                  <Td>
                    <Badge
                      variant={(hooks()?.dropped ?? 0) > 0 ? "destructive" : "secondary"}
                      label={String(hooks()?.dropped ?? 0)}
                    />
                  </Td>
                </TableBodyRow>
                <TableBodyRow>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("settings.plugins.hook.failed")}</Text>
                  </Td>
                  <Td>
                    <Badge
                      variant={(hooks()?.failed ?? 0) > 0 ? "destructive" : "secondary"}
                      label={String(hooks()?.failed ?? 0)}
                    />
                  </Td>
                </TableBodyRow>
                <TableBodyRow>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("settings.plugins.hook.queue")}</Text>
                  </Td>
                  <Td>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground, fontVariant: ["tabular-nums"] }}>
                      {hooks()?.queued ?? 0}/{hooks()?.capacity ?? 0}
                    </Text>
                  </Td>
                </TableBodyRow>
              </TableBody>
            </Table>
          </View>
      </Collapsible>
    </If>
  );
}
function PluginsSection() {
  const plugins = () => store.plugins()?.plugins ?? [];
  // The contributed action slot's data actions: the host's own vocabulary
  // (navigate/openUrl/callTool), executed here because this page is where the
  // action buttons render. A chunk action's module runs its own `activate`.
  const runPluginAction = (entry: import("../plugins/types").MountedContribution) => {
    const handlers: PluginActionHandlers = {
      navigate: (path) => {
        if (path.startsWith("/plugins")) store.openPlugins();
        else if (path.startsWith("/settings")) return;
        else store.closeSettings();
      },
      openUrl: (url) => {
        void openUrl(url).catch(() => {
          store.flash({ tone: "danger", text: t("settings.plugins.action.openFailed", { url }) });
        });
      },
      callTool: (action, tool, args) => {
        void pluginSlots
          .bridgeFor(action.declaration.pluginId)
          .callTool(tool, args)
          .then(() => store.flash({ tone: "info", text: t("settings.plugins.action.done", { tool }) }))
          .catch((error) => {
            store.flash({
              tone: "danger",
              text: t("settings.plugins.action.failed", { message: error instanceof Error ? error.message : String(error) }),
            });
          });
      },
      notice: (text) => store.flash({ tone: "info", text }),
    };
    runDataAction(entry, handlers);
  };
  return (
    <View style={{ gap: space["3xl"] }}>
      <Card testID="settings-plugins">
        <CardHeader
          title={t("settings.plugins.title")}
          description={t("settings.plugins.description")}
        />
        <CardContent>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
            <View style={{ flex: 1, gap: space.xxs }}>
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                插件页面
              </Text>
              <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
                /plugins
              </Text>
            </View>
            <Button
              variant="outline"
              size="sm"
              icon="external"
              label={t("settings.plugins.openPage")}
              accessibilityLabel={t("settings.plugins.openPage")}
              onPress={openPluginPage}
            />
          </View>
          <If when={store.pluginsLoading()}>
            <LoadingRow text={t("settings.plugins.loading")} />
          </If>
          <If when={!!store.pluginsError()}>
            <ErrorBlock text={store.pluginsError() ?? ""} onRetry={() => void store.loadPlugins()} />
          </If>
          <If when={!store.pluginsError() && !store.pluginsLoading()}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {t("settings.plugins.count", { tools: (store.plugins()?.tools ?? []).length, plugins: plugins().length })}
              </Text>
            </View>
            <If when={(store.plugins()?.tools ?? []).length > 0}>
              <Text
                style={{
                  fontFamily: font.mono,
                  fontSize: typeScale.xs,
                  lineHeight: Math.round(typeScale.xs * lineHeight.normal),
                  color: color.mutedForeground,
                }}
              >
                {t("settings.plugins.toolsList", { tools: (store.plugins()?.tools ?? []).join(" · ") })}
              </Text>
            </If>
            <If when={plugins().length === 0}>
              <Empty accessibilityLabel={t("settings.plugins.empty.title")} icon="tool" title={t("settings.plugins.empty.title")} description={t("settings.plugins.empty.body")} />
            </If>
          </If>
          <Each of={plugins()} key={(plugin) => plugin.id}>
            {(plugin) => <PluginRow plugin={plugin} />}
          </Each>
          <PluginDiagnostics />
        </CardContent>
      </Card>

      <Card testID="settings-triggers">
        <CardHeader
          title={t("settings.plugins.triggers.title")}
          description={t("settings.plugins.triggers.description")}
        />
        <CardContent>
          <If
            when={!store.pluginsError() && !store.pluginsLoading() && store.triggers().length === 0}
          >
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("settings.plugins.triggers.empty")}</Text>
          </If>
          <Each of={store.triggers()} key={(trigger) => trigger.id}>
            {(trigger) => <TriggerRow trigger={trigger} />}
          </Each>
        </CardContent>
      </Card>

      {/* The action and settings-section slots: plugin contributions draw in
          the settings page where a section or a button belongs, never in the
          top band (A4.4f). Both render nothing at all when no plugin
          contributes. */}
      <PluginActionButtons onData={runPluginAction} />
      <PluginSettingsSections />
    </View>
  );
}

// ---- 能力 -----------------------------------------------------------------
//
// What this deployment can actually do, instead of a generic model list. Two
// read-only probes answer it: `GET /v1/media/capabilities` (the media
// gateway's own rows) and `GET /v1/realtime/status` (the voice bridge's
// preflight). The server owns every fact; this page renders availability, the
// environment variable NAMES an operator sets when a row is unconfigured, and
// the provider's reason when it declines a capability. The transport drops
// URLs, keys and runtime errors before they can reach the screen, so the page
// never has raw infrastructure text to print.

type CapabilityRowStatus = MediaCapabilityStatus | "auth" | "unknown";

interface CapabilityRowView {
  id: string;
  label: string;
  status: CapabilityRowStatus;
  /** One short line in the reader's words; no infrastructure text. */
  detail?: string;
  /** Environment variable NAMES (never values). */
  env: string[];
}

interface CapabilitiesState {
  loading: boolean;
  rows: CapabilityRowView[];
  /** A probe that could not answer, in the order the banner prioritizes. */
  notice: "auth" | "unsupported" | "unreachable" | null;
}

type CapabilityProbeFailure = "auth" | "unsupported" | "unreachable";

interface CapabilityRowSpec {
  id: string;
  labelKey: string;
  /** Wire ids that mean this row (canonicalized before comparison). */
  aliases: string[];
  /** The per-capability model override an operator sets. */
  env: string;
}

/** The rows, in reading order. A media capability row is named after the
 * operation, not the provider family (image generation and image editing are
 * separate answers). */
const MEDIA_CAPABILITY_ROWS: CapabilityRowSpec[] = [
  {
    id: "chat",
    labelKey: "settings.capabilities.label.chat",
    aliases: ["chat", "text", "llm", "chat-completions", "text-chat"],
    env: "KEEL_MEDIA_MODEL_CHAT",
  },
  {
    id: "image",
    labelKey: "settings.capabilities.label.image",
    aliases: ["image", "images", "image-generation", "image-generate", "text-to-image"],
    env: "KEEL_MEDIA_MODEL_IMAGE",
  },
  {
    id: "image-edit",
    labelKey: "settings.capabilities.label.imageEdit",
    aliases: ["image-edit", "image-editing", "edit-image", "image-editor"],
    env: "KEEL_MEDIA_MODEL_IMAGE_EDIT",
  },
  {
    id: "decision",
    labelKey: "settings.capabilities.label.decision",
    aliases: ["decision", "decisions", "decide", "system-one", "systemone", "noul"],
    env: "KEEL_MEDIA_MODEL_DECISION",
  },
  {
    id: "video",
    labelKey: "settings.capabilities.label.video",
    aliases: ["video", "videos", "video-generation", "video-generate", "text-to-video"],
    env: "KEEL_MEDIA_MODEL_VIDEO",
  },
  {
    id: "tts",
    labelKey: "settings.capabilities.label.tts",
    aliases: ["tts", "speech", "speech-synthesis", "text-to-speech", "audio-tts"],
    env: "KEEL_MEDIA_MODEL_TTS",
  },
  {
    id: "stt",
    labelKey: "settings.capabilities.label.stt",
    aliases: ["stt", "transcription", "speech-recognition", "speech-to-text", "audio-stt", "transcribe"],
    env: "KEEL_MEDIA_MODEL_STT",
  },
];

const REALTIME_CAPABILITY_ROW: CapabilityRowSpec = {
  id: "realtime",
  labelKey: "settings.capabilities.label.realtime",
  aliases: ["realtime", "real-time", "voice", "live-voice"],
  env: "KEEL_REALTIME_MODEL",
};

const CAPABILITY_ROWS: CapabilityRowSpec[] = [...MEDIA_CAPABILITY_ROWS, REALTIME_CAPABILITY_ROW];

/** The gateway-level variables, shown when the media gateway itself is absent. */
const MEDIA_GATEWAY_ENV = ["KEEL_MEDIA_BASE_URL", "KEEL_MEDIA_API_KEY"];
/** The voice bridge's variables (the built-in provider reads exactly these). */
const REALTIME_ENV = ["KEEL_REALTIME_WS_URL", "KEEL_REALTIME_API_KEY", "KEEL_REALTIME_MODEL"];

const canonicalCapabilityId = (value: string): string =>
  value
    .trim()
    .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
    .toLowerCase()
    .replace(/[_.\s]+/g, "-")
    .replace(/-+/g, "-")
    .replace(/^-|-$/g, "");

const capabilityRowIdOf = (value: string): string => {
  const id = canonicalCapabilityId(value);
  const spec = CAPABILITY_ROWS.find((row) => row.id === id || row.aliases.includes(id));
  return spec?.id ?? id;
};

const capabilitiesState = signal<CapabilitiesState>({
  loading: true,
  rows: CAPABILITY_ROWS.map((row) => ({ id: row.id, label: "", status: "unknown", env: [] })),
  notice: null,
});

/** The probes' transport. Lazy, so a harness that never opens the section
 * never constructs one. */
let capabilityClient: KeelHttp | null = null;
let capabilityFetch: FetchLike | null = null;

/** Test/host seam: answers the two probes without a network. The product
 * never calls this — a real run leaves it null and the transport uses the
 * platform's `globalThis.fetch` against the launch's API base (same-origin on
 * the web, absolute on the native shell, which refuses relative URLs). The TUI
 * harness needs it because an in-memory terminal has no origin for a relative
 * URL to resolve against. */
export const setCapabilityFetch = (fetchImpl: FetchLike | null): void => {
  capabilityFetch = fetchImpl;
  capabilityClient = null;
};

const capabilityTransport = (): DeploymentCapabilitiesApi =>
  (capabilityClient ??= new KeelHttp(apiBase(), capabilityFetch ?? undefined));

/** Bumped per load: a section switch unmounts and remounts, and the older
 * answer must not overwrite the newer one. */
let capabilityLoadToken = 0;

const capabilityFailureOf = (error: unknown): CapabilityProbeFailure => {
  if (error instanceof KeelApiError) {
    if (error.status === 401 || error.status === 403) return "auth";
    if (error.status === 404) return "unsupported";
  }
  return "unreachable";
};

const capabilitySpecLabel = (spec: CapabilityRowSpec): string =>
  t(spec.labelKey as Parameters<typeof t>[0]);

const capabilityLabelOf = (row: CapabilityRowView): string => {
  const spec = CAPABILITY_ROWS.find((item) => item.id === row.id);
  return spec ? capabilitySpecLabel(spec) : row.label;
};

const capabilityFailureRow = (spec: CapabilityRowSpec, failure: CapabilityProbeFailure): CapabilityRowView => {
  if (failure === "auth") {
    return { id: spec.id, label: capabilitySpecLabel(spec), status: "auth", detail: t("settings.capabilities.detail.auth"), env: [] };
  }
  if (failure === "unsupported") {
    return { id: spec.id, label: capabilitySpecLabel(spec), status: "unsupported", detail: t("settings.capabilities.detail.unsupported"), env: [] };
  }
  return { id: spec.id, label: capabilitySpecLabel(spec), status: "unknown", detail: t("settings.capabilities.detail.unknown"), env: [] };
};

const mediaCapabilityRowViews = (
  view: MediaCapabilitiesView | null,
  failure: CapabilityProbeFailure | null,
): CapabilityRowView[] => {
  if (failure) return MEDIA_CAPABILITY_ROWS.map((spec) => capabilityFailureRow(spec, failure));
  const byId = new Map<string, MediaCapabilityView>();
  for (const capability of view?.capabilities ?? []) {
    const id = capabilityRowIdOf(capability.id);
    if (!byId.has(id)) byId.set(id, capability);
  }
  return MEDIA_CAPABILITY_ROWS.map((spec) => {
    const capability = byId.get(spec.id);
    if (!capability) {
      // A complete gateway document that omits the operation is a statement
      // that the deployment does not provide it; a gateway-level "not
      // configured" is the ordinary warning state instead.
      if (view && !view.configured) {
        return {
          id: spec.id,
          label: capabilitySpecLabel(spec),
          status: "unconfigured",
          detail: t("settings.capabilities.detail.unconfigured"),
          env: [...MEDIA_GATEWAY_ENV, spec.env],
        };
      }
      return view
        ? { id: spec.id, label: capabilitySpecLabel(spec), status: "unsupported", detail: t("settings.capabilities.detail.notProvided"), env: [] }
        : capabilityFailureRow(spec, "unreachable");
    }
    if (capability.status === "available") {
      return {
        id: spec.id,
        label: capabilitySpecLabel(spec),
        status: "available",
        detail: capability.model
          ? t("settings.capabilities.detail.model", { model: capability.model })
          : t("settings.capabilities.detail.configured"),
        env: [],
      };
    }
    if (capability.status === "unsupported") {
      return {
        id: spec.id,
        label: capabilitySpecLabel(spec),
        status: "unsupported",
        detail: capability.reason ?? t("settings.capabilities.detail.providerUnsupported"),
        env: [],
      };
    }
    const env = capability.env?.length
      ? capability.env
      : view && !view.configured
        ? [...MEDIA_GATEWAY_ENV, spec.env]
        : [spec.env];
    return { id: spec.id, label: capabilitySpecLabel(spec), status: "unconfigured", detail: t("settings.capabilities.detail.unconfigured"), env };
  });
};

const realtimeCapabilityRowView = (
  view: RealtimeStatusView | null,
  failure: CapabilityProbeFailure | null,
): CapabilityRowView => {
  const spec = REALTIME_CAPABILITY_ROW;
  if (failure) return capabilityFailureRow(spec, failure);
  if (!view) return capabilityFailureRow(spec, "unreachable");
  if (!view.configured) {
    return {
      id: spec.id,
      label: capabilitySpecLabel(spec),
      status: "unconfigured",
      detail: t("settings.capabilities.detail.unconfigured"),
      env: [...REALTIME_ENV],
    };
  }
  const models = view.models.slice(0, 3).join(" / ");
  return {
    id: spec.id,
    label: capabilitySpecLabel(spec),
    status: "available",
    detail: models
      ? t("settings.capabilities.detail.model", { model: models })
      : t("settings.capabilities.detail.configured"),
    env: [],
  };
};

const loadDeploymentCapabilities = async () => {
  const token = ++capabilityLoadToken;
  capabilitiesState.set({ ...capabilitiesState(), loading: true, notice: null });
  const [media, realtime] = await Promise.allSettled([
    capabilityTransport().mediaCapabilities(),
    capabilityTransport().realtimeStatus(),
  ]);
  if (token !== capabilityLoadToken) return;
  const mediaFailure = media.status === "rejected" ? capabilityFailureOf(media.reason) : null;
  const realtimeFailure = realtime.status === "rejected" ? capabilityFailureOf(realtime.reason) : null;
  const rows = [
    ...mediaCapabilityRowViews(media.status === "fulfilled" ? media.value : null, mediaFailure),
    realtimeCapabilityRowView(realtime.status === "fulfilled" ? realtime.value : null, realtimeFailure),
  ];
  const failures = [mediaFailure, realtimeFailure].filter(
    (failure): failure is CapabilityProbeFailure => failure !== null,
  );
  const notice = failures.includes("unreachable")
    ? "unreachable"
    : failures.includes("auth")
      ? "auth"
      : failures.includes("unsupported")
        ? "unsupported"
        : null;
  capabilitiesState.set({ loading: false, rows, notice });
};

const capabilityBadge = (
  status: CapabilityRowStatus,
): { variant: "success" | "warning" | "secondary" | "outline"; label: string } => {
  switch (status) {
    case "available":
      return { variant: "success", label: t("settings.capabilities.status.available") };
    case "unconfigured":
      return { variant: "warning", label: t("settings.capabilities.status.unconfigured") };
    case "unsupported":
      return { variant: "secondary", label: t("settings.capabilities.status.unsupported") };
    case "auth":
      return { variant: "outline", label: t("settings.capabilities.status.auth") };
    default:
      return { variant: "outline", label: t("settings.capabilities.status.unknown") };
  }
};

function CapabilityRow(props: { row: () => CapabilityRowView }) {
  const badge = () => capabilityBadge(props.row().status);
  return (
    <View
      testID={`capability-row-${props.row().id}`}
      style={{
        gap: space.sm,
        padding: space.md,
        borderRadius: radius.md, ...corners(),
        borderWidth: 1,
        borderColor: color.border,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {capabilityLabelOf(props.row())}
        </Text>
        <Badge testID={`capability-status-${props.row().id}`} variant={badge().variant} label={badge().label} />
        <If when={!!props.row().detail}>
          <Text
            style={{
              flex: 1,
              minWidth: column.wide,
              fontSize: typeScale.sm,
              lineHeight: Math.round(typeScale.sm * lineHeight.normal),
              color: color.mutedForeground,
            }}
          >
            {props.row().detail ?? ""}
          </Text>
        </If>
      </View>
      <If when={props.row().env.length > 0}>
        <Text
          testID={`capability-env-${props.row().id}`}
          style={{
            fontFamily: font.mono,
            fontSize: typeScale.xs,
            lineHeight: Math.round(typeScale.xs * lineHeight.normal),
            color: color.mutedForeground,
            userSelect: "text",
          }}
        >
          {t("settings.capabilities.envRequired", { env: props.row().env.join(" · ") })}
        </Text>
      </If>
    </View>
  );
}

/** The read-only 能力 page. It loads its own two probes on mount: they are
 * facts of the live process, not of the settings document or the sessions
 * store, and the section owns nothing writable. */
export function CapabilitiesSection() {
  effect(() => {
    const timer = setTimeout(() => void loadDeploymentCapabilities(), 0);
    cleanup(() => clearTimeout(timer));
  });
  const count = (status: CapabilityRowStatus): number =>
    capabilitiesState().rows.filter((row) => row.status === status).length;
  const unresolved = (): number => count("auth") + count("unknown");
  return (
    <Card testID="settings-capabilities">
      <CardHeader
        title={t("settings.models.enforcement.capability")}
        description={t("settings.capabilities.description")}
        action={
          <Button
            variant="outline"
            size="sm"
            label={t("settings.models.reload")}
            accessibilityLabel={t("settings.capabilities.reloadA11y")}
            onPress={() => void loadDeploymentCapabilities()}
          />
        }
      />
      <CardContent>
        <If when={capabilitiesState().loading}>
          <LoadingRow text={t("settings.capabilities.loading")} />
        </If>
        <If when={!capabilitiesState().loading && capabilitiesState().rows.length === 0}>
          <Empty accessibilityLabel={t("settings.capabilities.emptyTitle")} icon="activity" title={t("settings.capabilities.emptyTitle")} description={t("settings.capabilities.emptyBody")} />
        </If>
        <If when={!capabilitiesState().loading && capabilitiesState().rows.length > 0}>
          <View style={{ gap: space["3xl"] }}>
            <Text
              testID="capabilities-summary"
              style={{ fontSize: typeScale.sm, color: color.mutedForeground }}
            >
              {t("settings.capabilities.summary", { available: count("available"), unconfigured: count("unconfigured"), unsupported: count("unsupported") })}{unresolved() > 0 ? t("settings.capabilities.summaryUnknown", { count: unresolved() }) : ""}
            </Text>
            <If when={capabilitiesState().notice === "auth"}>
              <Notice tone="warning" testID="capabilities-notice-auth" title={t("settings.capabilities.notice.authA11y")}>
                <Text
                  style={{
                    fontSize: typeScale.sm,
                    lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                    color: color.foreground,
                  }}
                >
                  {t("settings.capabilities.notice.auth")}
                </Text>
              </Notice>
            </If>
            <If when={capabilitiesState().notice === "unreachable"}>
              <ErrorBlock
                text={t("settings.capabilities.notice.unreachable")}
                onRetry={() => void loadDeploymentCapabilities()}
              />
            </If>
            <If when={capabilitiesState().notice === "unsupported"}>
              <Text
                testID="capabilities-notice-unsupported"
                style={{ fontSize: typeScale.sm, color: color.mutedForeground }}
              >
                {t("settings.capabilities.notice.unsupported")}
              </Text>
            </If>
            <Each of={capabilitiesState().rows} key={(row) => row.id}>
              {(row) => <CapabilityRow row={row} />}
            </Each>
          </View>
        </If>
      </CardContent>
    </Card>
  );
}

// ---- 快捷键 ---------------------------------------------------------------

const SHORTCUTS: Array<{ keys: string[]; label: string }> = [
  { keys: ["mod", "K"], label: "聚焦会话搜索" },
  { keys: ["Enter"], label: "发送消息" },
  { keys: ["Shift", "Enter"], label: "输入换行" },
  { keys: ["Esc"], label: "关闭弹层、取消当前选择" },
];

function ShortcutsSection() {
  return (
    <Card testID="settings-shortcuts">
      <CardHeader title="快捷键" description="当前版本的键位；这里只读展示，不做改键。" />
      <CardContent>
        <Each of={SHORTCUTS} key={(row) => row.label}>
          {(row) => (
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.lg,
                paddingVertical: space.sm,
              }}
            >
              <Kbd keys={row().keys} accessibilityLabel={row().keys.join("+")} />
              <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.foreground }}>{row().label}</Text>
            </View>
          )}
        </Each>
      </CardContent>
    </Card>
  );
}

// ---- 关于 -----------------------------------------------------------------

interface HostInfo {
  version?: string;
  /** The nsh toolchain that produced this bundle (`nsh --version`). */
  nshVersion?: string;
  online?: boolean;
  userAgent?: string;
  origin?: string;
}

const hostInfo = signal<HostInfo | null>(null);
const hostInfoError = signal<string | null>(null);

// ---- 更新 -----------------------------------------------------------------

/** Whether the native NSH updater is in charge (a native host whose app
 * declares `updater`). The Keel API is the fallback everywhere else. */
const updateNative = signal(false);
const updateAdvancedOpen = signal(false);

const updateStateLabel = (state: UpdateState | undefined): string => {
  switch (state) {
    case "checking":
      return "正在检查";
    case "available":
      return "有新版本";
    case "up-to-date":
      return "已是最新";
    case "downloading":
      return "正在下载";
    case "verifying":
      return "正在校验";
    case "staging":
      return "准备安装";
    case "installing":
      return "正在安装";
    case "staged":
      return "已暂存";
    case "restart-required":
      return "等待重启";
    case "error":
      return "出错";
    default:
      return "未检查";
  }
};

const updateStateVariant = (state: UpdateState | undefined) => {
  switch (state) {
    case "available":
      return "info" as const;
    case "up-to-date":
      return "success" as const;
    case "staged":
    case "restart-required":
      return "warning" as const;
    case "error":
      return "destructive" as const;
    default:
      return "secondary" as const;
  }
};

const formatUpdateBytes = (bytes: number): string => {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 KB";
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(bytes / 1024))} KB`;
};

const updateProgressLabel = (status: UpdateStatus | null): string => {
  switch (status?.state) {
    case "checking":
      return "正在读取 Release 清单…";
    case "downloading": {
      const progress = status.progress;
      if (progress?.total) {
        return `已下载 ${formatUpdateBytes(progress.received)} / ${formatUpdateBytes(progress.total)}`;
      }
      return "正在下载更新包…";
    }
    case "verifying":
      return "正在校验 SHA-256…";
    case "staging":
      return "正在准备安装文件…";
    case "installing":
      return "正在替换应用二进制…";
    case "restart-required":
      return "安装完成，正在请求重启…";
    default:
      return "";
  }
};

function UpdateCard() {
  const canRead = () => can("update.read");
  const canManage = () => can("update.manage");
  const status = () => updateStatus();
  const busy = () => updateBusy() || updateIsBusyState(status());
  const failure = () => updateError() ?? (status()?.state === "error" ? status()?.error ?? null : null);
  const installable = () => !!status()?.updateAvailable && !!status()?.canInstall;
  const showProgress = () => updateIsBusyState(status()) || status()?.state === "restart-required";

  // Load once the permission answer arrives. A native NSH host with an
  // `updater` declaration wins; every other host uses the Keel API.
  effect(() => {
    if (!can("update.read")) return;
    let active = true;
    void (async () => {
      try {
        const native = await nshUpdaterAvailable();
        if (!active) return;
        updateNative.set(native);
        if (native) {
          const nativeStatus = await nshUpdateStatus();
          if (!active) return;
          if (nativeStatus) {
            setUpdateStatus(nativeStatus);
            return;
          }
        }
        await loadUpdateStatus(store.updateApi());
      } catch (error) {
        if (active) updateError.set(errorMessageOf(error));
      }
    })();
    cleanup(() => {
      active = false;
    });
  });

  const refresh = () => {
    if (!canRead() || busy()) return;
    if (updateNative()) {
      updateBusy.set(true);
      updateError.set(null);
      void (async () => {
        try {
          const nativeStatus = await nshCheckForUpdate();
          if (nativeStatus) {
            setUpdateStatus(nativeStatus);
            return;
          }
          updateNative.set(false);
          await checkForUpdates(store.updateApi());
        } catch (error) {
          updateError.set(errorMessageOf(error));
        } finally {
          updateBusy.set(false);
        }
      })();
      return;
    }
    void checkForUpdates(store.updateApi()).catch(() => {
      /* the update store records the readable message */
    });
  };

  const install = () => {
    if (!canManage() || busy()) return;
    if (updateNative()) {
      updateBusy.set(true);
      updateError.set(null);
      void (async () => {
        try {
          const current = updateStatus();
          if (current) {
            updateStatus.set({ ...current, state: "downloading", progress: { received: 0, percent: 0 } });
          }
          const nativeStatus = await nshApplyUpdate((progress) => {
            const now = updateStatus();
            if (now) updateStatus.set({ ...now, state: "downloading", progress });
          });
          setUpdateStatus(nativeStatus);
        } catch (error) {
          updateError.set(errorMessageOf(error));
        } finally {
          updateBusy.set(false);
        }
      })();
      return;
    }
    void applyKeelUpdate(store.updateApi()).catch(() => {
      /* the update store records the readable message */
    });
  };

  const saveMirror = () => {
    if (!canManage() || busy() || updateNative()) return;
    void saveUpdateSettings(store.updateApi())
      .then(() => checkForUpdates(store.updateApi()))
      .catch(() => {
        /* the update store records the readable message */
      });
  };

  const hintStyle = () => ({
    fontSize: typeScale.sm,
    lineHeight: Math.round(typeScale.sm * lineHeight.normal),
    color: color.mutedForeground,
  });

  return (
    <Card testID="settings-update">
      <CardHeader title={t("settings.update.title")} description={t("settings.update.description")} />
      <CardContent>
        <If when={!canRead()}>
          <Text style={hintStyle()}>{permissionHint("update.read")}</Text>
        </If>
        <If when={canRead()}>
          <View style={{ gap: space.xl }}>
            <If when={!status() && !failure()}>
              <Skeleton lines={3} accessibilityLabel="正在读取更新状态" />
            </If>
            <If when={!!failure()}>
              <ErrorBlock text={failure() ?? ""} onRetry={refresh} />
            </If>
            <If when={!status()}>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                <Button
                  testID="settings-update-check"
                  variant="outline"
                  size="sm"
                  icon="refresh"
                  label={busy() ? t("settings.update.busy") : t("settings.update.check")}
                  accessibilityLabel={t("settings.update.checkA11y")}
                  disabled={!canRead() || busy()}
                  onPress={refresh}
                />
              </View>
            </If>
            <If when={!!status()}>
              <View style={{ gap: space.lg }}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                  <Text
                    testID="settings-update-version"
                    style={{
                      fontSize: typeScale.base,
                      fontWeight: weight.semibold,
                      color: color.foreground,
                      userSelect: "text",
                    }}
                  >
                    {updateVersionLine(
                      status(),
                      versionLabel(hostInfo()?.version, bundleVersion(), injectedVersion()),
                    )}
                  </Text>
                  <Badge variant={updateStateVariant(status()?.state)} label={updateStateLabel(status()?.state)} />
                  <View style={{ flex: 1 }} />
                  <Button
                    testID="settings-update-check"
                    variant={status()?.updateAvailable ? "default" : "outline"}
                    size="sm"
                    icon="refresh"
                    label={busy() ? t("settings.update.busy") : t("settings.update.check")}
                    accessibilityLabel={t("settings.update.checkA11y")}
                    disabled={!canRead() || busy()}
                    onPress={refresh}
                  />
                </View>
                <If when={updateNative()}>
                  <Text style={hintStyle()}>
                    当前运行在 NSH 原生宿主，更新由 nsh/updater 签名清单处理；镜像地址由 nsh.json 的 updater 配置决定。
                  </Text>
                </If>
                <If when={showProgress()}>
                  <View style={{ gap: space.xs }}>
                    <Progress
                      testID="settings-update-progress"
                      value={updateProgressPercent(status()) / 100}
                      label="更新进度"
                    />
                    <Text style={hintStyle()}>{updateProgressLabel(status())}</Text>
                  </View>
                </If>
                <If when={!!status()?.notes}>
                  <View style={{ gap: space.xs }}>
                    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>更新说明</Text>
                    <Text
                      testID="settings-update-notes"
                      style={{
                        fontSize: typeScale.sm,
                        lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                        color: color.foreground,
                        userSelect: "text",
                      }}
                    >
                      {status()?.notes ?? ""}
                    </Text>
                  </View>
                </If>
                <If when={installable()}>
                  <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                    <Button
                      testID="settings-update-install"
                      variant="default"
                      size="sm"
                      icon="download"
                      label={status()?.restartRequired ? "重新安装并重启" : "下载并安装"}
                      accessibilityLabel="下载并安装更新"
                      disabled={busy() || !canManage()}
                      onPress={install}
                    />
                    <If when={!canManage()}>
                      <Text style={hintStyle()}>需要 update.manage 权限。</Text>
                    </If>
                  </View>
                </If>
                <If when={!!status()?.updateAvailable && !status()?.canInstall}>
                  <Text style={hintStyle()}>
                    这个版本没有当前平台的安装包，或该平台不支持自动安装；请到 Release 页面手动下载。
                  </Text>
                </If>
                <If when={!!status()?.restartRequired || !!status()?.installed}>
                  <Text testID="settings-update-restart" style={hintStyle()}>
                    新版本已写入磁盘，应用正在请求重启；如果窗口没有自动回来，请手动重新打开 Keel。
                  </Text>
                </If>
                <If when={!updateNative() && canManage()}>
                  {/* sg-v2.11.0: nested in the settings-update CardContent —
                      bare, no second face. */}
                  <Collapsible
                    variant="bare"
                    open={updateAdvancedOpen()}
                    accessibilityLabel={t("settings.update.advancedA11y")}
                    title={t("settings.update.mirrorTitle")}
                    description={t("settings.update.mirrorDescription")}
                    icon="globe"
                    testID="settings-update-advanced"
                    onOpenChange={(next) => updateAdvancedOpen.set(next)}
                  >
                      <View style={{ gap: space.md }}>
                        <Field
                          label="镜像地址"
                          hint="gh-proxy 前缀（如 https://gh-proxy.com）或 {url} 模板（如 https://proxy.example/?url={url}）。只接受 HTTPS，回环地址除外。"
                        >
                          <Input
                            testID="settings-update-mirror"
                            accessibilityLabel="更新镜像地址"
                            value={updateMirrorDraft()}
                            placeholder="https://gh-proxy.com"
                            size="field"
                            onChange={(value) => updateMirrorDraft.set(value)}
                          />
                        </Field>
                        <Field
                          label="清单地址（可选）"
                          hint="默认使用项目 Release 页；也可以填自建 manifest（Release 页、GitHub API JSON 或自定义 JSON）。"
                        >
                          <Input
                            testID="settings-update-manifest"
                            accessibilityLabel="更新清单地址"
                            value={updateManifestDraft()}
                            placeholder="https://github.com/jixoai/keel/releases/latest"
                            size="field"
                            onChange={(value) => updateManifestDraft.set(value)}
                          />
                        </Field>
                        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
                          <Button
                            testID="settings-update-save"
                            variant="outline"
                            size="sm"
                            label={updateBusy() ? "保存中…" : "保存并重新检查"}
                            accessibilityLabel="保存更新设置"
                            disabled={busy()}
                            onPress={saveMirror}
                          />
                          <Text style={hintStyle()}>留空表示直连；保存后立即生效。</Text>
                        </View>
                      </View>
                  </Collapsible>
                </If>
              </View>
            </If>
          </View>
        </If>
      </CardContent>
    </Card>
  );
}

/** The build badge: the real nsh toolchain version injected into the page
 * (`scripts/inject-web-version.mjs`), never a hand-written "nightly". A build
 * without the injected fact says so instead of guessing. */
function aboutBuildLabel(): string {
  return buildLabel(hostInfo()?.nshVersion || injectedNshVersion());
}

function AboutSection() {
  effect(() => {
    void (async () => {
      if (!host.available()) {
        hostInfo.set({});
        return;
      }
      try {
        const info = await host.call<HostInfo>("keel.info", {}, { timeout: 1200 });
        hostInfo.set(info ?? {});
      } catch (error) {
        hostInfoError.set(error instanceof Error ? error.message : String(error));
        // The version and build label come from the packaged page (or the
        // injected globals), not from the host call: a host that cannot answer
        // `keel.info` (the TUI host) still shows them.
        hostInfo.set({});
      }
    })();
  });
  const buildFact = (): string | null => {
    const nsh = hostInfo()?.nshVersion || injectedNshVersion();
    return nsh ? `NSH ${nsh}` : null;
  };
  const runtimeFact = (): string | null => hostInfo()?.userAgent?.trim() || null;
  const onlineFact = (): string | null => {
    const online = hostInfo()?.online;
    return online === undefined ? null : online ? t("settings.about.state.online") : t("settings.about.state.offline");
  };
  const originFact = (): string | null => hostInfo()?.origin?.trim() || null;
  return (
    <View style={{ flexDirection: "column", gap: space.xl }}>
      <Card testID="settings-about">
        <CardContent style={{ paddingTop: space.lg, gap: space.xl }}>
          <View testID="settings-about-brand" style={{ flexDirection: "row", alignItems: "center", gap: space.lg }}>
            <View
              style={{
                width: box.brand,
                height: box.brand,
                borderRadius: radius.lg,
                ...corners(),
                alignItems: "center",
                justifyContent: "center",
                backgroundColor: color.brandTint,
                flexShrink: 0,
              }}
            >
              <KeelMark size={box.avatar} />
            </View>
            <View style={{ flex: 1, minWidth: 0, gap: space.xxs }}>
              <Text style={{ fontSize: typeScale.section, fontWeight: weight.bold, color: color.foreground }}>
                {t("settings.about.productName")}
              </Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {t("settings.about.tagline")}
              </Text>
            </View>
            <Text
              testID="settings-about-version"
              style={{
                fontSize: typeScale.xl,
                fontWeight: weight.semibold,
                color: color.foreground,
                userSelect: "text",
                flexShrink: 0,
              }}
            >
              {versionLabel(hostInfo()?.version, bundleVersion(), injectedVersion())}
            </Text>
          </View>
          <If when={hostInfo() === null && !hostInfoError()}>
            <Skeleton lines={3} accessibilityLabel="正在读取运行信息" />
          </If>
          <If when={!!hostInfoError()}>
            <ErrorBlock text={`运行信息读取失败：${hostInfoError() ?? ""}`} />
          </If>
          <If when={hostInfo() !== null}>
            <View
              testID="settings-about-facts"
              style={{ flexDirection: "row", flexWrap: "wrap", columnGap: space.xl, rowGap: space.lg }}
            >
              <AboutRow
                name={t("settings.about.version")}
                value={versionLabel(hostInfo()?.version, bundleVersion(), injectedVersion())}
              />
              <If when={buildFact() !== null}>
                <AboutRow name={t("settings.about.build")}>
                  <Badge
                    testID="settings-about-build"
                    variant="secondary"
                    style={{ alignSelf: "flex-start" }}
                    label={buildFact() ?? ""}
                  />
                </AboutRow>
              </If>
              <If when={buildFact() === null}>
                <AboutRow name={t("settings.about.build")} value={t("settings.about.localBuild")} />
              </If>
              <If when={onlineFact() !== null}>
                <AboutRow name={t("settings.about.online")} value={onlineFact() ?? ""} />
              </If>
              <If when={runtimeFact() !== null}>
                <AboutRow
                  name={t("settings.about.runtime")}
                  value={runtimeFact() ?? ""}
                  testID="settings-about-runtime"
                />
              </If>
              <If when={originFact() !== null}>
                <AboutRow name={t("settings.about.origin")} value={originFact() ?? ""} />
              </If>
            </View>
          </If>
        </CardContent>
      </Card>
      <UpdateCard />
    </View>
  );
}

// ---- the page -------------------------------------------------------------

/** One section's body, by id. The chain is flat on purpose: every section is a
 * component with its own state and effects, and switching mounts exactly one. */
function SectionBody(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "account"} else={<SectionBodyNext section={props.section} />}>
      <AccountSection />
    </If>
  );
}

function SectionBodyNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "team"} else={<SectionBodyNextNext section={props.section} />}>
      <TeamAccessSection />
    </If>
  );
}

function SectionBodyNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "general"} else={<SectionBodyNextNextNext section={props.section} />}>
      <GeneralSection />
    </If>
  );
}

function SectionBodyNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "appearance"} else={<SectionBodyNextNextNextNext section={props.section} />}>
      <AppearanceSection />
    </If>
  );
}

function SectionBodyNextNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "models"} else={<SectionBodyNextNextNextNextNext section={props.section} />}>
      <ModelsSection />
    </If>
  );
}

function SectionBodyNextNextNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "storage"} else={<SectionBodyNextNextNextNextNextNext section={props.section} />}>
      <StorageSection />
    </If>
  );
}

function SectionBodyNextNextNextNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "checkpoints"} else={<SectionBodyNextNextNextNextNextNextNext section={props.section} />}>
      <CheckpointsSection />
    </If>
  );
}

function SectionBodyNextNextNextNextNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "secrets"} else={<SectionBodyNextNextNextNextNextNextNextNext section={props.section} />}>
      <SecretsSection />
    </If>
  );
}

function SectionBodyNextNextNextNextNextNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "plugins"} else={<SectionBodyNextNextNextNextNextNextNextNextNext section={props.section} />}>
      <PluginsSection />
    </If>
  );
}

function SectionBodyNextNextNextNextNextNextNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "skills"} else={<SectionBodyNextNextNextNextNextNextNextNextNextNext section={props.section} />}>
      <SkillsSection />
    </If>
  );
}

function SectionBodyNextNextNextNextNextNextNextNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "shortcuts"} else={<SectionBodyNextNextNextNextNextNextNextNextNextNextNext section={props.section} />}>
      <ShortcutsSection />
    </If>
  );
}

function SectionBodyNextNextNextNextNextNextNextNextNextNextNext(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "devices"} else={<SectionBodyLast section={props.section} />}>
      <DevicesSection />
    </If>
  );
}

function SectionBodyLast(props: { section: SettingsSection }) {
  return (
    <If when={props.section === "capabilities"} else={<AboutSection />}>
      <CapabilitiesSection />
    </If>
  );
}

/** The page-level five states: a section that names a permission key waits for
 * the answer (loading), then either renders its own loading/empty/error/
 * success faces or the one permission face that says which key is missing.
 * A section without a key is local state and has no permission face. */
function SettingsSectionGate(props: { section: SettingsSection; children: JSX.Element }) {
  const requiredKey = () => settingsSectionEntry(props.section).permission;
  const pending = () => requiredKey() !== undefined && !permissionsLoaded();
  const denied = () => {
    const key = requiredKey();
    return key !== undefined && permissionsLoaded() && !can(key);
  };
  return (
    <>
      <If when={pending()}>
        <Card testID="settings-section-loading">
          <CardContent>
            <Skeleton lines={3} accessibilityLabel={t("settings.page.permissionLoading")} />
          </CardContent>
        </Card>
      </If>
      <If when={denied()}>
        <Card testID="settings-section-permission">
          <CardContent>
            <Empty accessibilityLabel={t("settings.page.permissionTitle")} icon="lock" title={t("settings.page.permissionTitle")} description={permissionHint(requiredKey() ?? "")} />
          </CardContent>
        </Card>
      </If>
      <If when={!pending() && !denied()}>{props.children}</If>
    </>
  );
}

/** The standalone settings page. The workspace (and its open session) waits
 * underneath. The shell's secondary column (S2-B) is the navigation: its six
 * groups come from `SETTINGS_GROUPS`; the page frame draws the content's group
 * home, section tabs and one section body. The URL (`/settings/<section>`)
 * names the open page, and `/settings` is the home. */
export function SettingsScreen() {
  // The remembered section, read once per mount. A choice made before the read
  // resolves wins: its token bump makes the late answer stale. The URL is
  // authoritative: a deep link (`/settings/models`) opens that page and the
  // remembered value is only the device's fallback for `/settings` + a later
  // navigation.
  effect(() => {
    const token = ++storageReadToken;
    void (async () => {
      let stored: string | null = null;
      try {
        stored = await Storage.getItem(SETTINGS_SECTION_STORAGE_KEY);
      } catch {
        /* a host without storage: no memory to restore */
      }
      if (token !== storageReadToken) return;
      if (stored !== null && isSection(stored)) selectSection(stored);
    })();
  });

  // The URL's section wins over the remembered one. The route is the only
  // source that can also say "the home" (no section).
  effect(() => {
    const routed = routeSettingsSection();
    if (routed !== null) selectSection(routed);
  });

  // Each section loads what it shows; switching sections (or re-entering the
  // page) refreshes that section. A booting probe is waited for, not raced:
  // the effect re-runs when `mode` settles, which is when the transport the
  // load should use actually exists. The load goes out of the effect's own
  // turn: a mount-time load sets its loading signals synchronously, and
  // writing them while the tree is still mounting must not happen inside the
  // effect.
  //
  // The page-level permission face is a real gate, not a backdrop over reads
  // that already went out: while the answer is pending or the section's key is
  // not held, this page sends no read at all (issue #368 review of #363). The
  // gate and this skip read the same key from `settings-nav.ts`, so the face a
  // reader sees and the request the page sends cannot disagree.
  effect(() => {
    if (store.route() !== "settings") return;
    if (store.mode() === "checking") return;
    const section = activeSettingsSection();
    const requiredKey = section === null ? undefined : settingsSectionEntry(section).permission;
    if (requiredKey !== undefined && (!permissionsLoaded() || !can(requiredKey))) return;
    const timer = setTimeout(() => {
      if (section === "models") void store.loadModelsPanel();
      else if (section === "storage") loadStorageSection();
      else if (section === "checkpoints") {
        // The policy is per session: an empty list is an empty face, so read
        // the list first and only then pick a session to project.
        void (async () => {
          if (store.sessions().length === 0) await store.refreshSessions();
          void store.loadCheckpointPolicy();
        })();
      } else if (section === "secrets") void store.loadSecrets();
      else if (section === "plugins") void store.loadPlugins();
      else if (section === "skills") void store.loadSkillsPanel(true);
    }, 0);
    cleanup(() => clearTimeout(timer));
  });

  const active = () => activeSettingsSection();
  const group = () => activeSettingsGroup();
  const breadcrumb = () => {
    const section = active();
    if (section === null) return [t("settings.title")];
    const group = t(settingsGroupEntry(settingsGroupOf(section)).labelKey as Parameters<typeof t>[0]);
    const label = t(settingsSectionEntry(section).labelKey as Parameters<typeof t>[0]);
    // On a phone the shell's toolbar already titles the page "Settings", and
    // the 374 px floating card leaves no room for three crumbs plus the Back
    // control in the English locale; the phone band keeps group > section
    // (matching the compact band, which already drops the middle crumb).
    if (settingsPhoneLayout(windowSize().width)) return [group, label];
    return [t("settings.title"), group, label];
  };

  return (
    <SettingsFrame
      testID="settings-page"
      activeSection={active}
      activeGroup={group}
      onSelectSection={chooseSection}
      onHome={() => store.openSettingsHome()}
      onBack={() => store.closeSettings()}
      breadcrumb={breadcrumb}
    >
      <View testID="settings-section-body" style={{ flexDirection: "column" }}>
        <If when={active() !== null}>
          <SettingsSectionGate section={active() as SettingsSection}>
            <SectionBody section={active() as SettingsSection} />
          </SettingsSectionGate>
        </If>
      </View>
    </SettingsFrame>
  );
}
