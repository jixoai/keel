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
// `UrlScheme.url()`. A headless test may instead name one page wrapper and its
// state/variant through `host.params`; that path renders the same wrapper
// directly, without the review chrome.
import { host, mount, Text, View, type JSX } from "nsh";
import { ComponentsPreview } from "./kit/ComponentsPreview";
import { COMPONENTS_MANIFEST } from "./kit/preview/preview-manifest";
import { pageComponents, pageComponentSources } from "./kit/preview/pages-registry.generated";
import { color, space, typeScale } from "./src/ui/kit/tokens";

function HarnessPage() {
  const params = (host.params ?? {}) as { previewEntry?: string; previewState?: string; previewVariant?: string };
  const entry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === params.previewEntry && candidate.section !== "components");
  const stateId = params.previewState ?? "default";
  const variantId = params.previewVariant ?? entry?.variants[0]?.id ?? "no-variants";
  const Component = entry ? pageComponents[entry.name] as ((props: Record<string, unknown>) => JSX.Element) | undefined : undefined;
  if (!entry || !Component) {
    return <View style={{ flex: 1, padding: space.xl, backgroundColor: color.background }}><Text testID="preview-page-missing" style={{ color: color.danger }}>{`missing page preview: ${params.previewEntry ?? "(none)"}`}</Text></View>;
  }
  const support = entry.support[stateId as keyof typeof entry.support];
  if (!support?.supported) {
    return <View style={{ flex: 1, padding: space.xl, gap: space.sm, backgroundColor: color.background }}>
      <Text testID="preview-page-unsupported" style={{ color: color.warning, fontSize: typeScale.lg }}>{`UNSUPPORTED · ${entry.id} · ${stateId}`}</Text>
      <Text style={{ color: color.mutedForeground }}>{support?.explanation ?? "no support declaration"}</Text>
    </View>;
  }
  const variant = entry.variants.find((candidate) => candidate.id === variantId);
  const state = entry.states?.find((candidate) => candidate.id === stateId);
  const props = { ...(entry.base ?? {}), ...(variant?.props ?? {}), ...(support.props ?? {}), ...(state?.props ?? {}), state: stateId };
  return <View testID="preview-page-host" style={{ flex: 1, backgroundColor: color.background }}><Component {...props} /></View>;
}

function PreviewApp() {
  if (host.params?.previewEntry) return <HarnessPage />;
  return <ComponentsPreview previewRegistry={pageComponents} previewSources={pageComponentSources} />;
}

mount(PreviewApp);
