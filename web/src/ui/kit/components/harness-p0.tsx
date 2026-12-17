// TUI harness · P0 kit components (#441) — Toggle/ToggleGroup, Link and
// NavStack/NavPage/PageHeader, each driving a readout the TUI gate asserts on.
import { mount, signal, Text, View } from "nsh";
import { typeScale } from "../tokens";
import { Button, createNavStack, Link, NavPage, NavStack, PageHeader, Toggle, ToggleGroup } from "../index";

const standalone = signal(0);
const controlled = signal(false);
const group = signal<string[]>(["bold"]);
const opened = signal("未打开");
const pressed = signal("未按下");
const backs = signal(0);
const routes = signal("首页");
const nav = createNavStack<string>(["首页"]);

function Harness() {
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
        multiple
        value={group()}
        onValueChange={(next) => group.set(next)}
      >
        <Toggle value="bold" label="组加粗" />
        <Toggle value="italic" label="组斜体" />
      </ToggleGroup>
      <Text testID="toggle-group-readout" style={{ fontSize: typeScale.sm }}>
        {`group=${group().join(",") || "none"}`}
      </Text>
      <ToggleGroup testID="toggle-group-default" accessibilityLabel="默认样式" multiple defaultValue={["bold"]}>
        <Toggle testID="ug-bold" value="bold" label="默认加粗" />
        <Toggle testID="ug-italic" value="italic" label="默认斜体" />
      </ToggleGroup>

      <View style={{ flexDirection: "row", gap: 8, alignItems: "center" }}>
        <Link
          testID="link-docs"
          href="https://keel.test/docs"
          openWith="app"
          label="文档"
          icon
          onOpen={() => opened.set("已打开")}
          onPress={() => pressed.set("已按下")}
        />
        <Link testID="link-disabled" href="https://keel.test/docs" label="禁用链接" disabled />
      </View>
      <Text testID="link-readout" style={{ fontSize: typeScale.sm }}>
        {`link=${opened()} ${pressed()}`}
      </Text>

      <Text testID="nav-routes" style={{ fontSize: typeScale.sm }}>
        {`routes=${nav.routes().join(",")}`}
      </Text>
      <Text testID="nav-backs" style={{ fontSize: typeScale.sm }}>
        {`backs=${backs()}`}
      </Text>
      <View testID="nav-demo" style={{ height: 180, borderWidth: 1 }}>
        <NavStack state={nav} onChange={(next) => routes.set(next.join(","))}>
          {(route) =>
            route === "首页" ? (
              <NavPage testID="nav-page-home" title="首页">
                <View style={{ padding: 8, gap: 8 }}>
                  <Button testID="nav-push-detail" label="打开详情" onPress={() => nav.push("详情")} />
                  <Button testID="nav-push-custom" label="打开自定义" onPress={() => nav.push("自定义")} />
                </View>
              </NavPage>
            ) : route === "详情" ? (
              <NavPage testID="nav-page-detail" title="详情" onBackPress={() => backs.update((n) => n + 1)}>
                <View style={{ padding: 8, gap: 8 }}>
                  <Button testID="nav-push-guard" label="打开拦截返回" onPress={() => nav.push("拦截")} />
                </View>
              </NavPage>
            ) : route === "拦截" ? (
              <NavPage
                testID="nav-page-guard"
                title="拦截"
                popOnBack={false}
                onBackPress={() => backs.update((n) => n + 1)}
              >
                <View style={{ padding: 8, gap: 8 }}>
                  <Button testID="nav-pop-manual" label="手动返回" onPress={() => nav.pop()} />
                </View>
              </NavPage>
            ) : (
              <NavPage
                testID="nav-page-custom"
                header={(page) => (
                  <View style={{ flexDirection: "row", alignItems: "center", gap: 8, padding: 8 }}>
                    <Button label="自定义返回" onPress={() => page.back()} />
                    <Text testID="nav-custom-depth">{`depth=${page.pages()}`}</Text>
                  </View>
                )}
              >
                <View style={{ padding: 8 }}>
                  <Text style={{ fontSize: typeScale.sm }}>自定义页头内容</Text>
                </View>
              </NavPage>
            )
          }
        </NavStack>
      </View>
      <Text testID="nav-on-change" style={{ fontSize: typeScale.sm }}>{`onChange=${routes()}`}</Text>
      <PageHeader title="独立页头" above={() => false} testID="standalone-header" />
    </View>
  );
}

mount(Harness);
