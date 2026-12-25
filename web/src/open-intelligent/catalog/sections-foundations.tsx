import { signal, Text, View } from "nsh";
import { Badge, Button, ButtonGroup, Card, CardContent, CardFooter, CardHeader, Empty, IconButton, Kbd, Separator, Skeleton, Spinner, Avatar, Progress, Meter, Tooltip, Popover, Toast, ToastStack } from "../ui";
import { Icon } from "../ui/icons";
import { alpha, color, font, radius, space, typeScale, weight } from "../ui/tokens";
import { DemoCard, SectionHeader, StateRow } from "./shell";

export function FoundationsSection() {
  const pressed = signal(0);
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Foundations"
        badge="ported"
        description="The solid-glass faces every port composes: actions, status, surfaces and the loading/empty vocabulary. Hover states are real pointer states; the screenshots capture one hovered control per section."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard title="Button" badge="ported" wide description="solid · secondary · outline · ghost · destructive · link, 24/28/32/34 px, loading and disabled.">
          <StateRow label="Variants">
            <Button label="Solid" onPress={() => pressed.update((n) => n + 1)} />
            <Button variant="secondary" label="Secondary" />
            <Button variant="outline" label="Outline" />
            <Button variant="ghost" label="Ghost" />
            <Button variant="destructive" label="Delete" />
            <Button variant="link" label="Link" />
          </StateRow>
          <StateRow label="Sizes">
            <Button size="sm" label="Small" />
            <Button label="Default" />
            <Button size="lg" label="Large" />
            <Button size="icon" icon="plus" accessibilityLabel="Add" />
          </StateRow>
          <StateRow label="States">
            <Button loading label="Saving" />
            <Button disabled label="Disabled" />
            <Button variant="outline" disabled label="Disabled outline" />
            <Button invalid label="Invalid" />
            <Button icon="download" label="Download" />
            <Button iconTrailing="chevron-down" label="Menu" />
          </StateRow>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Pressed {pressed()} times</Text>
            <Separator />
            <ButtonGroup>
              <IconButton icon="bold" label="Bold" />
              <IconButton icon="italic" label="Italic" />
              <IconButton icon="underline" label="Underline" />
            </ButtonGroup>
          </View>
        </DemoCard>

        <DemoCard title="Badge" badge="ported" description="Status tokens carry an icon and a word; color is never the only channel.">
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
            <Badge label="Default" />
            <Badge variant="secondary" label="Secondary" />
            <Badge variant="outline" label="Outline" />
            <Badge variant="success" icon="check" label="Healthy" />
            <Badge variant="warning" icon="alert-circle" label="Degraded" />
            <Badge variant="info" icon="info" label="Syncing" />
            <Badge variant="danger" icon="alert-circle" label="Failed" />
            <Badge variant="ghost" label="Ghost" />
          </View>
          <StateRow label="In context">
            <Badge variant="success" icon="check-circle" label="Deployed" />
            <Badge variant="secondary" icon="clock" label="Queued" />
            <Badge variant="danger" icon="x" label="Rejected" />
          </StateRow>
        </DemoCard>

        <DemoCard title="Avatar" badge="ported" description="Image with initials fallback and a presence dot.">
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.lg }}>
            <Avatar name="Ada Lovelace" size={44} status="online" />
            <Avatar name="Grace Hopper" size={36} status="busy" />
            <Avatar name="Alan Turing" size={32} status="away" />
            <Avatar name="Hollis Grant" size={28} />
            <View style={{ flexDirection: "column", gap: 2 }}>
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>Ada Lovelace</Text>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>Design engineer</Text>
            </View>
          </View>
          <StateRow label="Fallback">
            <Avatar name="Inès Moreau" size={32} />
            <Avatar name="山田 太郎" size={32} />
            <Avatar size={32} fallback={<Icon name="user" size={14} tint={color.mutedForeground} />} />
          </StateRow>
        </DemoCard>

        <DemoCard title="Loading & empty" badge="ported" description="Spinner, skeleton and the empty state share one glass vocabulary.">
          <StateRow label="Loading">
            <Spinner size={16} />
            <Spinner size={20} tint={color.brand} />
            <Button loading label="Working" />
          </StateRow>
          <StateRow label="Skeleton">
            <View style={{ flex: 1, gap: 6 }}>
              <Skeleton width="70%" height={10} />
              <Skeleton width="92%" height={10} />
              <Skeleton width="55%" height={10} />
            </View>
          </StateRow>
          <View style={{ padding: space.md, borderRadius: radius.md, backgroundColor: color.hoverFaint }}>
            <Empty title="No runs yet" description="Connect a repository or start a manual run to see activity here." action={<Button size="sm" icon="plus" label="New run" />} />
          </View>
        </DemoCard>

        <DemoCard title="Surfaces & type" badge="ported" description="Card, surface, separator, Kbd and the type ladder.">
          <Card size="sm">
            <CardHeader title="Deployment" description="Production · 2 minutes ago" action={<Badge variant="success" label="Live" icon="check" />} />
            <CardContent>
              <Text style={{ fontSize: typeScale["3xl"], fontWeight: weight.semibold, color: color.foreground, fontVariant: "tabular-nums" }}>1,284</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>requests / minute</Text>
            </CardContent>
            <CardFooter>
              <Button size="sm" variant="outline" label="Inspect" />
              <Button size="sm" label="Open" />
            </CardFooter>
          </Card>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Kbd>⌘</Kbd><Kbd>⇧</Kbd><Kbd>P</Kbd>
            <Separator orientation="vertical" style={{ height: 16 }} />
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, fontFamily: font.mono }}>src/ui/button.tsx</Text>
          </View>
        </DemoCard>

        <DemoCard title="Progress & meter" badge="ported" description="Determinate, indeterminate, tonal meters, and the success/danger states.">
          <Progress label="Uploading assets" value={64} showValue />
          <Progress label="Connecting" indeterminate />
          <Progress label="Migration" value={100} tone="success" showValue />
          <Meter label="Storage" value={72} max={100} low={60} high={85} />
        </DemoCard>

        <DemoCard title="Tooltip & popover" badge="ported" description="Pointer and keyboard anchored; Esc closes; glass surface.">
          <StateRow label="Tooltip">
            <Tooltip content="Copy the share link" shortcut="⌘C">
              <Button variant="outline" icon="copy" label="Hover me" />
            </Tooltip>
            <Tooltip content="Keyboard focus shows it too" placement="bottom">
              <IconButton icon="info" label="Info" variant="outline" />
            </Tooltip>
          </StateRow>
          <StateRow label="Popover">
            <Popover
              trigger={<Button variant="outline" icon="settings" label="Open popover" />}
              title="Share this document"
              description="Anyone with the link can view it."
              footer={<Button size="sm" label="Done" />}
            >
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                <View style={{ flex: 1, height: 30, borderRadius: radius.sm, backgroundColor: color.field, borderWidth: 1, borderColor: color.fieldEdge, justifyContent: "center", paddingHorizontal: space.sm }}>
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>nsh.dev/s/8f2a</Text>
                </View>
                <IconButton icon="copy" label="Copy link" variant="outline" size="sm" />
              </View>
            </Popover>
          </StateRow>
        </DemoCard>

        <DemoCard title="Toast" badge="ported" description="Tone, icon, description and dismiss. The demo stacks them statically." wide>
          <ToastStack>
            <Toast title="Deployment finished" description="release-0.1.0 is live on production." tone="success" />
            <Toast title="Connection degraded" description="Retrying in 8 seconds; cached data stays visible." tone="warning" />
            <Toast title="Upload failed" description="The file exceeds the 25 MB limit." tone="danger" action={<Button size="sm" variant="ghost" label="Retry" />} />
          </ToastStack>
        </DemoCard>
      </View>
    </View>
  );
}
