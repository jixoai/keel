// The smoke subject for the vendored Solid Glass layer (issue #488, slice 1).
// It consumes the layer only through the barrel, so the test proves the pinned
// submodule compiles, imports and reads its theme — not just that files exist.
import { mount, Text, token, View } from "nsh";
import {
  AIChatView,
  AccordionPanel,
  AccordionTrigger,
  AppShell,
  Badge,
  Btn,
  Button,
  Calendar,
  ColorPicker,
  DataTable,
  DockArea,
  Drawer,
  GlassSwitch,
  InlineConfirm,
  Waveform,
  hudSurface,
  Editor,
  EmojiPicker,
  GradientText,
  InputGroup,
  ItemGroup,
  Listbox,
  Menu,
  MenuBar,
  MenuSectionHeading,
  NativeShell,
  NavPage,
  NavStack,
  PageHeader,
  Panel,
  PasswordInput,
  RichEditor,
  RingMeter,
  Scrollbar,
  SG_VERSION,
  SmallWindow,
  SplitView,
  Reasoning,
  Status,
  TextView,
  TurnStatus,
  TitleBar,
  Toolbar,
  UnifiedShell,
  createNavStack,
  ringMeterTicks,
  smallWindowLabel,
  smallWindowTier,
} from "./solid-glass";

function SolidGlassSmoke() {
  return (
    <Panel>
      <View style={{ gap: 8 }}>
        <Text>solid-glass smoke</Text>
        <Btn accessibilityLabel="solid-glass action" label="Solid Glass Btn" kind="primary" />
        <Text>{`brand=${String(token("brand"))}`}</Text>
        <Text>{`radii=${String(token("radius"))}/${String(token("radius-control"))}`}</Text>
        <Text>{`appShell=${typeof AppShell}`}</Text>
        <Text>{`nativeShell=${typeof NativeShell}`}</Text>
        <Text>{`unifiedShell=${typeof UnifiedShell}`}</Text>
        <Text>{`button=${typeof Button}`}</Text>
        <Text>{`badge=${typeof Badge}`}</Text>
        <Text>{`calendar=${typeof Calendar}`}</Text>
        <Text>{`colorPicker=${typeof ColorPicker}`}</Text>
        <Text>{`emojiPicker=${typeof EmojiPicker}`}</Text>
        <Text>{`dataTable=${typeof DataTable}`}</Text>
        <Text>{`toolbar=${typeof Toolbar}`}</Text>
        <Text>{`menuBar=${typeof MenuBar}`}</Text>
        <Text>{`drawer=${typeof Drawer}`}</Text>
        <Text>{`scrollbar=${typeof Scrollbar}`}</Text>
        <Text>{`accordionTrigger=${typeof AccordionTrigger}`}</Text>
        <Text>{`accordionPanel=${typeof AccordionPanel}`}</Text>
        <Text>{`editor=${typeof Editor}`}</Text>
        <Text>{`richEditor=${typeof RichEditor}`}</Text>
        <Text>{`textView=${typeof TextView}`}</Text>
        <Text>{`splitView=${typeof SplitView}`}</Text>
        <Text>{`dockArea=${typeof DockArea}`}</Text>
        <Text>{`navStack=${typeof NavStack}`}</Text>
        <Text>{`navPage=${typeof NavPage}`}</Text>
        <Text>{`titleBar=${typeof TitleBar}`}</Text>
        <Text>{`menu=${typeof Menu}`}</Text>
        <Text>{`sgVersion=${SG_VERSION}`}</Text>
        <GlassSwitch label="visible-switch-label" accessibilityLabel="smoke-switch-label" checked={false} onChange={() => {}} />
        <Text>{`waveform=${typeof Waveform}`}</Text>
        <Text>{`inlineConfirm=${typeof InlineConfirm}`}</Text>
        <Text>{`hudSurface=${typeof hudSurface}`}</Text>
        <Text>{`ringMeter=${typeof RingMeter}`}</Text>
        <Text>{`ringMeterTicks=${typeof ringMeterTicks}`}</Text>
        <Text>{`smallWindow=${typeof SmallWindow}`}</Text>
        <Text>{`smallWindowTier=${typeof smallWindowTier}`}</Text>
        <Text>{`smallWindowLabel=${typeof smallWindowLabel}`}</Text>
        <Text>{`itemGroup=${typeof ItemGroup}`}</Text>
        <Text>{`listbox=${typeof Listbox}`}</Text>
        <Text>{`status=${typeof Status}`}</Text>
        <Text>{`passwordInput=${typeof PasswordInput}`}</Text>
        <Text>{`pageHeader=${typeof PageHeader}`}</Text>
        <Text>{`menuSectionHeading=${typeof MenuSectionHeading}`}</Text>
        <Text>{`inputGroup=${typeof InputGroup}`}</Text>
        <GradientText testID="gradient-text" label="Gradient smoke" tone="brand" fontSize={18} />
        <Text>{`gradientText=${typeof GradientText}`}</Text>
        <TurnStatus testID="turn-status" label="smoke turn" />
        <Reasoning testID="reasoning-stream" streaming title="smoke reasoning" />
        <Text>{`aiChatView=${typeof AIChatView}`}</Text>
      </View>
    </Panel>
  );
}

mount(SolidGlassSmoke);
