// TUI harness · S3 B0 prerequisites — the pinned Solid Glass primitives
// themselves, so `s3-b0-prereq.test.tsx` proves the selector/a11y/touch
// contract (B0.3) against what the pinned Solid Glass layer actually exposes
// (audited on sg-v1.8.1; current pin sg-v1.11.1):
//
//   - parts WITH a testID: Input/Textarea/Select/Combobox, Empty wrapper,
//     Skeleton, Tabs/DropdownMenu(trigger)/Dialog-like overlays;
//   - parts WITHOUT a testID: Label, Checkbox, Switch, RadioGroup/Radio,
//     Separator, menu items — their role/accessible name and state are the
//     stable contract (label:/role:/text: selectors or a no-paint wrapper).
//
// No Keel wrappers are mounted here: this is the upstream surface, so the
// contract can be verified before B1–B4 migrate any component.
import { mount, signal, Text, View } from "nsh";
import {
  Button as GlassButton,
  Checkbox as GlassCheckbox,
  Combobox as GlassCombobox,
  DropdownMenu as GlassDropdownMenu,
  Empty as GlassEmpty,
  Input as GlassInput,
  Kbd as GlassKbd,
  Label as GlassLabel,
  Progress as GlassProgress,
  Radio as GlassRadio,
  RadioGroup as GlassRadioGroup,
  Select as GlassSelect,
  Separator as GlassSeparator,
  Skeleton as GlassSkeleton,
  Switch as GlassSwitch,
  Tabs as GlassTabs,
  Textarea as GlassTextarea,
} from "../../solid-glass";

const checked = signal(false);
const switched = signal(false);
const radio = signal("one");
const select = signal<string | null>("a");
const combo = signal<string[]>(["a"]);
const tab = signal("a");

mount(() => (
  <View style={{ flex: 1, flexDirection: "column", gap: 6, padding: 8 }}>
    <View testID="b0-label-wrap">
      <GlassLabel text="字段标签" required />
    </View>
    <GlassInput testID="b0-input" accessibilityLabel="输入标签" placeholder="输入" invalid />
    <GlassTextarea testID="b0-textarea" accessibilityLabel="文本域标签" rows={2} error="必填" />
    <GlassSelect
      testID="b0-select"
      accessibilityLabel="选择标签"
      items={[
        { value: "a", title: "甲选项" },
        { value: "b", title: "乙选项", disabled: true },
      ]}
      value={select()}
      onChange={(value) => select.set(value)}
      placeholder="请选择"
    />
    <GlassCombobox
      testID="b0-combobox"
      inputTestID="b0-combobox-input"
      accessibilityLabel="组合标签"
      items={[{ value: "a", title: "选项甲" }, { value: "b", title: "选项乙" }]}
      value={combo()}
      onChange={(value) => combo.set(value)}
    />
    <GlassCheckbox label="勾选标签" checked={checked()} onChange={(next) => checked.set(next)} />
    <GlassSwitch label="开关标签" checked={switched()} onChange={(next) => switched.set(next)} />
    <GlassRadioGroup accessibilityLabel="单选组" axis="horizontal">
      <GlassRadio label="选项一" checked={radio() === "one"} onChange={() => radio.set("one")} />
      <GlassRadio label="选项二" checked={radio() === "two"} onChange={() => radio.set("two")} />
    </GlassRadioGroup>
    <GlassTabs
      testID="b0-tabs"
      accessibilityLabel="标签组"
      items={[{ id: "a", label: "标签一" }, { id: "b", label: "标签二" }]}
      value={tab()}
      onChange={(id) => tab.set(id)}
    />
    <View testID="b0-menu-wrap">
      <GlassDropdownMenu
        trigger={<GlassButton label="打开菜单" />}
        items={[
          { id: "one", label: "第一项", onSelect: () => {} },
          { id: "two", label: "第二项", destructive: true, onSelect: () => {} },
        ]}
      />
    </View>
    <View testID="b0-progress-wrap">
      <GlassProgress label="进度标签" value={40} />
    </View>
    <View testID="b0-empty-wrap">
      <GlassEmpty icon="inbox" title="空标题" description="空描述" testID="b0-empty" />
    </View>
    <View testID="b0-separator-wrap">
      <GlassSeparator label="分隔文字" />
    </View>
    <GlassSkeleton testID="b0-skeleton" width={100} height={8} />
    <GlassKbd label="K" />
    <Text testID="b0-readout">{`checked=${checked()} switched=${switched()} radio=${radio()} select=${select() ?? "none"} combo=${combo().join("/")} tab=${tab()}`}</Text>
  </View>
));
