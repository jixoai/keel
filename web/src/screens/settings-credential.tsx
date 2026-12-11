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
import { signal, Text, View } from "nsh";
import {
  Badge,
  Button,
  Combobox,
  Field,
  Input,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  Segmented,
  Select,
  type SelectItem,
  corners,
  lineHeight,} from "../ui/kit";
import { color, font, space, typeScale } from "../ui/kit";
import { FIXED_SECRET_MASK, secretPreviewLabel } from "../data/model-catalog";
import { fieldHeight, fieldHeightProp } from "./books/common";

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
  if (!parsed) return "凭据引用不能为空：选择 env 或 secret，并填写名称。";
  if (parsed.kind === "env" && !ENV_NAME_PATTERN.test(parsed.name)) {
    return "环境变量名只能包含字母、数字和下划线，且不能以数字开头；不要把密钥值粘贴到这里。";
  }
  if (parsed.kind === "secret" && !SECRET_NAME_PATTERN.test(parsed.name)) {
    return "密钥名只能包含字母、数字和下划线（最长 64），且不能以数字开头；不要把密钥值粘贴到这里。";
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
    return "服务端尚未启用密钥存储，请联系管理员启用后重启；当前可使用「凭据引用」。";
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
  const query = signal("");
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
          group: "环境变量",
        })),
      );
    }
    if (secretNames.length) {
      items.push(
        ...secretNames.map((secretName) => ({
          value: `secret:${secretName}`,
          title: secretName,
          group: "密钥",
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
        title: `使用环境变量 “${typedLabel}”`,
        group: "输入",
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
      label="凭据"
      required
      hint={
        serviceKeyActive()
          ? "把密钥粘贴一次，Keel 写入服务端加密的租户密钥库；配置里只保留 secret:provider_<id> 引用。"
          : "凭据引用写作 env:NAME 或 secret:NAME；这里永远不存凭据的值。内置 Provider 的 env:NAME 在环境变量未设置时会自动改用同名密钥。"
      }
      error={humanizeCredentialError(props.error) ?? undefined}
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Segmented<CredentialMode>
          testID={`${testID()}-mode`}
          accessibilityLabel="凭据模式"
          size="field"
          height={fieldHeight()}
          fullWidth
          items={[
            { id: "service-key", label: "服务密钥", disabled: unavailable() || props.disabled },
            { id: "reference", label: "凭据引用", disabled: props.disabled },
          ]}
          value={props.mode}
          onSelect={(mode) => props.onModeChange(mode)}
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
            <InputGroup
              size="field"
              height={fieldHeightProp()}
              invalid={props.invalid}
              disabled={props.disabled || unavailable() || props.keySaving}
            >
              <InputGroupInput
                testID={`${testID()}-service-key`}
                accessibilityLabel="服务密钥"
                value={props.keyValue}
                placeholder={unavailable() ? "服务端未启用密钥存储" : "sk-…（只保存一次，不回显）"}
                masked
                maxLength={4096}
                onChange={(value) => props.onKeyValueChange(value)}
              />
              <InputGroupAddon align="inline-end">
                <InputGroupButton
                  testID={`${testID()}-save`}
                  variant="outline"
                  size="sm"
                  icon="key"
                  label={props.keySaving ? "保存中…" : "保存密钥"}
                  accessibilityLabel="保存服务密钥"
                  loading={props.keySaving}
                  disabled={!canSaveKey()}
                  onPress={() => props.onSaveKey?.()}
                />
              </InputGroupAddon>
            </InputGroup>
            {props.preview ? (
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>当前凭据</Text>
                <Text
                  testID={`${testID()}-preview`}
                  style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.foreground }}
                >
                  {secretPreviewLabel(props.preview)}
                </Text>
                <Badge variant="success" label="已保存" />
              </View>
            ) : null}
          </View>
        ) : (
          <Combobox
            testID={`${testID()}-reference`}
            accessibilityLabel="凭据引用"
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
            placeholder="选择或输入名称"
            disabled={props.disabled}
            invalid={props.invalid}
            cleanable={false}
            prefix={
              <Select
                testID={`${testID()}-kind`}
                accessibilityLabel="凭据类型"
                items={[
                  { value: "env", title: "env" },
                  { value: "secret", title: "secret" },
                ]}
                value={kind()}
                disabled={props.disabled}
                size="field"
                variant="ghost"
                onChange={(value) => setKind(value === "secret" ? "secret" : "env")}
              />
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
            将保存为 <Text style={{ fontFamily: font.mono, color: color.foreground }}>{credentialReferenceDisplay(props.reference)}</Text>
          </Text>
        ) : null}
      </View>
    </Field>
  );
}
