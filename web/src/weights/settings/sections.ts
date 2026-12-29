// The settings domain's production-section bridge (issue #717).
//
// The settings lane composes the production settings sections as Weight bodies;
// the #713 visual lane owns those screen files at the same time, so the Weight
// files import the real production sections through this one bridge instead of
// copying their UI. Each import carries a reasoned
// `ui-composition: allow-weights-reverse-import` exemption (docs/UI-COMPOSITION.md §6);
// when the screen split lands, this file is removed.
// ui-composition: allow-weights-reverse-import settings lane composes the production settings sections/signals until the #713 visual lane lands its screen split
import {
  AccountSection,
  AboutSection,
  AppearanceSection,
  CapabilitiesSection,
  GeneralSection,
  ModelsSection,
  ModelsSectionBody,
  PluginsSection,
  ProviderConfigDialogBody,
  SecretsSection,
  SettingsScreen,
  ShortcutsSection,
  TeamAccessSection,
  UpdateCard,
  activeSettingsGroup,
  activeSettingsSection,
  capabilitiesState,
  closeProviderEditor,
  confirmDeleteProvider,
  editorBaseUrlError,
  editorCredentialError,
  editorDocumentError,
  editorIdError,
  loadDeploymentCapabilities,
  openAddProvider,
  openProviderEditor,
  providerEditorMode,
  rawDirty,
  saveProvider,
  deleteProvider,
  saveRawDocument,
  saveAttempted,
  saveFailure,
  teamAccessPrincipal,
  teamAccessRequestedFor,
  teamPageFailure,
} from "../../screens/settings";
export {
  AccountSection,
  AboutSection,
  AppearanceSection,
  CapabilitiesSection,
  GeneralSection,
  ModelsSection,
  ModelsSectionBody,
  PluginsSection,
  ProviderConfigDialogBody,
  SecretsSection,
  SettingsScreen,
  ShortcutsSection,
  TeamAccessSection,
  UpdateCard,
  activeSettingsGroup,
  activeSettingsSection,
  capabilitiesState,
  closeProviderEditor,
  confirmDeleteProvider,
  editorBaseUrlError,
  editorCredentialError,
  editorDocumentError,
  editorIdError,
  loadDeploymentCapabilities,
  openAddProvider,
  openProviderEditor,
  providerEditorMode,
  rawDirty,
  saveProvider,
  deleteProvider,
  saveRawDocument,
  saveAttempted,
  saveFailure,
  teamAccessPrincipal,
  teamAccessRequestedFor,
  teamPageFailure,
};
// ui-composition: allow-weights-reverse-import settings lane composes the production frame/sheet signal until the #713 visual lane lands its screen split
import { SettingsFrame, settingsNavSheetOpen as frameSheetOpen } from "../../screens/settings-frame";
export { SettingsFrame, frameSheetOpen };
// ui-composition: allow-weights-reverse-import the appearance Weight reads the shared appearance preference (data/ui seam, no screen UI state)
import { appearancePreference as appearanceMode } from "../../ui/appearance";
export { appearanceMode };
// ui-composition: allow-weights-reverse-import settings lane composes the production storage section until the screen split lands
import { StorageSection } from "../../screens/settings-storage";
export { StorageSection };
// ui-composition: allow-weights-reverse-import settings lane composes the production checkpoints section until the screen split lands
import { CheckpointsSection } from "../../screens/settings-checkpoints";
export { CheckpointsSection };
// ui-composition: allow-weights-reverse-import settings lane composes the production skills section until the screen split lands
import { SkillsSection } from "../../screens/settings-skills";
export { SkillsSection };
// ui-composition: allow-weights-reverse-import settings lane composes the production devices section until the screen split lands
import { DevicesSection, devicesState, loadDeviceSection } from "../../screens/settings-devices";
export { DevicesSection, devicesState, loadDeviceSection };
// ui-composition: allow-weights-reverse-import the Weight frame reuses the IA table (no UI state) from the production settings nav
import { settingsSectionEntry, settingsSectionsOfGroup, type SettingsGroup, type SettingsSection } from "../../screens/settings-nav";
export { settingsSectionEntry, settingsSectionsOfGroup, type SettingsGroup, type SettingsSection };
