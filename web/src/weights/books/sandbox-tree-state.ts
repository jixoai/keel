// Sandbox tree + detail panel state seam (#717 misc lane). The two read
// records (tree list / one address's detail) are controller inputs; their
// visible faces are derived by `sandbox-tree.machine` and
// `sandbox-detail.machine`.
import type { SandboxDetail, SandboxView } from "../../data/sandboxes";
import { createDerivedWeightController, createWeightInput } from "../runtime";
import { machine as treeMachine, sandboxTreeStateOf, type SandboxTreeEvent, type SandboxTreeState } from "./sandbox-tree.machine";
import { machine as detailMachine, sandboxDetailStateOf, type SandboxDetailEvent, type SandboxDetailState } from "./sandbox-detail.machine";

export type SandboxNotice = "permission" | "error" | null;
export type DetailNotice = "permission" | "error" | "notfound" | null;

export interface SandboxTreeRecord {
  readonly loading: boolean;
  readonly sandboxes: SandboxView[];
  readonly notice: SandboxNotice;
  readonly message: string | null;
}

export interface SandboxDetailRecord {
  readonly address: string | null;
  readonly loading: boolean;
  readonly detail: SandboxDetail | null;
  readonly notice: DetailNotice;
}

const treeInput = createWeightInput<SandboxTreeRecord>({
  loading: true,
  sandboxes: [],
  notice: null,
  message: null,
});
const treePort: Record<string, () => void> = {};
export const bindSandboxTreeReload = (reload: () => void): void => {
  treePort["reload-sandbox-tree"] = reload;
};
const treeController = createDerivedWeightController<SandboxTreeState, SandboxTreeEvent>(
  treeMachine,
  () =>
    sandboxTreeStateOf({
      loading: treeInput().loading,
      notice: treeInput().notice,
      sandboxCount: treeInput().sandboxes.length,
    }),
  treePort,
);

export const treeState = {
  get: (): SandboxTreeRecord => {
    void treeController.state();
    return treeInput();
  },
  set: (value: SandboxTreeRecord): void => {
    treeInput.set(value);
    treeController.dispatch({
      type: "facts",
      facts: { loading: value.loading, notice: value.notice, sandboxCount: value.sandboxes.length },
    });
  },
};
export const sandboxTreeFace = (): SandboxTreeState => treeController.state();
/** Retry the tree read through the machine's retry transition/port. */
export const retrySandboxTree = (): void => {
  treeController.dispatch({ type: "retry" });
};

const detailInput = createWeightInput<SandboxDetailRecord>({
  address: null,
  loading: false,
  detail: null,
  notice: null,
});
const detailPort: Record<string, () => void> = {};
export const bindSandboxDetailReload = (reload: () => void): void => {
  detailPort["reload-sandbox-detail"] = reload;
};
const detailController = createDerivedWeightController<SandboxDetailState, SandboxDetailEvent>(
  detailMachine,
  () =>
    sandboxDetailStateOf({
      open: detailInput().address !== null,
      loading: detailInput().loading,
      notice: detailInput().notice,
      hasDetail: detailInput().detail !== null,
    }),
  detailPort,
);

export const detailState = {
  get: (): SandboxDetailRecord => {
    void detailController.state();
    return detailInput();
  },
  set: (value: SandboxDetailRecord): void => {
    detailInput.set(value);
    detailController.dispatch({
      type: "facts",
      facts: {
        open: value.address !== null,
        loading: value.loading,
        notice: value.notice,
        hasDetail: value.detail !== null,
      },
    });
  },
};
export const sandboxDetailFace = (): SandboxDetailState => detailController.state();
/** Retry the detail read through the machine's retry transition/port. */
export const retrySandboxDetail = (): void => {
  detailController.dispatch({ type: "retry" });
};
