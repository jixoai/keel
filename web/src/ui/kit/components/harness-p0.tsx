// TUI harness · P0 kit components (#441; retained/PagerHeader migration #528) —
// Toggle/ToggleGroup, Link and NavStack/NavPage/PageHeader, each driving a
// readout the TUI gate asserts on. NavStack mutations come from external
// controls because the TUI host does not deliver presses to controls mounted
// inside a native NavPage. `@sg-v2.2.0` NavStack takes a `createNavStack`
// state and reports `onChange(event.routes)`; NavPage takes an explicit
// `header` element — the harness builds it with sg `PageHeader` (title,
// leading back IconButton, actions).
import { mount, signal, Text, View } from "nsh";
import { typeScale } from "../tokens";
import { Button, createNavStack, IconButton, Link, NavPage, NavStack, PageHeader, Toggle, ToggleGroup } from "../index";

const standalone = signal(0);
const controlled = signal(false);
const group = signal<string | null>("bold");
const pressed = signal("未按下");
const routes = signal("首页");
const headerBacks = signal(0);
const nav = createNavStack<string>(["首页"]);

function Page(props: { title: string; testID?: string; back?: () => void; depth?: () => number; content: string; contentTestID: string; custom?: boolean }) {
  return (
    <NavPage
      testID={props.testID}
      header={
        <PageHeader
          title={props.title}
          leading={
            <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
              {props.back ? (
                <IconButton
                  testID={props.testID ? `${props.testID}-back` : undefined}
                  icon="chevron-left"
                  label="返回"
                  variant="ghost"
                  size="sm"
                  onPress={props.back}
                />
              ) : null}
              {props.custom && props.depth ? (
                <Text testID="nav-custom-depth" style={{ fontSize: typeScale.sm }}>{`depth=${props.depth()}`}</Text>
              ) : null}
            </View>
          }
          actions={props.custom ? <Text style={{ fontSize: typeScale.sm }}>自定义页头</Text> : undefined}
        />
      }
    >
      <View style={{ padding: 8 }}>
        <Text testID={props.contentTestID} style={{ fontSize: typeScale.sm }}>{props.content}</Text>
      </View>
    </NavPage>
  );
}

function Harness() {
  const depth = () => nav.routes().length;
  return (
    <View style={{ flex: 1, flexDirection: "column", gap: 8, padding: 8 }}>
      <View style={{ flexDirection: "row", gap: 8, flexWrap: "wrap" }}>
        <Toggle testID="toggle-bold" label="加粗" onPressedChange={() => standalone.update((n) => n + 1)} />
        <Toggle
          testID="toggle-controlled"
          label="斜体"
          pressed={controlled()}
          onPressedChange={(next) => controlled.set(next)}
        />
        <Toggle testID="toggle-disabled" label="禁用开关" disabled />
      </View>
      <Text testID="toggle-readout" style={{ fontSize: typeScale.sm }}>
        {`standalone=${standalone()} controlled=${controlled()}`}
      </Text>

      <ToggleGroup
        testID="toggle-group"
        accessibilityLabel="文本样式"
        options={[
          { value: "bold", label: "组加粗" },
          { value: "italic", label: "组斜体" },
        ]}
        value={group()}
        onChange={(next) => group.set(next)}
      />
      <Text testID="toggle-group-readout" style={{ fontSize: typeScale.sm }}>
        {`group=${group() ?? "none"}`}
      </Text>

      <View style={{ flexDirection: "row", gap: 8, alignItems: "center" }}>
        <Link
          testID="link-docs"
          href="https://keel.test/docs"
          label="文档"
          onPress={() => pressed.set("已按下")}
        />
        <Link testID="link-disabled" href="https://keel.test/docs" label="禁用链接" disabled />
      </View>
      <Text testID="link-readout" style={{ fontSize: typeScale.sm }}>
        {`link=${pressed()}`}
      </Text>

      <Text testID="nav-routes" style={{ fontSize: typeScale.sm }}>
        {`routes=${nav.routes().join(",")}`}
      </Text>
      <Text testID="nav-backs" style={{ fontSize: typeScale.sm }}>
        {`headerBacks=${headerBacks()}`}
      </Text>
      <View style={{ flexDirection: "row", gap: 8, flexWrap: "wrap" }}>
        <Button testID="nav-external-push-detail" label="外部打开详情" onPress={() => nav.push("详情")} />
        <Button testID="nav-external-push-guard" label="外部打开拦截" onPress={() => nav.push("拦截")} />
        <Button testID="nav-external-push-custom" label="外部打开自定义" onPress={() => nav.push("自定义")} />
        <Button testID="nav-external-pop" label="外部返回" onPress={() => nav.pop()} />
      </View>
      <View testID="nav-demo" style={{ height: 160, borderWidth: 1 }}>
        <NavStack state={nav} onChange={(event) => routes.set(event.routes.join(","))}>
          {(route) =>
            route === "首页" ? (
              <Page testID="nav-page-home" title="首页" content="选择一项任务查看详情。" contentTestID="nav-home-content" />
            ) : route === "详情" ? (
              <Page testID="nav-page-detail" title="详情" back={() => nav.pop()} content="详情内容" contentTestID="nav-detail-content" />
            ) : route === "拦截" ? (
              <Page testID="nav-page-guard" title="拦截" back={() => nav.pop()} content="拦截内容" contentTestID="nav-guard-content" />
            ) : (
              <Page testID="nav-page-custom" title="自定义" back={() => nav.pop()} depth={depth} custom content="自定义页头内容" contentTestID="nav-custom-content" />
            )
          }
        </NavStack>
      </View>
      <Text testID="nav-on-change" style={{ fontSize: typeScale.sm }}>{`onChange=${routes()}`}</Text>
      <PageHeader
        title="独立页头"
        description="sg PageHeader：标题/说明/eyebrow/leading/actions"
        eyebrow="概览"
        leading={
          <IconButton
            testID="standalone-header-back"
            icon="chevron-left"
            label="返回"
            variant="ghost"
            size="sm"
            onPress={() => headerBacks.update((n) => n + 1)}
          />
        }
        testID="standalone-header"
        titleTestID="standalone-header-title"
      />
    </View>
  );
}

mount(Harness);
