// shadcn-nsh v0.20.0 Apple Theme catalog (preview-only). Every specimen below
// is the real shadcn-nsh component, themed by packages/theme/themes/apple.
// Slider is intentionally absent: shadcn-nsh v0.20.0's packages/ui/slider.tsx
// does not type-check under NSH 0.10 (TS2740 SliderRef vs ViewRef), so the
// coverage table lists it as UNCOVERED instead of hand-writing an imitation.
import { Scroll, Text, UrlScheme, View, host, mount, setColorScheme, signal, windowSize, type JSX } from "nsh";
import { Button } from "shadcn-nsh/button";
import { Toggle, ToggleGroup } from "shadcn-nsh/toggle";
import { Toolbar, ToolbarGroup, ToolbarSeparator } from "shadcn-nsh/toolbar";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "shadcn-nsh/hover-card";
import { Carousel, CarouselContent, CarouselItem, CarouselNext, CarouselPrevious } from "shadcn-nsh/carousel";
import { Calendar } from "shadcn-nsh/calendar";
import { DatePicker, DatePickerContent, DatePickerTrigger } from "shadcn-nsh/date-picker";
import { NumberInput } from "shadcn-nsh/number-input";
import { OtpInput } from "shadcn-nsh/otp-input";
import { PasswordInput } from "shadcn-nsh/password-input";
import { Rating } from "shadcn-nsh/rating";
import { Tree } from "shadcn-nsh/tree";
import { FileInput, FileInputDropzone, FileInputList, FileInputTrigger } from "shadcn-nsh/file-input";
import { CodeBlock, CodeBlockActions, CodeBlockContent, CodeBlockCopyButton, CodeBlockHeader, CodeBlockTitle } from "shadcn-nsh/code-block";
import { Stat } from "shadcn-nsh/stat";
import { Status } from "shadcn-nsh/status";
import { Link } from "shadcn-nsh/link";
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemSeparator, ItemTitle } from "shadcn-nsh/item";
import { Listbox, ListboxItem, ListboxItemIndicator } from "shadcn-nsh/listbox";
import { Bubble, BubbleContent } from "shadcn-nsh/bubble";
import { Message, MessageAvatar, MessageContent } from "shadcn-nsh/message";
import { Attachment, AttachmentContent, AttachmentDescription, AttachmentTitle } from "shadcn-nsh/attachment";
import { colors, selectTheme } from "shadcn-nsh/theme";
import apple from "shadcn-nsh/themes/apple";

selectTheme(apple);

const parsed = new URL(UrlScheme.url() ?? "/", "http://local");
const initialScheme: "dark" | "light" = parsed.searchParams.get("theme") === "light" ? "light" : "dark";
const scheme = signal<"dark" | "light">(initialScheme);

const boldOn = signal(true);
const marks = signal<string[]>(["bold"]);
const marks2 = signal<string[]>(["bold"]);
const align = signal<string[]>(["left"]);
const count = signal(3);
const otp = signal("123456");
const rating = signal(4);
const calendarValue = signal<string | null>("2026-12-17");
const dateValue = signal<string | null>("2026-12-17");
const sortOrder = signal("recent");

const TREE_ITEMS = [
  { id: "src", label: "src", children: [{ id: "app", label: "App.tsx" }, { id: "kit", label: "kit.tsx" }] },
  { id: "readme", label: "README.md" },
];
const CODE_OUTPUT = `$ nsh package --target web\n✓ packaged ComponentsPreviewApple\n✓ 6.4 MB`;

const post = (name: string, data: unknown) => {
  if (host.available()) host.post(name, data as any);
};

function toggleScheme() {
  const next = scheme() === "dark" ? "light" : "dark";
  scheme.set(next);
  setColorScheme(next);
  post("preview.setTheme", { theme: next });
}

function ShellButton(props: { testID: string; label: string; onPress: () => void }) {
  return <Button testID={props.testID} size="sm" variant="secondary" onPress={props.onPress}>{props.label}</Button>;
}

function DemoCard(props: { testID: string; title: string; note: string; children: JSX.Element }) {
  const narrow = () => windowSize().width < 760;
  return <View testID={props.testID} style={{ width: narrow() ? "100%" : 552, padding: 16, gap: 10, borderRadius: 14, borderWidth: 1, borderColor: colors.border, backgroundColor: colors.card }}>
    <View style={{ gap: 2 }}>
      <Text style={{ fontSize: 15, fontWeight: 600, color: colors.foreground }}>{props.title}</Text>
      <Text style={{ fontSize: 12, color: colors.mutedForeground }}>{props.note}</Text>
    </View>
    <View style={{ gap: 10, alignItems: "flex-start" }}>{props.children}</View>
  </View>;
}

function AppleCatalog() {
  setColorScheme(scheme());
  const narrow = () => windowSize().width < 760;
  return <View testID="apple-catalog-root" style={{ flex: 1, backgroundColor: colors.background }}>
    <View style={{ paddingHorizontal: narrow() ? 16 : 24, paddingVertical: 14, gap: 8, borderBottomWidth: 1, borderColor: colors.border, backgroundColor: colors.card, flexDirection: "row", alignItems: "center", flexWrap: "wrap" }}>
      <View style={{ flex: 1, minWidth: 220, gap: 2 }}>
        <Text style={{ fontSize: 20, fontWeight: 700, color: colors.foreground }}>shadcn-nsh · Apple Theme</Text>
        <Text style={{ fontSize: 12, color: colors.mutedForeground }}>v0.20.0 pinned · 21 个真实组件 · Apple HIG / Liquid Glass · 预览专用</Text>
      </View>
      <Button testID="apple-theme-toggle" size="sm" variant="secondary" onPress={toggleScheme}>{scheme() === "dark" ? "主题 深色" : "主题 浅色"}</Button>
      <ShellButton testID="apple-return" label="返回画布" onPress={() => post("preview.exitApple", null)} />
    </View>
    <Scroll testID="apple-catalog-scroll" style={{ flex: 1 }} contentStyle={{ padding: narrow() ? 16 : 24, gap: 16 }}>
      <Text testID="apple-intro" style={{ fontSize: 13, color: colors.mutedForeground }}>本页用 shadcn-nsh v0.20.0 的 Apple Theme 真实组件展示 21 个此前缺失的 Keel kit 覆盖项；组件清单对比、状态与优先级见 #433。所有 demo 均可交互，主题切换在 Canvas 与 Apple Player 之间保持一致。</Text>

      <View testID="apple-grid" style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "flex-start", gap: 16 }}>
        <DemoCard testID="apple-card-toggle" title="Toggle / ToggleGroup" note="shadcn-nsh/toggle · pressed state + multi toggle group">
          <View style={{ flexDirection: "row", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            <Toggle pressed={boldOn()} onPressedChange={(pressed: boolean) => boldOn.set(pressed)}>Bold</Toggle>
            <ToggleGroup multiple value={marks()} onValueChange={(next: unknown) => marks.set(next as string[])}>
              <Toggle value="bold">B</Toggle>
              <Toggle value="italic">I</Toggle>
            </ToggleGroup>
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-number-input" title="NumberInput" note="shadcn-nsh/number-input · bounded stepper">
          <View style={{ width: "100%", gap: 10 }}>
            <NumberInput value={count()} onValueChange={(value: unknown) => count.set(Number(value))} min={0} max={10} />
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-toolbar" title="Toolbar" note="shadcn-nsh/toolbar · groups + separator + toggle groups">
          <Toolbar accessibilityLabel="Formatting">
            <ToolbarGroup accessibilityLabel="Marks">
              <ToggleGroup inset={false} multiple value={marks2()} onValueChange={(next: unknown) => marks2.set(next as string[])}>
                <Toggle value="bold">B</Toggle>
                <Toggle value="italic">I</Toggle>
              </ToggleGroup>
            </ToolbarGroup>
            <ToolbarSeparator />
            <ToolbarGroup accessibilityLabel="Alignment">
              <ToggleGroup inset={false} deselectable={false} value={align()} onValueChange={(next: unknown) => { const arr = next as string[]; if (arr[0]) align.set(arr); }}>
                <Toggle value="left">L</Toggle>
                <Toggle value="center">C</Toggle>
              </ToggleGroup>
            </ToolbarGroup>
            <ToolbarSeparator />
            <Button variant="ghost" size="sm">Undo</Button>
          </Toolbar>
        </DemoCard>

        <DemoCard testID="apple-card-hover-card" title="HoverCard" note="shadcn-nsh/hover-card · trigger + content">
          <HoverCard>
            <HoverCardTrigger>@ada</HoverCardTrigger>
            <HoverCardContent width={240}>Writes the first programs for the Analytical Engine.</HoverCardContent>
          </HoverCard>
        </DemoCard>

        <DemoCard testID="apple-card-carousel" title="Carousel" note="shadcn-nsh/carousel · snap + previous/next">
          <View style={{ width: "100%" }}>
            <Carousel accessibilityLabel="Photos">
              <CarouselContent style={{ height: 96 }}>
                <CarouselItem><View style={{ width: "100%", height: 96, alignItems: "center", justifyContent: "center", backgroundColor: colors.muted, borderRadius: 8 }}><Text style={{ color: colors.foreground }}>Harbor</Text></View></CarouselItem>
                <CarouselItem><View style={{ width: "100%", height: 96, alignItems: "center", justifyContent: "center", backgroundColor: colors.muted, borderRadius: 8 }}><Text style={{ color: colors.foreground }}>Dunes</Text></View></CarouselItem>
                <CarouselItem><View style={{ width: "100%", height: 96, alignItems: "center", justifyContent: "center", backgroundColor: colors.muted, borderRadius: 8 }}><Text style={{ color: colors.foreground }}>Glacier</Text></View></CarouselItem>
              </CarouselContent>
              <View style={{ flexDirection: "row", alignItems: "center", justifyContent: "center", gap: 8 }}>
                <CarouselPrevious diameter={28} />
                <CarouselNext diameter={28} />
              </View>
            </Carousel>
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-calendar" title="Calendar / DatePicker" note="shadcn-nsh/calendar · shadcn-nsh/date-picker">
          <View style={{ width: "100%", gap: 10 }}>
            <DatePicker value={dateValue()} onValueChange={(next: unknown) => dateValue.set(next as string | null)}>
              <DatePickerTrigger />
              <DatePickerContent />
            </DatePicker>
            <Calendar value={calendarValue()} onValueChange={(next: unknown) => calendarValue.set(next as string | null)} />
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-otp-password" title="OtpInput / PasswordInput" note="shadcn-nsh/otp-input · shadcn-nsh/password-input">
          <View style={{ width: "100%", gap: 10 }}>
            <OtpInput maxLength={6} value={otp()} onValueChange={(value: string) => otp.set(value)} style={{ flexDirection: "row", alignItems: "center", gap: 8 }} groupStyle={{ flexDirection: "row", gap: 8 }} />
            <PasswordInput defaultValue="hunter2" />
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-rating" title="Rating" note="shadcn-nsh/rating · tone + size">
          <View style={{ gap: 8, alignItems: "flex-start" }}>
            <Rating accessibilityLabel="Your rating" value={rating()} onValueChange={(next: unknown) => rating.set(Number(next))} />
            <Rating accessibilityLabel="Review" defaultValue={4} tone="warning" />
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-tree" title="Tree" note="shadcn-nsh/tree · nested items + defaultExpanded">
          <View style={{ width: "100%", maxWidth: 260, maxHeight: 180 }}>
            <Tree items={TREE_ITEMS} defaultExpanded={["src"]} />
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-file-input" title="FileInput" note="shadcn-nsh/file-input · trigger + dropzone + list">
          <View style={{ width: "100%" }}>
            <FileInput accept=".pdf,image/*" multiple>
              <FileInputTrigger />
              <FileInputDropzone />
              <FileInputList />
            </FileInput>
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-code-block" title="CodeBlock" note="shadcn-nsh/code-block · header + actions + copy">
          <View style={{ width: "100%" }}>
            <CodeBlock>
              <CodeBlockHeader>
                <CodeBlockTitle>Terminal</CodeBlockTitle>
                <CodeBlockActions><CodeBlockCopyButton value={CODE_OUTPUT} /></CodeBlockActions>
              </CodeBlockHeader>
              <CodeBlockContent>{CODE_OUTPUT}</CodeBlockContent>
            </CodeBlock>
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-stat-status" title="Stat / Status" note="shadcn-nsh/stat · shadcn-nsh/status">
          <View style={{ gap: 10, alignItems: "flex-start" }}>
            <View style={{ flexDirection: "row", gap: 16, flexWrap: "wrap" }}>
              <Stat label="Users" value="12.4k" />
              <Stat label="Latency" value="42 ms" tone="primary" />
              <Stat label="Errors" value="0.2%" tone="warning" />
            </View>
            <View style={{ flexDirection: "row", gap: 8, flexWrap: "wrap" }}>
              <Status label="Online" tone="success" />
              <Status label="Syncing" tone="primary" />
              <Status label="Degraded" tone="warning" />
            </View>
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-link-item" title="Link / Item" note="shadcn-nsh/link · shadcn-nsh/item group">
          <View style={{ width: "100%", gap: 10 }}>
            <View style={{ flexDirection: "row", gap: 12, flexWrap: "wrap" }}>
              <Link href="#docs">Native Shell</Link>
              <Link href="#docs" quiet>Documentation</Link>
            </View>
            <ItemGroup>
              <Item>
                <ItemContent>
                  <ItemTitle>New comment</ItemTitle>
                  <ItemDescription>Mira replied to your post in #design.</ItemDescription>
                </ItemContent>
                <ItemActions><Button size="sm" variant="ghost">Open</Button></ItemActions>
              </Item>
              <ItemSeparator />
              <Item size="sm">
                <ItemContent>
                  <ItemTitle>Deploy finished</ItemTitle>
                  <ItemDescription>Production · main</ItemDescription>
                </ItemContent>
                <ItemActions><Button size="sm" variant="ghost">Details</Button></ItemActions>
              </Item>
            </ItemGroup>
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-listbox" title="Listbox" note="shadcn-nsh/listbox · single selection + indicator">
          <View style={{ width: "100%" }}>
            <Listbox accessibilityLabel="Sort order" value={sortOrder()} onValueChange={(next: unknown) => { if (typeof next === "string") sortOrder.set(next); }}>
              <ListboxItem value="recent" textValue="Recent">
                <ItemContent>
                  <ItemTitle>Recent</ItemTitle>
                  <ItemDescription>Newest first</ItemDescription>
                </ItemContent>
                <ListboxItemIndicator />
              </ListboxItem>
              <ListboxItem value="unread" textValue="Unread">
                <ItemContent><ItemTitle>Unread</ItemTitle></ItemContent>
                <ListboxItemIndicator />
              </ListboxItem>
            </Listbox>
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-message-bubble" title="Message / Bubble" note="shadcn-nsh/message · shadcn-nsh/bubble">
          <View style={{ width: "100%", gap: 10 }}>
            <Message>
              <MessageAvatar name="Olivia" />
              <MessageContent><Bubble variant="muted"><BubbleContent>How can I help you today?</BubbleContent></Bubble></MessageContent>
            </Message>
            <Message align="end">
              <MessageAvatar name="Ada" />
              <MessageContent><Bubble variant="default"><BubbleContent>Deploying to prod real quick.</BubbleContent></Bubble></MessageContent>
            </Message>
          </View>
        </DemoCard>

        <DemoCard testID="apple-card-attachment" title="Attachment" note="shadcn-nsh/attachment · file row">
          <View style={{ width: "100%" }}>
            <Attachment state="done">
              <AttachmentContent>
                <AttachmentTitle>build.log</AttachmentTitle>
                <AttachmentDescription>124 KB · 2 min ago</AttachmentDescription>
              </AttachmentContent>
            </Attachment>
          </View>
        </DemoCard>
      </View>
      <Text testID="apple-slider-uncovered" style={{ fontSize: 12, color: colors.mutedForeground }}>Slider · UNCOVERED：shadcn-nsh v0.20.0 的 packages/ui/slider.tsx:152 在 nsh 0.10 下报 TS2740（SliderRef 缺 ViewRef 成员）；保持上游 pin，不手写仿制。</Text>
    </Scroll>
  </View>;
}

function App() {
  return <AppleCatalog />;
}
mount(App);
