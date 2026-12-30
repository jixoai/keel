// Plugin top-band state (issue #717 cleanup): the registered host panel list is
// a controller input cell on the domain runtime seam; the visible band face is
// derived by `plugin-top-band.machine.ts`. Registration returns its own disposer.
import { currentPluginTarget } from "../../plugins/forms";
import { pluginSlots } from "../../plugins";
import { createDerivedWeightController, createCell, type BooksCell } from "./runtime";
import { pluginTopBandStateOf, machine, type PluginTopBandEvent, type PluginTopBandState } from "./plugin-top-band.machine";

export interface PluginTopPanel {
  /** Stable identity: one contribution per plugin surface. */
  id: string;
  /** What the panel is, for assistive tech and overflow. */
  label: string;
  /** The panel itself, made by the plugin's own renderer. */
  node: import("nsh").JSX.Element;
}

const panelsCell = createCell<PluginTopPanel[]>([]);

const slotFacts = (): { contributionCount: number; unavailableCount: number } => {
  const view = pluginSlots.resolve("keel.ui.top-band", currentPluginTarget());
  return {
    contributionCount: view?.contributions.length ?? 0,
    unavailableCount: view?.unavailable.length ?? 0,
  };
};

const controller = createDerivedWeightController<PluginTopBandState, PluginTopBandEvent>(
  machine,
  () => pluginTopBandStateOf({ panelCount: panelsCell().length, ...slotFacts() }),
);

export function pluginTopBandController() {
  return controller;
}

/** The registered host panels, reactive through the controller input cell. */
export const pluginTopPanels: BooksCell<PluginTopPanel[]> = panelsCell;

/** True when the band has anything to show (panels or slot entries). */
export function topBandHasContent(): boolean {
  return controller.state() !== "empty";
}

/** Register a panel in the shell's top band; the disposer removes it. */
export function registerPluginTopPanel(panel: PluginTopPanel): () => void {
  panelsCell.update((list) => [...list.filter((entry) => entry.id !== panel.id), panel]);
  return () => {
    panelsCell.update((list) => list.filter((entry) => entry.id !== panel.id));
  };
}
