// SettingsAboutWeight — the 关于 card Weight (issue #717). Pure About machine
// over the real host facts. The host info/error load facts live in this
// Weight's controller inputs (runtime seam), not in a data module; the Weight
// asks the host once (`load` effect) and renders the About panel plus the
// Update child Weight (which reads the host version).
import { cleanup, effect, host } from "nsh";
import { injectedNshVersion } from "../../data/build-info";
import { machine as aboutMachine, resolveAboutState, type AboutEvent, type AboutFacts, type AboutState } from "./about.machine";
import { AboutPanel, type HostInfo } from "./about-panel";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController, createWeightInput } from "./runtime";
import { SettingsUpdateWeight } from "./update-weight";

export type { HostInfo } from "./about-panel";

export function SettingsAboutWeight(props: { facts?: AboutFacts } = {}) {
  const infoInput = createWeightInput<HostInfo | null>(null);
  const errorInput = createWeightInput<string | null>(null);
  const loadInfo = async () => {
    if (!host.available()) {
      infoInput.set({});
      return;
    }
    try {
      const info = await host.call<HostInfo>("keel.info", {}, { timeout: 1200 });
      infoInput.set(info ?? {});
    } catch (error) {
      errorInput.set(error instanceof Error ? error.message : String(error));
      // The version and build label come from the packaged page (or the
      // injected globals), not from the host call: a host that cannot answer
      // `keel.info` (the TUI host) still shows them.
      infoInput.set({});
    }
  };
  const controller = createDerivedWeightController<AboutState, AboutEvent>(
    aboutMachine,
    () =>
      resolveAboutState(
        props.facts ?? {
          loaded: infoInput.get() !== null,
          hostAvailable: host.available(),
          hostError: errorInput.get() !== null,
          online: infoInput.get()?.online,
          nshVersionPresent: !!(infoInput.get()?.nshVersion || injectedNshVersion()),
        },
      ),
    {
      "reload-about": () => void loadInfo(),
    },
  );
  const state = () => controller.state();
  effect(() => {
    if (props.facts) return;
    const timer = setTimeout(() => {
      controller.dispatch({ type: "load" });
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  return (
    <WeightRoot testID="weight-settings-about" title="SettingsAbout" state={state()}>
      <StateMarker testID={`weight-settings-about-state-${state()}`} state={state()} />
      <AboutPanel info={() => infoInput.get()} error={() => (state() === "error" ? errorInput.get() : null)} />
      <SettingsUpdateWeight hostVersion={() => infoInput.get()?.version} />
    </WeightRoot>
  );
}
