// The example Weight component: a StatusCard assembled only from kit atoms
// (Card, Badge, Button, Spinner, Alert) and driven by its pure machine through
// `createWeightController`. It holds no local `signal` and no ad-hoc state
// flags: every rendered look reads `controller.state()`, every press/result
// dispatches an event, and effects leave through the injected `port`.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  Spinner,
  color,
  space,
  typeScale,
  type BadgeVariant,
} from "../../ui/kit";
import type { WeightPort } from "../types";
import { createWeightController, type WeightController } from "../runtime";
import { machine, type StatusCardEvent, type StatusCardState } from "./status-card.machine";

const labelOf = (state: StatusCardState): string => {
  switch (state) {
    case "ready":
      return t("weight.example.ready");
    case "disabled":
      return t("weight.example.disabled");
    case "submitting":
      return t("weight.example.submitting");
    case "confirmed":
      return t("weight.example.confirmed");
    case "failed":
      return t("weight.example.failed");
  }
};

const toneOf = (state: StatusCardState): BadgeVariant => {
  switch (state) {
    case "failed":
      return "destructive";
    case "confirmed":
      return "success";
    case "submitting":
      return "info";
    case "disabled":
      return "secondary";
    case "ready":
      return "default";
  }
};

export function StatusCard(props: {
  title: string;
  detail?: string;
  /** The injected effect seam. Production passes the domain's port; tests and
   * the preview host pass a recording port. */
  port?: WeightPort;
  /** Optional externally driven controller (the preview host / tests drive
   * accepted events to reach one machine state); omitted in production. */
  controller?: WeightController<StatusCardState, StatusCardEvent>;
}) {
  const controller = props.controller ?? createWeightController<StatusCardState, StatusCardEvent>(machine, props.port);
  const state = () => controller.state();
  const label = () => labelOf(state());
  const tone = () => toneOf(state());
  const dispatch = (event: StatusCardEvent) => {
    controller.dispatch(event);
  };

  return (
    <Card testID="weight-example-status-card">
      <CardHeader
        title={props.title}
        description={props.detail}
        action={<Badge variant={tone()} label={label()} testID="weight-example-status-card-badge" />}
      />
      <CardContent>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <If when={state() === "submitting"}>
            <Spinner size="sm" accessibilityLabel={label()} />
          </If>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{label()}</Text>
        </View>
        <If when={state() === "failed"}>
          <Alert
            variant="destructive"
            title={t("weight.example.failed")}
            description={t("weight.example.errorDetail")}
            testID="weight-example-status-card-error"
          />
        </If>
      </CardContent>
      <CardFooter>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <If when={state() === "ready" || state() === "failed"}>
            <Button
              size="sm"
              label={state() === "failed" ? t("weight.example.retry") : t("weight.example.submit")}
              onPress={() => dispatch({ type: "submit" })}
              testID="weight-example-status-card-submit"
            />
          </If>
          <If when={state() === "confirmed" || state() === "failed"}>
            <Button
              size="sm"
              variant="ghost"
              label={t("weight.example.reset")}
              onPress={() => dispatch({ type: "reset" })}
              testID="weight-example-status-card-reset"
            />
          </If>
          <If when={state() === "ready"}>
            <Button
              size="sm"
              variant="ghost"
              label={t("weight.example.disable")}
              onPress={() => dispatch({ type: "disable" })}
              testID="weight-example-status-card-disable"
            />
          </If>
          <If when={state() === "disabled"}>
            <Button
              size="sm"
              label={t("weight.example.enable")}
              onPress={() => dispatch({ type: "enable" })}
              testID="weight-example-status-card-enable"
            />
          </If>
        </View>
      </CardFooter>
    </Card>
  );
}
