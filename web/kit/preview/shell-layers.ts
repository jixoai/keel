// Preview-only Shell/MultiLayers model. The intended layer contract lives in
// shared TypeScript constants so behavior and model evidence agree; actual
// packaged-DOM semantic-class collection remains a separate BLOCKED/UNCOVERED
// gate until NSH transports semantic classes.
export const SHELL_LAYER_KINDS = ["system", "primary", "context", "action", "overlay"] as const;
export type ShellLayerKind = typeof SHELL_LAYER_KINDS[number];

export const SHELL_LAYER_STATES = ["active", "inactive", "focused", "blocking", "hidden"] as const;
export type ShellLayerState = typeof SHELL_LAYER_STATES[number];

export type ShellLayerModelEntry = {
  kind: ShellLayerKind;
  state: ShellLayerState;
  intendedClass: string;
  intendedStateClass: string;
};

export function shellLayerModel(input: { mobile: boolean; contextOpen: boolean; overlayOpen: boolean }): ShellLayerModelEntry[] {
  const backgroundState: ShellLayerState = input.overlayOpen ? "inactive" : "active";
  const states: Record<ShellLayerKind, ShellLayerState> = {
    system: backgroundState,
    primary: input.mobile && input.contextOpen ? "focused" : backgroundState,
    context: !input.contextOpen ? "hidden" : input.overlayOpen ? "inactive" : input.mobile ? "focused" : "active",
    action: input.mobile && input.contextOpen ? "inactive" : backgroundState,
    overlay: input.overlayOpen ? "blocking" : "hidden",
  };
  return SHELL_LAYER_KINDS.map((kind) => ({
    kind,
    state: states[kind],
    intendedClass: `ui-contract-layer-${kind}`,
    intendedStateClass: `ui-contract-layer-state-${states[kind]}`,
  }));
}
