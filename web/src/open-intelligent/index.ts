// The vendored library's public entry. Import the UI itself (`./ui`) for the
// component catalog; import `intelligentComponents` for IUI name resolution.
export * from "./ui";
export {
  intelligentComponents,
  intelligentComponentNames,
  blockedComponents,
  blockedComponentNames,
  type IntelligentComponent,
  type IntelligentComponentName,
  type BlockedComponent,
} from "./components";
export { CatalogScreen } from "./catalog/screen";
