// Full standalone ComponentsPreview host (issue #478).
//
// It lives at the web app's root on purpose: the page/composite previews import
// the real production screens, and those transitively import `web/assets/**`.
// NSH requires an app's files to live inside its app directory, so the full
// host's app directory is `web/` (product `/kit` stays the kit-only host
// `web/kit/App.tsx`, which never imports this file or the page registry).
//
// Query/URL behaviour is unchanged: ComponentsPreview reads `?entry`, `?state`,
// `?variant`, `?section`, `?theme` and `mode=canvas|shell|kit` from
// `UrlScheme.url()`. A headless test may instead name one preview catalog entry
// (a page/composite id or a Weight id) and its variant/state through
// `host.params`; that path renders the same catalog directly, without the
// review chrome.
import { host, mount, Text, View, type JSX } from "nsh";
import { ComponentsPreview } from "./kit/ComponentsPreview";
import { buildPreviewCatalog } from "./kit/preview/weight-catalog";
import { COMPONENTS_MANIFEST } from "./kit/preview/preview-manifest";
import { color, space, typeScale } from "./src/ui/kit/tokens";
import { pageComponents, pageComponentSources } from "./kit/preview/pages-registry.generated";

function HarnessEntry() {
  const params = (host.params ?? {}) as { previewEntry?: string; previewState?: string; previewVariant?: string };
  const catalog = buildPreviewCatalog({ previewRegistry: pageComponents });
  const entry = catalog.entries.find((candidate) => candidate.id === params.previewEntry);
  const stateId = params.previewState ?? "default";
  const variantId = params.previewVariant ?? entry?.variants[0]?.id ?? "no-variants";
  const Render = entry ? catalog.renderers[entry.id] : undefined;
  if (!entry || !Render) {
    return <View style={{ flex: 1, padding: space.xl, backgroundColor: color.background }}><Text testID="preview-page-missing" style={{ color: color.danger }}>{`missing preview entry: ${params.previewEntry ?? "(none)"}`}</Text></View>;
  }
  // A manifest page/composite keeps the full support matrix (including the
  // non-panel states permission-denied/success/expired/press). A Weight entry
  // is backed by its mapped PreviewPanel tabs plus explanations for the rest.
  const manifestEntry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === params.previewEntry);
  const support = manifestEntry
    ? manifestEntry.support[stateId as keyof typeof manifestEntry.support]
    : { supported: entry.states.includes(stateId as never), explanation: entry.explanations?.[stateId as never] };
  if (!support?.supported) {
    return <View style={{ flex: 1, padding: space.xl, gap: space.sm, backgroundColor: color.background }}>
      <Text testID="preview-page-unsupported" style={{ color: color.warning, fontSize: typeScale.lg }}>{`UNSUPPORTED · ${entry.id} · ${stateId}`}</Text>
      <Text style={{ color: color.mutedForeground }}>{support?.explanation ?? "no support declaration"}</Text>
    </View>;
  }
  return <View testID="preview-page-host" style={{ flex: 1, backgroundColor: color.background }}><Render variantId={variantId} state={stateId as never} /></View>;
}

function PreviewApp() {
  if (host.params?.previewEntry) return <HarnessEntry />;
  return <ComponentsPreview previewRegistry={pageComponents} previewSources={pageComponentSources} />;
}

mount(PreviewApp);
