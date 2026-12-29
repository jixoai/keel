// Shared state faces for the settings Weights (issue #717, change
// keel-ui-composition). Every face is assembled from kit atoms only (Card,
// Skeleton, Empty, Alert, Button, Badge) and reads product copy from the
// existing locale catalog; no raw colours, sizes, or ad-hoc signals live here.
import type { JSX } from "nsh";
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  Empty,
  Skeleton,
  color,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
  corners,
} from "../../ui/kit";
import type { IconName } from "../../ui/icons";

export function WeightRoot(props: { testID?: string; title: string; state: string; children?: JSX.Element }) {
  return (
    <View
      testID={props.testID ?? "weight-settings-root"}
      accessibilityLabel={`${props.title} ${props.state}`}
      style={{ position: "relative", flexDirection: "column", gap: space.lg, flex: 1, minWidth: 0, minHeight: 0 }}
    >
      {props.children}
    </View>
  );
}

export function LoadingFace(props: { testID?: string; text: string; lines?: number }) {
  return (
    <Card testID={props.testID}>
      <CardContent>
        <Skeleton lines={props.lines ?? 3} accessibilityLabel={props.text} />
      </CardContent>
    </Card>
  );
}

export function PermissionFace(props: {
  testID?: string;
  title: string;
  description: string;
  accessibleLabel?: string;
  action?: JSX.Element;
}) {
  return (
    <Card testID={props.testID}>
      <CardContent>
        <Empty
          accessibilityLabel={props.accessibleLabel ?? props.title}
          icon="lock"
          title={props.title}
          description={props.description}
          action={props.action ?? null}
        />
      </CardContent>
    </Card>
  );
}

export function EmptyFace(props: {
  testID?: string;
  icon?: IconName;
  title: string;
  description: string;
  action?: JSX.Element;
}) {
  return (
    <Card testID={props.testID}>
      <CardContent>
        <Empty
          accessibilityLabel={props.title}
          icon={props.icon ?? "inbox"}
          title={props.title}
          description={props.description}
          action={props.action ?? null}
        />
      </CardContent>
    </Card>
  );
}

export function ErrorFace(props: {
  testID?: string;
  text: string;
  title?: string;
  onRetry?: () => void;
  retryLabel?: string;
}) {
  return (
    <Card testID={props.testID}>
      <CardContent>
        <Alert
          variant="destructive"
          title={props.title ?? t("settings.common.loadFailed")}
          description={props.text}
          action={
            props.onRetry ? (
              <Button
                variant="outline"
                size="sm"
                label={props.retryLabel ?? t("common.retry")}
                onPress={props.onRetry}
                testID={props.testID ? `${props.testID}-retry` : undefined}
              />
            ) : undefined
          }
        />
      </CardContent>
    </Card>
  );
}

export function WarningFace(props: {
  testID?: string;
  title: string;
  description: string;
  action?: JSX.Element;
}) {
  return (
    <Card testID={props.testID}>
      <CardContent>
        <Alert
          variant="warning"
          title={props.title}
          description={props.description}
          action={props.action}
        />
      </CardContent>
    </Card>
  );
}

export function NoticeCard(props: { testID?: string; title: string; description: string; tone?: "warning" | "destructive" | "info" | "success" }) {
  return (
    <Card testID={props.testID}>
      <CardContent>
        <Alert variant={props.tone ?? "info"} title={props.title} description={props.description} />
      </CardContent>
    </Card>
  );
}

export function StateHeader(props: { title: string; description?: string; badge?: string; badgeVariant?: "default" | "secondary" | "outline" | "destructive" | "success" | "warning" | "info" }) {
  return (
    <CardHeader
      title={props.title}
      description={props.description}
      action={props.badge ? <Badge variant={props.badgeVariant ?? "secondary"} label={props.badge} /> : undefined}
    />
  );
}

/** A compact fact line: label over value, the same density the settings cards
 * use for read-only facts. */
export function FactRow(props: { label: string; value?: string; children?: JSX.Element }) {
  return (
    <View style={{ gap: space.xxs }}>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{props.label}</Text>
      {props.value !== undefined ? (
        <Text style={{ fontSize: typeScale.sm, color: color.foreground, userSelect: "text" }}>{props.value}</Text>
      ) : (
        props.children
      )}
    </View>
  );
}

/** A bordered note block (the same quiet box the settings sections use for
 * inline messages). */
export function InlineNote(props: { testID?: string; children?: JSX.Element }) {
  return (
    <View
      testID={props.testID}
      style={{
        gap: space.xs,
        padding: space.md,
        borderRadius: radius.lg,
        ...corners(),
        borderWidth: 1,
        borderColor: color.border,
        backgroundColor: color.muted,
      }}
    >
      {props.children}
    </View>
  );
}

/** A non-paint state marker for tests/preview: out of flow (absolute,
 * transparent) so wrapping a production surface adds no layout band, while
 * the layout tree keeps the node for state assertions. */
export function StateMarker(props: { testID: string; state: string }) {
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.state}
      style={{ position: "absolute", top: 0, left: 0, width: space.xl, height: space.xl, opacity: 0 }}
    />
  );
}

export const bodyTextStyle = () => ({
  fontSize: typeScale.sm,
  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
  color: color.foreground,
});

export const headingTextStyle = () => ({
  fontSize: typeScale.base,
  fontWeight: weight.semibold,
  color: color.foreground,
});
