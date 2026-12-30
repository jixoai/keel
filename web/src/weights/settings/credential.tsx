// CredentialField — one credential control for a provider: a mode switch
// between a service key stored by Keel and an explicit env:/secret: reference.
//
// The reader should never see two editable credential inputs at once. The
// service-key path writes the tenant secret first and leaves only
// `secret:provider_<id>` in the document; the reference path stores one
// canonical `env:NAME` or `secret:NAME`. Availability is a state, not an error:
// with no KEEL_SECRET_KEY the service-key option is disabled and explained
// before the reader types.
import type { JSX } from "nsh";
import { t } from "nsh/i18n";
import { Text, View, windowSize } from "nsh";
import {
  Badge,
  Button,
  Combobox,
  Field,
  Input,
  Segmented,
  ToggleGroup,
  type SelectItem,
  corners,
  lineHeight,
  touchTarget,
} from "../../ui/kit";
import { color, font, space, typeScale } from "../../ui/kit";
import { FIXED_SECRET_MASK, secretPreviewLabel } from "../../data/model-catalog";
import { createCell } from "./runtime";
const fieldHeightProp = (): number | undefined => (windowSize().width <= 767 ? touchTarget : undefined);

export type CredentialMode = "service-key" | "reference";
export type CredentialKind = "env" | "secret";

export interface CredentialParts {
  kind: CredentialKind;
  name: string;
}

/** Parse a document credential into the reference control's parts.
 * `${NAME}` is historical env syntax and reads as env:NAME. */
export function parseCredentialReference(raw: string): CredentialParts | null {
  const value = raw.trim();
  if (!value) return null;
  if (value.startsWith("secret:")) {
    const name = value.slice("secret:".length).trim();
    return name ? { kind: "secret", name } : null;
  }
  if (value.startsWith("env:")) {
    const name = value.slice("env:".length).trim();
    return name ? { kind: "env", name } : null;
  }
  const braced = /^\$\{([^}]+)\}$/.exec(value);
  if (braced) {
    const name = braced[1].trim();
    return name ? { kind: "env", name } : null;
  }
  // A bare name is what applyCredential stores as an env variable.
  return { kind: "env", name: value };
}

export function credentialReference(kind: CredentialKind, name: string): string {
  const trimmed = name.trim();
  return trimmed ? `${kind}:${trimmed}` : "";
}

/** The document's own name grammars (modelcfg envNamePattern and the host's
 * secretNamePattern). A reference is a NAME, never a value: enforcing the
 * grammar here is what keeps a pasted `sk-…` from reaching the document. */
export const ENV_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/;
export const SECRET_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/;

/** Why a reference cannot be saved, or null when it is a valid name. */
export function credentialReferenceError(raw: string): string | null {
  const parsed = parseCredentialReference(raw);
  if (!parsed) return t("settings.credential.error.empty");
  if (parsed.kind === "env" && !ENV_NAME_PATTERN.test(parsed.name)) {
    return t("settings.credential.error.envName");
  }
  if (parsed.kind === "secret" && !SECRET_NAME_PATTERN.test(parsed.name)) {
    return t("settings.credential.error.secretName");
  }
  return null;
}

/** The reference as a reader may see it. A valid name is shown as typed; a
 * value pasted into the reference field (wrong grammar) is masked, so a
 * summary or a saved card never echoes what may be a live key. */
export function credentialReferenceDisplay(raw: string): string {
  const value = raw.trim();
  if (!value) return "";
  if (credentialReferenceError(value) === null) return value;
  const parsed = parseCredentialReference(value);
  return parsed ? `${parsed.kind}:${FIXED_SECRET_MASK}` : FIXED_SECRET_MASK;
}

/** The only message a reader needs when the deployment has no secret box. */
export function secretStorageUnavailableText(reason: string | null | undefined): string {
  const raw = (reason ?? "").trim();
  if (!raw || /KEEL_SECRET_KEY/.test(raw)) {
    return t("settings.credential.unavailable");
  }
  return raw;
}

/** A server error about the missing secret box is setup guidance, not a
 * failed save under the reference input. */
export function humanizeCredentialError(raw: string | null | undefined): string | null {
  const text = (raw ?? "").trim();
  if (!text) return null;
  if (/KEEL_SECRET_KEY/.test(text)) return secretStorageUnavailableText(text);
  return text;
}

export function CredentialField(props: {
  mode: CredentialMode;
  onModeChange: (mode: CredentialMode) => void;
  kind: CredentialKind;
  onKindChange: (kind: CredentialKind) => void;
  reference: string;
  onReferenceChange: (reference: string) => void;
  keyValue: string;
  onKeyValueChange: (value: string) => void;
  preview?: string | null;
  keySaving?: boolean;
  onSaveKey?: () => void;
  secretStorageAvailable: boolean;
  secretStorageReason?: string | null;
  envSuggestions?: string[];
  secretSuggestions?: string[];
  invalid?: boolean;
  error?: string | null;
  disabled?: boolean;
  testID?: string;
}) {
  // The reference field's search text is a transient input cell (runtime
  // seam); the selectable option list derives from it, never a bare signal.
  const query = createCell("");
  const testID = () => props.testID ?? "credential";
  const parts = () => parseCredentialReference(props.reference);
  const kind = () => parts()?.kind ?? props.kind;
  const name = () => parts()?.name ?? "";
  /** The reference field's inline check: a pasted value (not a name) is
   * explained the moment it is typed, before it could become a saved draft. */
  const queryError = () => {
    const typed = query().trim();
    if (!typed) return null;
    return credentialReferenceError(typed);
  };

  const referenceItems = (): SelectItem[] => {
    const items: SelectItem[] = [];
    const envNames = [...new Set((props.envSuggestions ?? []).map((item) => item.trim()).filter(Boolean))];
    const secretNames = [...new Set((props.secretSuggestions ?? []).map((item) => item.trim()).filter(Boolean))];
    if (envNames.length) {
      items.push(
        ...envNames.map((envName) => ({
          value: `env:${envName}`,
          title: envName,
          group: t("settings.credential.group.env"),
        })),
      );
    }
    if (secretNames.length) {
      items.push(
        ...secretNames.map((secretName) => ({
          value: `secret:${secretName}`,
          title: secretName,
          group: t("settings.credential.group.secret"),
        })),
      );
    }
    const typed = query().trim();
    if (kind() === "env" && typed && !envNames.includes(typed)) {
      // A pasted value is not a name: keep it out of the visible title (the
      // chosen value is still validated before it can be saved).
      const typedLabel = ENV_NAME_PATTERN.test(typed) ? typed : FIXED_SECRET_MASK;
      items.push({
        value: `env:${typed}`,
        title: t("settings.credential.useEnv", { name: typedLabel }),
        group: t("settings.credential.group.typed"),
      });
    }
    return items;
  };

  const setKind = (next: CredentialKind) => {
    props.onKindChange(next);
    const current = name();
    props.onReferenceChange(credentialReference(next, current));
    query.set("");
  };

  const unavailable = () => !props.secretStorageAvailable;
  const serviceKeyActive = () => props.mode === "service-key";
  const canSaveKey = () =>
    !props.disabled &&
    !props.keySaving &&
    !unavailable() &&
    !!props.keyValue.trim() &&
    !!props.onSaveKey;

  return (
    <Field
      label={t("settings.credential.label")}
      required
      hint={
        serviceKeyActive()
          ? t("settings.credential.serviceKeyHint")
          : t("settings.credential.referenceHint")
      }
      error={humanizeCredentialError(props.error) ?? undefined}
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Segmented
          testID={`${testID()}-mode`}
          accessibilityLabel={t("settings.credential.modeA11y")}
          style={{ alignSelf: "stretch" }}
          items={[
            { id: "service-key", label: t("settings.credential.mode.serviceKey"), disabled: unavailable() || props.disabled, testID: `${testID()}-mode-service-key` },
            { id: "reference", label: t("settings.credential.mode.reference"), disabled: props.disabled, testID: `${testID()}-mode-reference` },
          ]}
          value={props.mode}
          onChange={(mode) => props.onModeChange(mode as CredentialMode)}
        />
        {unavailable() ? (
          <View
            testID={`${testID()}-unavailable`}
            style={{
              borderRadius: space.sm, ...corners(),
              borderWidth: 1,
              borderColor: color.border,
              backgroundColor: color.muted,
              padding: space.sm,
            }}
          >
            <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.code), color: color.mutedForeground }}>
              {secretStorageUnavailableText(props.secretStorageReason)}
            </Text>
          </View>
        ) : null}
        {serviceKeyActive() ? (
          <View style={{ flexDirection: "column", gap: space.sm }}>
            {/* Retained-migration gap: sg InputGroupInput would be strict controlled and has no
                masked/maxLength/invalid/readonly contract, so the credential field keeps the
                sg-backed kit Input (sg Input with masked/invalid/maxLength) and a trailing Button. */}
            <Input
              testID={`${testID()}-service-key`}
              accessibilityLabel={t("settings.credential.mode.serviceKey")}
              value={props.keyValue}
              placeholder={unavailable() ? t("settings.credential.serviceKeyPlaceholderUnavailable") : t("settings.credential.serviceKeyPlaceholder")}
              masked
              maxLength={4096}
              invalid={props.invalid}
              disabled={props.disabled || unavailable() || props.keySaving}
              onChange={(value) => props.onKeyValueChange(value)}
              trailing={
                <Button
                  testID={`${testID()}-save`}
                  variant="outline"
                  size="default"
                  icon="key"
                  label={props.keySaving ? t("settings.credential.saving") : t("settings.credential.save")}
                  accessibilityLabel={t("settings.credential.saveA11y")}
                  loading={props.keySaving}
                  disabled={!canSaveKey()}
                  onPress={() => props.onSaveKey?.()}
                />
              }
            />
            {props.preview ? (
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{t("settings.credential.current")}</Text>
                <Text
                  testID={`${testID()}-preview`}
                  style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.foreground }}
                >
                  {secretPreviewLabel(props.preview)}
                </Text>
                <Badge variant="success" label={t("settings.credential.saved")} />
              </View>
            ) : null}
          </View>
        ) : (
          <Combobox
            testID={`${testID()}-reference`}
            accessibilityLabel={t("settings.credential.mode.reference")}
            size="field"
            height={fieldHeightProp()}
            items={referenceItems()}
            value={props.reference ? [credentialReferenceDisplay(props.reference)] : []}
            query={query()}
            onQueryChange={query.set}
            onChange={(values) => {
              const next = values[0] ?? "";
              props.onReferenceChange(next);
              const parsed = parseCredentialReference(next);
              if (parsed) props.onKindChange(parsed.kind);
              query.set("");
            }}
            placeholder={t("settings.credential.referencePlaceholder")}
            disabled={props.disabled}
            invalid={props.invalid}
            cleanable={false}
            prefix={
              <View style={{ height: "100%", justifyContent: "center" }}>
                <ToggleGroup
                  testID={`${testID()}-kind`}
                  accessibilityLabel={t("settings.credential.kindA11y")}
                  options={[
                    { value: "env", label: "env" },
                    { value: "secret", label: "secret" },
                  ]}
                  value={kind()}
                  disabled={props.disabled}
                  onChange={(value) => setKind(value === "secret" ? "secret" : "env")}
                />
              </View>
            }
          />
        )}
        {!serviceKeyActive() && queryError() ? (
          <Text
            testID={`${testID()}-query-error`}
            style={{ fontSize: typeScale.sm, color: color.danger }}
          >
            {queryError() ?? ""}
          </Text>
        ) : null}
        {!serviceKeyActive() && name() ? (
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {t("settings.credential.willSaveAs")} <Text style={{ fontFamily: font.mono, color: color.foreground }}>{credentialReferenceDisplay(props.reference)}</Text>
          </Text>
        ) : null}
      </View>
    </Field>
  );
}
