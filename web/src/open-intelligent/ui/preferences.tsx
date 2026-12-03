// Preferences: the source entry's "preference controller" rebuilt as a real
// NSH panel. NSH has no DOM data attributes; appearance goes through
// setColorScheme(), and the rest of the preference record persists in the
// public Storage key-value API for the app's own styles to read.
import type { StyleProp, ViewStyle } from "nsh";
import { computed, effect, setColorScheme, signal, Storage, Text, View } from "nsh";
import { Button, Label } from "./primitives";
import { Icon } from "./icons";
import { SegmentedControl, Switch } from "./selection";
import { alpha, color, radius, space, typeScale, weight } from "./tokens";
import { glassField, glassStateFill } from "./styles";

export type PreferenceAppearance = "system" | "light" | "dark";
export type PreferenceView = "list" | "grid";
export type PreferenceDensity = "comfortable" | "compact";

export interface PreferencesValue {
  appearance: PreferenceAppearance;
  view: PreferenceView;
  density: PreferenceDensity;
  reduceMotion: boolean;
}

export const defaultPreferences: PreferencesValue = {
  appearance: "system",
  view: "list",
  density: "comfortable",
  reduceMotion: false,
};

export const PREFERENCES_STORAGE_KEY = "open-intelligent.preferences";

export interface PreferencesProps {
  value?: PreferencesValue;
  defaultValue?: PreferencesValue;
  onChange?: (value: PreferencesValue) => void;
  /** Where the record is persisted. `Storage` keeps strings across launches. */
  storageKey?: string;
  /** Apply appearance through `setColorScheme`; defaults to true. Set false
   * when the host owns appearance and only wants the preference record. */
  applyAppearance?: boolean;
  disabled?: boolean;
  title?: string;
  showPreview?: boolean;
  onError?: (message: string) => void;
  style?: StyleProp<ViewStyle>;
}

const coerce = (value: Partial<PreferencesValue> | null | undefined, fallback: PreferencesValue): PreferencesValue => {
  const appearance: PreferenceAppearance =
    value?.appearance === "system" || value?.appearance === "light" || value?.appearance === "dark"
      ? value.appearance
      : fallback.appearance;
  const view: PreferenceView = value?.view === "grid" ? "grid" : value?.view === "list" ? "list" : fallback.view;
  const density: PreferenceDensity =
    value?.density === "compact" ? "compact" : value?.density === "comfortable" ? "comfortable" : fallback.density;
  return {
    appearance,
    view,
    density,
    reduceMotion: typeof value?.reduceMotion === "boolean" ? value.reduceMotion : fallback.reduceMotion,
  };
};

const parseStored = (raw: string | null, fallback: PreferencesValue): PreferencesValue => {
  if (raw === null || raw === "") return fallback;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (parsed === null || typeof parsed !== "object") return fallback;
    return coerce(parsed as Partial<PreferencesValue>, fallback);
  } catch {
    return fallback;
  }
};

const storageMessage = (cause: unknown): string =>
  cause instanceof Error ? cause.message : String(cause);

export function Preferences(props: PreferencesProps) {
  const fallback = props.defaultValue ?? defaultPreferences;
  const internal = signal<PreferencesValue>(fallback);
  const shown = (): PreferencesValue => props.value ?? internal();
  const error = signal<string | null>(null);
  const loaded = signal(false);
  const key = () => props.storageKey ?? PREFERENCES_STORAGE_KEY;

  const applyAppearance = (appearance: PreferenceAppearance) => {
    if (props.applyAppearance === false) return;
    setColorScheme(appearance);
  };

  // Restore once. The source did this with a controller around the DOM; NSH
  // keeps the same data in Storage and applies the one global preference it
  // can express natively.
  let started = false;
  effect(() => {
    if (started || props.value !== undefined) {
      loaded.set(true);
      return;
    }
    started = true;
    void Storage.getItem(key())
      .then((raw) => {
        const restored = parseStored(raw, fallback);
        if (raw !== null && raw !== "") {
          internal.set(restored);
          applyAppearance(restored.appearance);
        }
        loaded.set(true);
      })
      .catch((cause: unknown) => {
        error.set(storageMessage(cause));
        loaded.set(true);
      });
  });

  const persist = (value: PreferencesValue) => {
    error.set(null);
    void Storage.setItem(key(), JSON.stringify(value)).catch((cause: unknown) => {
      const message = storageMessage(cause);
      error.set(message);
      props.onError?.(message);
    });
  };

  const update = (patch: Partial<PreferencesValue>) => {
    const next = coerce({ ...shown(), ...patch }, fallback);
    if (props.value === undefined) internal.set(next);
    if (patch.appearance !== undefined) applyAppearance(next.appearance);
    persist(next);
    props.onChange?.(next);
  };

  const reset = () => {
    const next = fallback;
    if (props.value === undefined) internal.set(next);
    applyAppearance(next.appearance);
    props.onChange?.(next);
    error.set(null);
    void Storage.removeItem(key()).catch((cause: unknown) => error.set(storageMessage(cause)));
  };

  const previewFiles = [
    { name: "Q3 roadmap.pdf", detail: "2.4 MB" },
    { name: "Launch checklist.md", detail: "12 KB" },
    { name: "Offsite photos", detail: "24 items" },
    { name: "Brand assets.zip", detail: "18 MB" },
  ];
  const preference = computed(() => shown());
  const grid = computed(() => preference().view === "grid");
  const compact = computed(() => preference().density === "compact");

  return (
    <View
      accessibilityLabel="Preferences"
      style={[
        {
          width: "100%",
          maxWidth: 520,
          flexDirection: "column",
          gap: space.lg,
          padding: space.lg,
          borderRadius: radius.lg,
          ...glassField(),
          opacity: props.disabled ? 0.55 : 1,
        },
        props.style ?? null,
      ]}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <View
          style={{
            width: 30,
            height: 30,
            borderRadius: radius.md,
            ...glassStateFill(),
            alignItems: "center",
            justifyContent: "center",
          }}
        >
          <Icon name="settings" size={15} tint={color.brand} />
        </View>
        <View style={{ flex: 1, flexDirection: "column" }}>
          <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
            {props.title ?? "Preferences"}
          </Text>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {loaded() ? "Saved in NSH Storage · applied immediately" : "Restoring saved preferences…"}
          </Text>
        </View>
        <Button size="sm" variant="ghost" label="Reset" disabled={props.disabled} onPress={reset} />
      </View>

      <View style={{ flexDirection: "column", gap: space.md }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <View style={{ width: 112 }}>
            <Label disabled={props.disabled}>Appearance</Label>
          </View>
          <SegmentedControl
            label="Appearance"
            value={preference().appearance}
            disabled={props.disabled}
            onChange={(value) => update({ appearance: value as PreferenceAppearance })}
            options={[
              { value: "system", label: "System" },
              { value: "light", label: "Light", icon: "sun" },
              { value: "dark", label: "Dark", icon: "moon" },
            ]}
          />
        </View>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <View style={{ width: 112 }}>
            <Label disabled={props.disabled}>File view</Label>
          </View>
          <SegmentedControl
            label="File view"
            value={preference().view}
            disabled={props.disabled}
            onChange={(value) => update({ view: value as PreferenceView })}
            options={[
              { value: "list", label: "List", icon: "list" },
              { value: "grid", label: "Grid", icon: "grid" },
            ]}
          />
        </View>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <View style={{ width: 112 }}>
            <Label disabled={props.disabled}>Density</Label>
          </View>
          <SegmentedControl
            label="Density"
            value={preference().density}
            disabled={props.disabled}
            onChange={(value) => update({ density: value as PreferenceDensity })}
            options={[
              { value: "comfortable", label: "Comfortable" },
              { value: "compact", label: "Compact" },
            ]}
          />
        </View>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <View style={{ width: 112 }}>
            <Label disabled={props.disabled}>Reduce motion</Label>
          </View>
          <Switch
            checked={preference().reduceMotion}
            disabled={props.disabled}
            accessibilityLabel="Reduce motion"
            label={preference().reduceMotion ? "Reduced" : "Full"}
            onChange={(checked) => update({ reduceMotion: checked })}
          />
        </View>
      </View>

      {props.showPreview !== false ? (
        <View
          style={{
            flexDirection: "column",
            gap: space.xs,
            padding: space.sm,
            borderRadius: radius.md,
            backgroundColor: color.glassState,
            borderWidth: 1,
            borderColor: color.glassStateEdge,
          }}
        >
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
            <Icon name={grid() ? "grid" : "list"} size={12} tint={color.mutedForeground} />
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              Live preview · {grid() ? "grid" : "list"} · {compact() ? "compact" : "comfortable"}
            </Text>
            <View style={{ flex: 1 }} />
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              {preference().reduceMotion ? "motion reduced" : "motion on"}
            </Text>
          </View>
          <View
            style={{
              flexDirection: grid() ? "row" : "column",
              flexWrap: grid() ? "wrap" : "nowrap",
              gap: compact() ? space.xxs : space.sm,
            }}
          >
            {previewFiles.map((file) => (
              <View
                style={{
                  width: grid() ? "48%" : "100%",
                  minWidth: grid() ? 120 : 0,
                  flexDirection: "row",
                  alignItems: "center",
                  gap: space.xs,
                  paddingHorizontal: space.sm,
                  paddingVertical: compact() ? 2 : space.xs,
                  borderRadius: radius.sm,
                  backgroundColor: color.field,
                  borderWidth: 1,
                  borderColor: color.fieldEdge,
                }}
              >
                <Icon name="file-text" size={11} tint={color.mutedForeground} />
                <Text style={{ flex: 1, fontSize: typeScale.xs, color: color.foreground, numberOfLines: 1 }}>
                  {file.name}
                </Text>
                {!compact() ? (
                  <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>{file.detail}</Text>
                ) : null}
              </View>
            ))}
          </View>
        </View>
      ) : null}

      <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
        <Icon name="database" size={11} tint={color.mutedForeground} />
        <Text style={{ flex: 1, fontSize: typeScale["2xs"], color: color.mutedForeground, numberOfLines: 2 }}>
          Source: a JS controller writing DOM data attributes. NSH has no DOM, so this panel applies appearance with setColorScheme and persists the record in Storage.
        </Text>
      </View>
      {error() !== null ? (
        <Text accessibilityLiveRegion="polite" style={{ fontSize: typeScale.xs, color: color.danger }}>
          {error()}
        </Text>
      ) : null}
      {props.disabled ? (
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Preferences are locked by policy.</Text>
      ) : null}
    </View>
  );
}
