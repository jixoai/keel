import { restoreAppearance } from "../ui/appearance";

// Evidence harnesses mount without App.tsx's boot: apply the stored appearance
// (the app's own key) so a packaged harness can be captured in light or dark.
// TUI harness · settings「模型接入」— the section alone, on the fixture
// transport.
//
// The launch parameter `host.params.fixture === true` is the one way the
// store swaps in the development transport (the same switch App.tsx's tests
// use), so the assertions exercise the real store, the real `ModelsSection`
// and the fixture's model document — not a second fake client.
import { Scroll, cleanup, effect, host, mount, platform, signal, Text, View } from "nsh";
import { store } from "../data/store";
import { setIconUploaderForTest } from "../data/blob-image";
import { setProviderLogoRasterForTest } from "../data/provider-logo-raster";
import { can, permissionsLoaded, resetPermissions, setEffectivePermissions } from "../data/permissions";
import { SETTINGS_CONTENT_MAX_WIDTH_PX, color } from "../ui/kit";
import { ModelsSection, SecretsSection } from "./settings";

/** Provider-logo rasterization harness (issue #710): a headless/TUI engine has
 * no real OffscreenCanvas, so `host.params.rasterHarness === true` installs a
 * fixture canvas that records every draw op and returns a 128×128 PNG blob,
 * plus a fixture image-size loader (PNG header parsed from a blob URL; a
 * bundled asset is 24×24) and an uploader that records the uploaded blob. The
 * product's own `renderProviderLogoBlob` geometry, mono-ink composite and
 * upload path still run; only the platform primitives are stubbed.
 * The hidden `harness-logo-raster` text exposes the recorder to the test. */
const rasterLog: string[] = [];
const rasterUpload = signal("");
/** Blob URLs the pipeline revoked; the NSH web host re-loads the blob URI
 * during `convertToBlob`, so a URL revoked too early must fail here the same
 * way it fails on a real host (issue #710 review P1-1). */
const rasterRevokedUrls = new Set<string>();
let rasterLastBlobUrl = "";
/** The persisted providers' `logo` fields from the store's effective document:
 * the test asserts the document carries only `{ fileId }`, never bytes. */
function providerLogoDocs(): Array<{ id: unknown; logo: unknown }> {
  const document = store.settings()?.document as { providers?: unknown } | undefined;
  const rows = Array.isArray(document?.providers) ? document.providers : [];
  return rows.map((raw) => {
    const row = raw !== null && typeof raw === "object" ? (raw as Record<string, unknown>) : {};
    return { id: row.id, logo: row.logo ?? null };
  });
}
function parsePngSize(bytes: Uint8Array): { width: number; height: number } | null {
  if (bytes.length < 24) return null;
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (view.getUint32(0) !== 0x89504e47 || view.getUint32(4) !== 0x0d0a1a0a) return null;
  return { width: view.getUint32(16), height: view.getUint32(20) };
}
if (host.params?.rasterHarness === true) {
  setProviderLogoRasterForTest({
    canvas: (width, height) => {
      rasterLog.push(`canvas=${width}x${height}`);
      // One canvas is one render: any blob URL from the previous render must
      // not color this canvas's convert check.
      rasterLastBlobUrl = "";
      return {
        getContext: () => {
          const ctx = {
            globalCompositeOperation: "source-over",
            fillStyle: "",
            drawImage: (...args: unknown[]) => {
              const image = args[0];
              const kind = image !== null && typeof image === "object" ? "asset" : String(image).startsWith("blob:") ? "blob" : String(image).startsWith("asset:") || String(image).startsWith("/") ? "asset-url" : "url";
              const rest = args.slice(1).map((n) => (typeof n === "number" ? Math.round(n * 1000) / 1000 : n));
              rasterLog.push(`drawImage(${kind},${rest.join(",")})`);
            },
            fillRect: (x: number, y: number, w: number, h: number) => {
              rasterLog.push(`fillRect(${x},${y},${w},${h})@${String(ctx.fillStyle)}@${String(ctx.globalCompositeOperation)}`);
            },
          };
          return ctx;
        },
        convertToBlob: async () => {
          if (rasterLastBlobUrl !== "" && rasterRevokedUrls.has(rasterLastBlobUrl)) {
            // The real web host re-loads the blob URI while encoding; a revoked
            // URL yields an empty transparent PNG.
            rasterLog.push("convert=revoked-url");
            throw new Error("upload blob URL was revoked before convertToBlob");
          }
          rasterLog.push(`convertToBlob`);
          return new Blob([Uint8Array.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])], { type: "image/png" });
        },
      };
    },
    image: async (src) => {
      if (src !== null && typeof src === "object") {
        rasterLog.push("image=asset");
        return { width: 24, height: 24 };
      }
      const url = String(src);
      if (url.startsWith("blob:")) {
        if (rasterRevokedUrls.has(url)) {
          rasterLog.push("image=revoked-url");
          throw new Error("upload blob URL was revoked before the image loaded");
        }
        rasterLastBlobUrl = url;
      }
      if (url.startsWith("blob:") || url.startsWith("data:")) {
        try {
          const response = await fetch(url);
          const parsed = parsePngSize(new Uint8Array(await response.arrayBuffer()));
          if (parsed !== null) {
            rasterLog.push(`image=${parsed.width}x${parsed.height}`);
            return parsed;
          }
        } catch {
          /* fixture bytes without a PNG header fall through */
        }
      }
      rasterLog.push("image=24x24");
      return { width: 24, height: 24 };
    },
    revokeObjectURL: (url) => {
      rasterRevokedUrls.add(url);
      rasterLog.push("revokeObjectURL");
    },
  });
  setIconUploaderForTest(async (blob) => {
    rasterUpload.set(`type=${blob.type};size=${blob.size}`);
    return { fileId: "harness-provider-logo" };
  });
}

function Harness() {
  // The transport is chosen by the store's boot probe; wait for it to settle,
  // then load the four resources the section shows (document, providers,
  // models, secrets — the editor's direct-credential preview reads the
  // secret list). The load leaves the effect's own turn so a mount-time signal
  // write never lands inside the tree's first render.
  const secretsUnavailable = host.params?.secretsUnavailable === true;
  // The permission face's trigger: the fixture whoami grants `model.read`, so
  // a caller without it clears the effective set once the grant lands (the
  // identity itself stays known, as a real 403 tenant's would). TUI tests pass
  // it as a launch parameter; a packaged browser page passes `?denyModelRead=1`
  // in its query string (the same split `?fixture=1` already has).
  const queryDeniesModelRead = signal(false);
  effect(() => {
    if (!host.available()) return;
    void (async () => {
      try {
        const route = await host.call<{ search?: string }>("keel.route", {}, { timeout: 1200 });
        const search = new URLSearchParams(route?.search ?? "");
        if (search.get("denyModelRead") === "1") queryDeniesModelRead.set(true);
      } catch {
        /* a host without the route keeps the launch parameter */
      }
    })();
  });
  const denyModelRead = () => host.params?.denyModelRead === true || queryDeniesModelRead();
  effect(() => {
    if (!denyModelRead()) return;
    if (permissionsLoaded() && can("model.read")) setEffectivePermissions({}, false);
  });
  // The window `finishSignIn` creates before whoami answers: the session
  // account is published and the permission set is cleared (not yet read). A
  // permitted reader must keep the normal page; the permission face waits for
  // `permissionsLoaded()`.
  const permissionsPending = host.params?.permissionsPending === true;
  effect(() => {
    if (!permissionsPending) return;
    if (!store.identity()) return;
    if (permissionsLoaded()) resetPermissions();
  });
  const forcedSettingsError =
    typeof host.params?.settingsError === "string" ? host.params.settingsError : null;
  // The denied/error face of the add sheet: force the same message the store
  // records for a 403/transport failure, and keep it there across a reload.
  effect(() => {
    if (!forcedSettingsError) return;
    if (store.settingsError() !== forcedSettingsError) store.settingsError.set(forcedSettingsError);
  });
  const loadingHold = host.params?.loading === true;
  effect(() => {
    if (loadingHold) store.settingsLoading.set(true);
  });
  effect(() => {
    if (store.mode() === "checking" || loadingHold) return;
    const timer = setTimeout(() => {
      void store.loadModelsPanel();
      void store.loadSecrets().then(() => {
        if (!secretsUnavailable) return;
        store.secretsAvailable.set(false);
        store.secretsReason.set("tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured");
      });
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  // A dialog may refresh the secret list after the harness's first load (the
  // add sheet does). The harness's "no secret box" deployment must stay that
  // way, so the forced answer wins over every later fixture refresh — just as
  // the real server's `available:false` would.
  effect(() => {
    if (!secretsUnavailable) return;
    if (store.secretsAvailable()) store.secretsAvailable.set(false);
    if (store.secretsReason() !== "tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured") {
      store.secretsReason.set("tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured");
    }
  });
  // A test that asserts the tenant secret rows mounts the 密钥 section too; the
  // provider add flow's cleanup tests need to see the list, not only the card.
  const showSecrets = host.params?.secretsHarness === true;
  // The section is taller than the test viewport (each provider card carries
  // its resolved facts); the real page scrolls, so the harness does too — a
  // bottom action is reached the way a reader reaches it.
  return (
    // The host the app runs as rides on the scroll's accessible name, so a
    // picker test can tell a scripted headless engine from a real terminal or
    // web host without adding a line that would shift scroll positions.
    <Scroll
      testID="settings-models-scroll"
      accessibilityLabel={`target=${platform.idiom}:${platform.os}`}
      style={{ flex: 1, backgroundColor: color.background }}
    >
      {/* Provider-logo raster harness diagnostics (issue #710): the hidden
          text carries the recorded canvas/draw ops and the uploaded blob; tests
          read it through `app.texts()` (an opacity-0 line still projects). */}
      <If when={host.params?.rasterHarness === true}>
        <Text testID="harness-logo-raster" style={{ position: "absolute", opacity: 0, width: 1, height: 1, overflow: "hidden" }}>
          {`raster=${JSON.stringify(rasterLog)};upload=${rasterUpload()};doc=${JSON.stringify(providerLogoDocs())}`}
        </Text>
      </If>
      {/* The real page's content column: max-w-4xl, centered. The harness has
          no settings shell, so without this a 1280 window would draw a 1250px
          card; the evidence screenshots would not match the product. */}
      <View
        style={{
          width: "100%",
          maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
          marginHorizontal: "auto",
          flexDirection: "column",
          padding: 8,
        }}
      >
        <ModelsSection />
        <If when={showSecrets}>
          <SecretsSection />
        </If>
      </View>
    </Scroll>
  );
}

void restoreAppearance();
mount(Harness);
