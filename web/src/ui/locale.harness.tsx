// The interface-language probe (issue #506). It renders the same resolution
// the app root uses, so a test can give the app locale settings and assert
// what `t` shows and what `<html lang>` must report. Not part of the product.
import { mount, Text, View } from "nsh";
import { documentLang, matchedTranslation, shownLocale } from "./locale";

function LocaleProbe() {
  const shown = () => shownLocale();
  return (
    <View style={{ gap: 4 }}>
      <Text>{`shown=${shown()}`}</Text>
      <Text>{`lang=${documentLang()}`}</Text>
      <Text>{`matched=${matchedTranslation(shown()) || "(none)"}`}</Text>
    </View>
  );
}

mount(LocaleProbe);
