// Login form draft/error state seam (#717 misc lane). Per-mount controller
// inputs (credential drafts, in-flight flag, form error) are created by this
// factory so the screen never calls `createWeightInput` directly; the visible
// face stays `books.login`'s machine state.
import { createDerivedWeightController, createWeightInput } from "../runtime";
import { machine, loginStateOf, type LoginEvent, type LoginFacts, type LoginState } from "./login.machine";

type StringInput = ReturnType<typeof createWeightInput<string>>;
type BoolInput = ReturnType<typeof createWeightInput<boolean>>;
type ErrorInput = ReturnType<typeof createWeightInput<string | null>>;

export interface LoginInputs {
  readonly username: StringInput;
  readonly password: StringInput;
  readonly setupToken: StringInput;
  readonly setupUsername: StringInput;
  readonly setupPassword: StringInput;
  readonly setupConfirm: StringInput;
  readonly currentPassword: StringInput;
  readonly newPassword: StringInput;
  readonly confirmPassword: StringInput;
  readonly submitting: BoolInput;
  readonly formError: ErrorInput;
}

export function createLoginInputs(): LoginInputs {
  return {
    username: createWeightInput(""),
    password: createWeightInput(""),
    setupToken: createWeightInput(""),
    setupUsername: createWeightInput(""),
    setupPassword: createWeightInput(""),
    setupConfirm: createWeightInput(""),
    currentPassword: createWeightInput(""),
    newPassword: createWeightInput(""),
    confirmPassword: createWeightInput(""),
    submitting: createWeightInput(false),
    formError: createWeightInput<string | null>(null),
  };
}

/** Per-mount controller over the inputs + the screen's live store facts. */
export function createLoginController(
  readFacts: () => LoginFacts,
  port: Record<string, (effect: { detail?: string }) => void>,
) {
  return createDerivedWeightController<LoginState, LoginEvent>(machine, () => loginStateOf(readFacts()), port);
}
