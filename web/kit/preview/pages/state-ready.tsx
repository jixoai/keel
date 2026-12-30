// Preview-only gate: the production screen mounts only after the wrapper's
// scripted transport, permissions and state are installed, so the screen's
// own mount-time effects read the declared state instead of racing the fixture.
import { cleanup, effect, signal, type JSX } from "nsh";
import { applyFixturePermissions, bootAppFixture, resetAppPreview } from "./app-fixture";

export function usePreviewReady(state: () => string, setup: (state: string) => void | Promise<void>, cleanupExtra?: () => void): () => boolean {
  const ready = signal(false);
  let token = 0;
  effect(() => {
    const current = state();
    const mine = ++token;
    ready.set(false);
    void (async () => {
      await bootAppFixture();
      if (mine !== token) return;
      resetAppPreview();
      applyFixturePermissions();
      await setup(current);
      if (mine !== token) return;
      ready.set(true);
    })();
    cleanup(() => {
      token += 1;
      cleanupExtra?.();
      resetAppPreview();
      ready.set(false);
    });
  });
  return () => ready();
}

export function PreviewGate(props: { ready: () => boolean; children: JSX.Element }) {
  return <If when={props.ready()}>{props.children}</If>;
}
