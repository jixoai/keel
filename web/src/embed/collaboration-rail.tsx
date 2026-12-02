// The collaboration rail — change keel-embeddable-chat-view.
//
// Full collaboration is the main bot conversation (left) plus this rail: the
// captain session's member task cards and its subagent records. It is a
// read-only projection; selecting a row only emits `onNavigate` (the host may
// ignore it). No task state is written here.
import { effect, Text, View } from "nsh";
import { store } from "../data/store";
import { cardTone } from "../data/tasks";
import type { TeamTaskView } from "../data/contract";
import type { SubagentView } from "../data/bots-wire";
import { Badge, ScrollArea, Skeleton, color, space, typeScale, weight, type BadgeVariant } from "../ui/kit";
import { Icon } from "../ui/icons";
import { chatViewNavigate } from "./runtime";
import {
  collaborationAccess,
  subagentDepthLabel,
  subagentStatusLabel,
  teamTaskOriginLabel,
  teamTaskStatusLabel,
} from "./collaboration";

const SUBAGENT_TONE: Record<string, BadgeVariant> = {
  running: "info",
  active: "info",
  in_progress: "info",
  completed: "success",
  done: "success",
  succeeded: "success",
  failed: "destructive",
  error: "destructive",
  cancelled: "secondary",
  canceled: "secondary",
  stopped: "secondary",
  pending: "outline",
  queued: "outline",
};

const subagentTone = (status: string): BadgeVariant => SUBAGENT_TONE[status.toLowerCase()] ?? "outline";

function SectionTitle(props: { title: string; count: number }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
      <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
        {props.title}
      </Text>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{props.count}</Text>
    </View>
  );
}

function TaskRow(props: { task: TeamTaskView }) {
  const task = () => props.task;
  return (
    <View
      testID={`chat-collab-task-${task().taskId}`}
      role="button"
      focusable
      onPress={() =>
        chatViewNavigate({ kind: "session", sessionId: task().sessionId, taskId: task().taskId })
      }
      accessibilityLabel={`打开成员任务 ${task().title}`}
      hoverStyle={{ backgroundColor: color.hover }}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.sm,
        padding: space.sm,
        borderRadius: 8,
        borderWidth: 1,
        borderColor: color.border,
        backgroundColor: color.card,
      }}
    >
      <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
        <Text
          style={{
            fontSize: typeScale.sm,
            color: color.foreground,
            numberOfLines: 1,
            textOverflow: "ellipsis",
          }}
        >
          {task().title}
        </Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1 }}>
          {[teamTaskOriginLabel(task()), teamTaskStatusLabel(task())].filter(Boolean).join(" · ")}
        </Text>
      </View>
      <Badge variant={cardTone(task().status)} label={teamTaskStatusLabel(task())} />
      <Icon name="external" size={11} tint={color.mutedForeground} />
    </View>
  );
}

function SubagentRow(props: { record: SubagentView }) {
  const record = () => props.record;
  const depth = () => subagentDepthLabel(record());
  return (
    <View
      testID={`chat-collab-subagent-${record().sessionId}`}
      role="button"
      focusable
      onPress={() => chatViewNavigate({ kind: "session", sessionId: record().sessionId })}
      accessibilityLabel={`打开子代理 ${record().task || record().agent || record().sessionId}`}
      hoverStyle={{ backgroundColor: color.hover }}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.sm,
        padding: space.sm,
        borderRadius: 8,
        borderWidth: 1,
        borderColor: color.border,
        backgroundColor: color.card,
      }}
    >
      <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
        <Text
          style={{
            fontSize: typeScale.sm,
            color: color.foreground,
            numberOfLines: 1,
            textOverflow: "ellipsis",
          }}
        >
          {record().task || record().agent || "子会话"}
        </Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1 }}>
          {[record().agent, depth(), subagentStatusLabel(record().status)].filter(Boolean).join(" · ")}
        </Text>
      </View>
      <Badge variant={subagentTone(record().status)} label={subagentStatusLabel(record().status)} />
      <Icon name="external" size={11} tint={color.mutedForeground} />
    </View>
  );
}

export function CollaborationRail(props: {
  team: boolean;
  subagents: boolean;
  /** The host's compact density (the rail keeps its 240px floor). */
  compact?: boolean;
}) {
  effect(() => {
    const id = store.activeId();
    if (!id) return;
    collaborationAccess.ensure(id, props.team, props.subagents);
  });
  const phase = () => collaborationAccess.phase();
  const tasks = () => collaborationAccess.tasks();
  const records = () => collaborationAccess.subagents();
  const failure = () => collaborationAccess.error();
  const activeSession = () => store.activeId();
  const counts = () =>
    `${props.team ? `${tasks().length} 成员` : ""}${props.team && props.subagents ? " · " : ""}${
      props.subagents ? `${records().length} 子代理` : ""
    }`;
  return (
    <View
      testID="chat-view-collaboration"
      accessibilityLabel="协作"
      style={{
        width: props.compact ? 240 : 288,
        flexShrink: 0,
        minHeight: 0,
        flexDirection: "column",
        borderLeftWidth: 1,
        borderLeftColor: color.border,
        backgroundColor: color.sidebar,
      }}
    >
      <View
        style={{
          flexShrink: 0,
          gap: space.xxs,
          paddingHorizontal: space.lg,
          paddingVertical: space.md,
          borderBottomWidth: 1,
          borderBottomColor: color.border,
        }}
      >
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
          协作
        </Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1 }}>
          {counts() || "主 Bot 对话在左侧"}
        </Text>
      </View>
      <ScrollArea
        style={{ flex: 1, minHeight: 0 }}
        contentStyle={{ flexDirection: "column", padding: space.md, gap: space.lg }}
        accessibilityLabel="协作记录"
      >
        <If when={phase() === "loading"}>
          <Skeleton lines={5} accessibilityLabel="正在读取协作记录" />
        </If>
        <If when={phase() === "unsupported"}>
          <Text testID="chat-collab-unsupported" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            这个部署没有接通协作读数。
          </Text>
        </If>
        <If when={!!failure() && tasks().length === 0 && records().length === 0}>
          <View style={{ gap: space.sm }}>
            <Text style={{ fontSize: typeScale.sm, color: color.danger }}>{failure()}</Text>
            <View
              testID="chat-collab-retry"
              role="button"
              focusable
              onPress={() => {
                const id = activeSession();
                if (id) collaborationAccess.retry(id, props.team, props.subagents);
              }}
              accessibilityLabel="重试协作读取"
              style={{
                alignSelf: "flex-start",
                paddingHorizontal: space.md,
                paddingVertical: space.xs,
                borderRadius: 8,
                borderWidth: 1,
                borderColor: color.border,
              }}
            >
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>重试</Text>
            </View>
          </View>
        </If>
        <If when={!!failure() && (tasks().length > 0 || records().length > 0)}>
          <Text style={{ fontSize: typeScale.xs, color: color.warning }}>部分协作记录没有读到：{failure()}</Text>
        </If>
        <If when={props.team && phase() === "ready"}>
          <View style={{ gap: space.sm }}>
            <SectionTitle title="团队 · 成员任务" count={tasks().length} />
            <If when={tasks().length === 0} else={
              <View style={{ flexDirection: "column", gap: space.sm }}>
                <Each of={tasks()} key={(task) => task.taskId}>
                  {(task) => <TaskRow task={task()} />}
                </Each>
              </View>
            }>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>还没有成员任务卡。</Text>
            </If>
          </View>
        </If>
        <If when={props.subagents && phase() === "ready"}>
          <View style={{ gap: space.sm }}>
            <SectionTitle title="子代理" count={records().length} />
            <If when={records().length === 0} else={
              <View style={{ flexDirection: "column", gap: space.sm }}>
                <Each of={records()} key={(record) => record.sessionId}>
                  {(record) => <SubagentRow record={record()} />}
                </Each>
              </View>
            }>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>没有子代理记录。</Text>
            </If>
          </View>
        </If>
      </ScrollArea>
    </View>
  );
}
