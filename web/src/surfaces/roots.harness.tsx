// TUI harness · the three provider surface roots mounted in one place.
//
// The floating canvas page-surface audit (design §4, #602 slice 1) made
// `image-surface`, `realtime-surface` and `speech-surface` transparent so the
// floating card's face shows through; their own cards/docks keep their fills.
// The product reaches these surfaces through the conversation dispatch, whose
// fixture needs a selection switch per provider; mounting the surfaces directly
// lets one test pin each root's own background.
import { mount, View } from "nsh";
import { ImageSurface } from "./image";
import { RealtimeSurface } from "./realtime";
import { SpeechSurface } from "./speech";

function Harness() {
  return (
    <View style={{ flex: 1 }}>
      <View testID="wrap-image"><ImageSurface wide={false} /></View>
      <View testID="wrap-realtime"><RealtimeSurface wide={false} /></View>
      <View testID="wrap-speech"><SpeechSurface wide={false} mode="stt" /></View>
    </View>
  );
}

mount(Harness);
