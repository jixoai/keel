// The auth gate (change keel-bot-identity-access, A4.3).
//
// One screen, four forms, chosen by the store's stage:
//
//   required     username + password → the server session
//   bootstrap    the deployment has no super admin: one-time setup token +
//                username + password; the chosen password is final and the
//                auto-login lands directly in the app
//   must-change  the account was given a temporary password by a CLI/admin
//                reset and may only change it until it has a new credential
//   unknown/off  the boot probe is running, or there is no live service
//
// The five states a page must have are here: loading (the probe), empty (the
// bootstrap form — no accounts exist yet), error (a refused credential or a
// dead service, with the reason and a retry), permission (a 403 that is not
// CSRF: the account may not use this surface) and success (the notice a logout
// or a password change leaves).
//
// The gate itself is a kit panel: a Card carrying Field/Input/Button. The only
// layout written here is the centring frame and the notice strip; control
// heights, radii, ink and padding stay the kit's, so the gate cannot drift
// from the rest of the app. A refused credential is the field's own error; a
// submit in flight is the Button's loading state.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { createLoginController, createLoginInputs } from "../weights/books/login-state";
import { loginStateFormOf } from "../weights/books/login.machine";
import { Button, Card, CardContent, CardHeader, Empty, Field, Input, Spinner, color, space, typeScale, radius,
  corners,
  overlay,} from "../ui/kit";
import { store } from "../data/store";
import { touchStyle } from "./books/common";

/** One quiet strip above the form: a success/notice or a refusal that belongs
 * to the whole gate rather than one field. */
function GateCallout(props: { tone: "success" | "warning" | "danger"; text: string; testID: string }) {
  const ink = () => (props.tone === "success" ? color.success : props.tone === "warning" ? color.warning : color.danger);
  const tint = () =>
    props.tone === "success" ? color.successTint : props.tone === "warning" ? color.warningTint : color.dangerTint;
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.text}
      style={{
        backgroundColor: tint(),
        borderRadius: radius.sm, ...corners(),
        paddingVertical: space.sm,
        paddingHorizontal: space.md,
      }}
    >
      <Text style={{ fontSize: typeScale.sm, color: ink() }}>{props.text}</Text>
    </View>
  );
}

export function LoginScreen() {
  // Controller inputs (values, not faces): the credential drafts, the in-flight
  // flag and the form error. The visible face (checking/offline/local-entry/
  // required/bootstrap/must-change/submitting/error) is derived by the pure
  // `books.login` machine; the screen dispatches `submit` through its port.
  const inputs = createLoginInputs();
  const username = inputs.username;
  const password = inputs.password;
  const setupToken = inputs.setupToken;
  const setupUsername = inputs.setupUsername;
  const setupPassword = inputs.setupPassword;
  const setupConfirm = inputs.setupConfirm;
  const currentPassword = inputs.currentPassword;
  const newPassword = inputs.newPassword;
  const confirmPassword = inputs.confirmPassword;
  const submittingValue = inputs.submitting;
  const formErrorValue = inputs.formError;

  const stage = () => store.auth();
  const localEntry = () => stage() === "required" && store.localEntryAvailable();
  const loginFacts = () => ({
    mode: store.mode(),
    stage: stage(),
    localEntry: localEntry(),
    submitting: submittingValue(),
    error: formErrorValue() !== null || store.authError() !== null,
  });
  const runLogin = async () => {
    submittingValue.set(true);
    await store.login(username(), password());
    submittingValue.set(false);
    if (store.auth() !== "required") password.set("");
  };
  const runLocal = async () => {
    submittingValue.set(true);
    await store.enterLocalAdmin();
    submittingValue.set(false);
  };
  const runBootstrap = async () => {
    submittingValue.set(true);
    await store.bootstrap(setupToken(), setupUsername(), setupPassword());
    submittingValue.set(false);
    if (store.auth() !== "bootstrap") {
      setupToken.set("");
      setupPassword.set("");
      setupConfirm.set("");
    }
  };
  const runChangePassword = async () => {
    submittingValue.set(true);
    await store.changePassword(currentPassword(), newPassword());
    submittingValue.set(false);
    if (store.auth() !== "must-change") {
      currentPassword.set("");
      newPassword.set("");
      confirmPassword.set("");
    }
  };
  const port: Record<string, (effect: { detail?: string }) => void> = {
    "run-submit": (effect) => {
      if (effect.detail === "required") void runLogin();
      else if (effect.detail === "local") void runLocal();
      else if (effect.detail === "bootstrap") void runBootstrap();
      else if (effect.detail === "must-change") void runChangePassword();
    },
  };
  const controller = createLoginController(loginFacts, port);
  const state = () => controller.state();
  // Every visible face is the machine's state; the form predicates are pure
  // readers over that state (no raw stage/localEntry branches in JSX).
  const form = () => loginStateFormOf(state());
  const checking = () => state() === "checking";
  const offline = () => state() === "offline";
  const submitting = () => state().endsWith("-submitting");
  const localVisible = () => form() === "local";
  const requiredVisible = () => form() === "required" || form() === "local";
  const bootstrapVisible = () => form() === "bootstrap";
  const changeVisible = () => form() === "must-change";
  const busy = () => submitting();
  const error = () => formErrorValue() ?? store.authError();
  /** The permission callout already says what is missing; a field must not
   * repeat the same sentence. */
  const fieldError = () => (store.authDenied() ? formErrorValue() : error());

  const reset = () => {
    formErrorValue.set(null);
  };

  const login = async () => {
    if (submittingValue()) return;
    reset();
    if (!username().trim() || !password()) {
      formErrorValue.set(t("login.error.credentialsRequired"));
      return;
    }
    controller.dispatch({ type: "submit", form: "required" });
  };

  /** Explicit local-administrator entry (change keel-local-admin). It is only
   * offered where the server advertises it and mints a real session; the
   * passwordless local admin never renders a credential form. */
  const enterLocal = async () => {
    if (submittingValue()) return;
    reset();
    controller.dispatch({ type: "submit", form: "local" });
  };

  const bootstrap = async () => {
    if (submittingValue()) return;
    reset();
    if (!setupToken().trim() || !setupUsername().trim() || !setupPassword()) {
      formErrorValue.set(t("login.error.bootstrapRequired"));
      return;
    }
    if (setupPassword() !== setupConfirm()) {
      formErrorValue.set(t("login.error.passwordMismatch"));
      return;
    }
    controller.dispatch({ type: "submit", form: "bootstrap" });
  };

  const changePassword = async () => {
    if (submittingValue()) return;
    reset();
    if (!currentPassword() || !newPassword() || !confirmPassword()) {
      formErrorValue.set(t("login.error.changeRequired"));
      return;
    }
    if (newPassword() !== confirmPassword()) {
      formErrorValue.set(t("login.error.newPasswordMismatch"));
      return;
    }
    if (newPassword() === currentPassword()) {
      formErrorValue.set(t("login.error.passwordSame"));
      return;
    }
    controller.dispatch({ type: "submit", form: "must-change" });
  };

  const title = () =>
    form() === "bootstrap"
      ? t("login.title.bootstrap")
      : form() === "must-change"
        ? t("login.title.mustChange")
        : form() === "local"
          ? t("login.title.local")
          : t("login.title.required");
  const description = () =>
    form() === "bootstrap"
      ? t("login.description.bootstrap")
      : form() === "must-change"
        ? t("login.description.mustChange")
        : form() === "local"
          ? t("login.description.local")
          : t("login.description.required");

  return (
    <View
      style={{
        flex: 1,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: color.background,
        padding: space["2xl"],
      }}
    >
      <Card
        testID="login-gate"
        accessibilityLabel={t("login.title.required")}
        // shadcn's login column (`max-w-sm`, 24rem): the form never widens
        // into a page-wide panel on a large window.
        style={{ width: "100%", maxWidth: overlay.list }}
      >
        <CardHeader title={title()} description={description()} />
        <CardContent>
          <View style={{ flexDirection: "column", gap: space.lg }}>
            {/* success: a logout or a changed password */}
            <If when={store.authNotice() !== null}>
              <GateCallout tone="success" text={store.authNotice() ?? ""} testID="auth-notice" />
            </If>
            {/* permission: a 403 that is not CSRF — the account may not use
                this surface. Distinct copy, not a generic failure. */}
            <If when={store.authDenied()}>
              <GateCallout
                tone="danger"
                text={t("login.denied")}
                testID="auth-denied"
              />
            </If>

            {/* loading: the boot probe has not answered yet */}
            <If when={checking()}>
              <View
                testID="auth-loading"
                accessibilityLabel={t("login.checkingA11y")}
                style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.lg }}
              >
                <Spinner accessibilityLabel={t("login.checkingA11y")} />
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("login.checking")}</Text>
              </View>
            </If>

            {/* error/empty: no live service — an honest face with a retry,
                never a form whose submit cannot reach anyone */}
            <If when={offline()}>
              <Empty testID="auth-offline" icon="wifi-off" accessibilityLabel={t("login.offline.title")} title={t("login.offline.title")} description={store.sessionsError() ?? t("login.offline.retryHint")} action={<><Button
                    testID="auth-retry"
                style={touchStyle()}
                    variant="outline"
                    label={t("login.retry")}
                    accessibilityLabel={t("login.retryA11y")}
                    onPress={() => void store.reconnect()}
                  /></>} />
            </If>

            {/* local mode: an explicit, passwordless entry. Only rendered when
                the server advertises the entry (local-only/off deployments);
                auth=required never sets it, so the web gate is unchanged. */}
            <If when={localVisible()}>
              <View style={{ flexDirection: "column", gap: space.sm }}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("login.local.label")}
                </Text>
                <Button
                  testID="login-local-admin"
                style={touchStyle()}
                  variant="default"
                  label={submitting() ? t("login.local.entering") : t("login.local.continue")}
                  accessibilityLabel={t("login.local.continue")}
                  onPress={() => void enterLocal()}
                />
              </View>
            </If>

            {/* the login form */}
            <If when={requiredVisible()}>
              <Field label={t("login.field.username")} error={fieldError() ?? undefined}>
                <Input
                  testID="login-username"
                  size="field"
                  value={username()}
                  onChange={(value) => username.set(value)}
                  invalid={fieldError() !== null}
                  placeholder={t("login.field.usernamePlaceholder")}
                  accessibilityLabel={t("login.field.username")}
                />
              </Field>
              <Field label={t("login.field.password")} hint={t("login.field.passwordHint")}>
                <Input
                  testID="login-password"
                  size="field"
                  value={password()}
                  onChange={(value) => password.set(value)}
                  masked
                  invalid={fieldError() !== null}
                  placeholder={t("login.field.passwordPlaceholder")}
                  submitBehavior="submit"
                  onSubmit={() => void login()}
                  accessibilityLabel={t("login.field.password")}
                />
              </Field>
              <Button
                testID="login-submit"
                style={touchStyle()}
                variant="default"
                label={submitting() ? t("login.submit.pending") : t("login.submit.label")}
                loading={submitting()}
                disabled={submitting() || busy() || !username().trim() || !password()}
                accessibilityLabel={submitting() ? t("login.submit.pendingA11y") : t("login.submit.a11y")}
                onPress={() => void login()}
              />
            </If>

            {/* the bootstrap form (the "empty" state: no accounts exist yet) */}
            <If when={bootstrapVisible()}>
              <GateCallout
                tone="warning"
                text={t("login.bootstrap.hint")}
                testID="bootstrap-hint"
              />
              <Field label={t("login.bootstrap.token")} error={fieldError() ?? undefined}>
                <Input
                  testID="bootstrap-token"
                  size="field"
                  value={setupToken()}
                  onChange={(value) => setupToken.set(value)}
                  invalid={fieldError() !== null}
                  placeholder={t("login.bootstrap.tokenPlaceholder")}
                  accessibilityLabel={t("login.bootstrap.token")}
                />
              </Field>
              <Field label={t("login.bootstrap.username")}>
                <Input
                  testID="bootstrap-username"
                  size="field"
                  value={setupUsername()}
                  onChange={(value) => setupUsername.set(value)}
                  placeholder={t("login.bootstrap.usernamePlaceholder")}
                  accessibilityLabel={t("login.bootstrap.username")}
                />
              </Field>
              <Field label={t("login.field.password")} hint={t("login.bootstrap.passwordHint")}>
                <Input
                  testID="bootstrap-password"
                  size="field"
                  value={setupPassword()}
                  onChange={(value) => setupPassword.set(value)}
                  masked
                  placeholder={t("login.bootstrap.passwordPlaceholder")}
                  accessibilityLabel={t("login.bootstrap.passwordA11y")}
                />
              </Field>
              <Field label={t("login.bootstrap.confirm")}>
                <Input
                  testID="bootstrap-confirm"
                  size="field"
                  value={setupConfirm()}
                  onChange={(value) => setupConfirm.set(value)}
                  masked
                  placeholder={t("login.bootstrap.confirmPlaceholder")}
                  submitBehavior="submit"
                  onSubmit={() => void bootstrap()}
                  accessibilityLabel={t("login.bootstrap.confirmA11y")}
                />
              </Field>
              <Button
                testID="bootstrap-submit"
                style={touchStyle()}
                variant="default"
                label={submitting() ? t("login.bootstrap.pending") : t("login.bootstrap.submit")}
                loading={submitting()}
                disabled={submitting() || !setupToken().trim() || !setupUsername().trim() || !setupPassword()}
                accessibilityLabel={submitting() ? t("login.bootstrap.pendingA11y") : t("login.bootstrap.submitA11y")}
                onPress={() => void bootstrap()}
              />
            </If>

            {/* the must-change gate */}
            <If when={changeVisible()}>
              <GateCallout
                tone="warning"
                text={t("login.change.hint")}
                testID="must-change-hint"
              />
              <Field label={t("login.change.current")} error={fieldError() ?? undefined}>
                <Input
                  testID="change-current"
                  size="field"
                  value={currentPassword()}
                  onChange={(value) => currentPassword.set(value)}
                  masked
                  invalid={fieldError() !== null}
                  placeholder={t("login.change.currentPlaceholder")}
                  accessibilityLabel={t("login.change.current")}
                />
              </Field>
              <Field label={t("login.change.new")} hint={t("login.change.newHint")}>
                <Input
                  testID="change-new"
                  size="field"
                  value={newPassword()}
                  onChange={(value) => newPassword.set(value)}
                  masked
                  placeholder={t("login.change.new")}
                  accessibilityLabel={t("login.change.new")}
                />
              </Field>
              <Field label={t("login.change.confirm")}>
                <Input
                  testID="change-confirm"
                  size="field"
                  value={confirmPassword()}
                  onChange={(value) => confirmPassword.set(value)}
                  masked
                  placeholder={t("login.change.confirmPlaceholder")}
                  submitBehavior="submit"
                  onSubmit={() => void changePassword()}
                  accessibilityLabel={t("login.change.confirm")}
                />
              </Field>
              <Button
                testID="change-submit"
                style={touchStyle()}
                variant="default"
                label={submitting() ? t("login.change.pending") : t("login.change.submit")}
                loading={submitting()}
                disabled={submitting() || busy() || !currentPassword() || !newPassword() || !confirmPassword()}
                accessibilityLabel={submitting() ? t("login.change.pendingA11y") : t("login.change.submitA11y")}
                onPress={() => void changePassword()}
              />
            </If>
          </View>
        </CardContent>
      </Card>
    </View>
  );
}
