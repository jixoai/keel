// The layout-primitive and state-vocabulary section. Upstream's demo sections
// cover the controls; this one covers the 15 layout helpers and makes the
// catalog's five faces (loading / empty / error / permission / success)
// inspectable in one place.
import { signal, Text, View } from "nsh";
import demoShot from "../../../assets/demo-shot.png";
import {
  Badge,
  BodyText,
  Box,
  Button,
  Divider,
  Empty,
  Grid,
  GridItem,
  Icon,
  Inset,
  Link,
  List,
  ListItem,
  MediaImage,
  Row,
  Skeleton,
  Spacer,
  Spinner,
  Surface,
  Tabs,
  Title,
} from "../ui";
import { alpha, color, radius, space, typeScale, weight } from "../ui/tokens";
import { glassStateFill } from "../ui/styles";
import { DemoCard, SectionHeader } from "./shell";

type StateFace = "loading" | "empty" | "error" | "permission" | "success";

const FACES: { value: StateFace; label: string }[] = [
  { value: "loading", label: "加载" },
  { value: "empty", label: "空" },
  { value: "error", label: "错" },
  { value: "permission", label: "权限不足" },
  { value: "success", label: "成功" },
];

export function LayoutSection() {
  const face = signal<StateFace>("success");
  const retries = signal(0);

  const stateFace = () => {
    switch (face()) {
      case "loading":
        return (
          <View style={{ flexDirection: "column", gap: space.md }} accessibilityLabel="加载态">
            <Row gap={space.sm}>
              <Spinner size={16} tint={color.mutedForeground} />
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>正在读取组件清单…</Text>
            </Row>
            <Skeleton width="62%" height={12} />
            <Skeleton width="48%" height={10} />
            <Skeleton width="54%" height={10} />
          </View>
        );
      case "empty":
        return (
          <View accessibilityLabel="空态">
            <Empty
              icon="inbox"
              title="没有匹配的组件"
              description="换一个关键词，或清除筛选后回到全部分区。"
            />
          </View>
        );
      case "error":
        return (
          <View
            accessibilityLabel="错误态"
            style={{
              flexDirection: "column",
              gap: space.sm,
              padding: space.lg,
              borderRadius: radius.lg,
              borderWidth: 1,
              borderColor: alpha(color.danger, 0.35),
              backgroundColor: color.dangerTint,
            }}
          >
            <Row gap={space.sm}>
              <Icon name="alert-circle" size={16} tint={color.danger} />
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                组件目录读取失败
              </Text>
            </Row>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              连接超时。目录本身仍在本地；这是失败面的样子，重试是真实动作。
            </Text>
            <Row gap={space.sm}>
              <Button
                size="sm"
                variant="outline"
                icon="refresh"
                label="重试"
                onPress={() => retries.update((value) => value + 1)}
              />
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>已重试 {retries()} 次</Text>
            </Row>
          </View>
        );
      case "permission":
        return (
          <View
            accessibilityLabel="权限不足态"
            style={{
              flexDirection: "column",
              gap: space.sm,
              padding: space.lg,
              borderRadius: radius.lg,
              borderWidth: 1,
              borderColor: alpha(color.warning, 0.35),
              backgroundColor: color.warningTint,
            }}
          >
            <Row gap={space.sm}>
              <Icon name="lock" size={16} tint={color.warning} />
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                没有权限读取插件清单
              </Text>
            </Row>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              需要 plugin.read。组件库本身在内置路由里只读可用；服务端清单不显示。
            </Text>
            <Row gap={space.sm}>
              <Button size="sm" variant="outline" icon="lock" label="需要 plugin.read" disabled />
            </Row>
          </View>
        );
      default:
        return (
          <View
            accessibilityLabel="成功态"
            style={{
              flexDirection: "column",
              gap: space.sm,
              padding: space.lg,
              borderRadius: radius.lg,
              borderWidth: 1,
              borderColor: alpha(color.success, 0.35),
              backgroundColor: color.successTint,
            }}
          >
            <Row gap={space.sm}>
              <Icon name="check-circle" size={16} tint={color.success} />
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                组件库已就绪
              </Text>
            </Row>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              52 个条目已移植，3 个 blocked 有明确原因与替代；默认启用，无需安装。
            </Text>
            <Row gap={space.sm}>
              <Badge variant="success" icon="check" label="52 ported" />
              <Badge variant="warning" icon="alert-circle" label="3 blocked" />
            </Row>
          </View>
        );
    }
  };

  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <SectionHeader
        title="Layout & states"
        badge="14 primitives · 5 states"
        description="The layout vocabulary the source markup composes with, and the five faces every catalog surface must answer: loading, empty, error, permission denied and success."
      />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.lg, alignItems: "flex-start" }}>
        <DemoCard
          title="Layout primitives"
          badge="ported"
          wide
          description="Box, Row, Grid/GridItem, Title, BodyText, Icon, Divider, Spacer, Link, List/ListItem, MediaImage, Surface and Inset. Every value is a token."
        >
          <Title level={3}>Deployment plan</Title>
          <BodyText muted>Production · main · three replicas across two regions.</BodyText>
          <Row gap={space.sm} wrap>
            <Button size="sm" label="Deploy" icon="upload" />
            <Button size="sm" variant="outline" label="Dry run" />
            <Badge variant="success" icon="check" label="Healthy" />
            <Badge variant="secondary" label="v0.9.2" />
          </Row>
          <Divider />
          <Grid>
            <GridItem>
              <Surface>
                <Row gap={space.sm}>
                  <Icon name="server" size={14} tint={color.brand} />
                  <BodyText size="sm">api-gateway</BodyText>
                  <Spacer />
                  <Text style={{ fontSize: typeScale.xs, color: color.success }}>ready</Text>
                </Row>
              </Surface>
            </GridItem>
            <GridItem>
              <Surface>
                <Row gap={space.sm}>
                  <Icon name="database" size={14} tint={color.chart2} />
                  <BodyText size="sm">postgres</BodyText>
                  <Spacer />
                  <Text style={{ fontSize: typeScale.xs, color: color.warning }}>degraded</Text>
                </Row>
              </Surface>
            </GridItem>
          </Grid>
          <Inset>
            <List>
              <ListItem icon="git-branch">release/0.9.2</ListItem>
              <ListItem icon="clock">Deployed 12 minutes ago</ListItem>
              <ListItem icon="shield">Owner-approved rollout</ListItem>
            </List>
          </Inset>
          <Row gap={space.md} wrap>
            <Link icon="external-link">Release notes</Link>
            <Link icon="book">Runbook</Link>
          </Row>
          <MediaImage src={demoShot} height={148} radius={radius.lg} />
          <Box gap={space.xs} padding={space.sm} style={{ borderRadius: radius.md, ...glassStateFill() }}>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              Box adds a column gap and padding; Inset is the glass well.
            </Text>
          </Box>
        </DemoCard>

        <DemoCard
          title="The five faces"
          badge="states"
          wide
          description="One switch, five real faces. The same vocabulary covers the catalog page and each key component's meaningful states."
        >
          <Tabs tabs={FACES} value={face()} onChange={(value) => face.set(value as StateFace)} label="状态示例" />
          {stateFace()}
        </DemoCard>
      </View>
    </View>
  );
}
