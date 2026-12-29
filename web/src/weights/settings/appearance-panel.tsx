// The 外观 section UI, composed from kit atoms (issue #717). Moved out of the
// settings screen; SettingsAppearanceWeight owns the colour preference state.
import { colorScheme } from "nsh";
import { t } from "nsh/i18n";
import { Card, CardContent, CardHeader, Field, RadioGroup } from "../../ui/kit";
import { applyLocale, localePreference, type LocalePreference } from "../../ui/locale";
import type { AppearanceState } from "./appearance.machine";

export function AppearancePanel(props: { preference: () => AppearanceState; onSelect: (preference: AppearanceState) => void }) {
  const currentScheme = () =>
    colorScheme() === "dark" ? t("settings.appearance.dark") : t("settings.appearance.light");
  const languageLabel = () => {
    const preference = localePreference();
    if (preference === "zh-CN") return t("settings.language.zh");
    if (preference === "en") return t("settings.language.en");
    return t("settings.language.system");
  };
  return (
    <Card testID="settings-appearance">
      <CardHeader title={t("settings.appearance.title")} description={t("settings.appearance.description")} />
      <CardContent>
        <Field
          label={t("settings.appearance.preference")}
          hint={
            props.preference() === "system"
              ? t("settings.appearance.currentSystem", { value: currentScheme() })
              : t("settings.appearance.current", { value: currentScheme() })
          }
        >
          <RadioGroup
            value={props.preference()}
            options={[
              { value: "system", label: t("settings.appearance.system") },
              { value: "light", label: t("settings.appearance.light") },
              { value: "dark", label: t("settings.appearance.dark") },
            ]}
            onChange={(value) => props.onSelect(value as AppearanceState)}
            accessibilityLabel={t("settings.appearance.preference")}
            testID="settings-appearance-preference"
          />
        </Field>
        <Field
          label={t("settings.language.title")}
          hint={`${t("settings.language.hint")} ${t("settings.language.current", { language: languageLabel() })}`}
        >
          <RadioGroup
            value={localePreference()}
            options={[
              { value: "system", label: t("settings.language.system") },
              { value: "zh-CN", label: t("settings.language.zh") },
              { value: "en", label: t("settings.language.en") },
            ]}
            onChange={(value) => applyLocale(value as LocalePreference)}
            accessibilityLabel={t("settings.language.title")}
            testID="settings-language-preference"
          />
        </Field>
      </CardContent>
    </Card>
  );
}
