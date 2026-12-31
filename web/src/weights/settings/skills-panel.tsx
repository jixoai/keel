// The settings page's「技能」section (change keel-harness-v2, W7 skills).
//
// One tenant-scoped library, three faces: this page, `keel skills`, and the
// agent's `skills manage` action. The page reads and writes the same registry
// through /v1/settings/skills*, so what an operator sees here is what the next
// run's `skills ls` answers.
//
// The states the section must draw (and does):
//   - loading: skeletons while the first read is in flight;
//   - empty: no skills yet, with the one next action (create one, or subscribe
//     a source and install from it);
//   - configured: one card per skill — name/description, trust, current and
//     pinned version, update availability, and the conflict code when the
//     registry cannot be trusted as-is (pinned, modified, source_missing,
//     name_mismatch, missing_active);
//   - busy: a write in flight disables the row's controls; the server's
//     refusal stays on screen, verbatim, with its stable code;
//   - unavailable: the 501 face ("the library is not wired"), the 403 face
//     (permission), and the network face share one readable error block with a
//     retry.
//
// Scripts are not run from here (or anywhere in the library): a resource named
// scripts/deploy.sh is bytes. The page says so once, and the actual execution
// path is the bash tool.
import { Scroll, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { SkillRecordView, SkillSourceView } from "../../data/contract";
import { store } from "../../data/store";
import {
  AlertDialog,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  Dialog,
  Empty,




  Field,
  FieldGroup,
  Input,
  Select,
  Segmented,
  Separator,
  Skeleton,
  Switch,
  Textarea,
  color,
  font,
  lineHeight,
  space,
  typeScale,
  weight,
  type SelectItem,
  radius,
  column,
  corners,} from "../../ui/kit";
import { isMobile, touchStyle } from "../shared/atoms";
import { createCell, createKeyed, createSelection, createToggle } from "./runtime";
import { machine as skillsPaneMachine, type SkillsPaneState } from "./skills-pane.machine";

// ---- form state (module-level, like the other settings sections) ----------

const newSkillName = createCell("");
const newSkillDescription = createCell("");
const newSkillBody = createCell("");
const installSkillName = createCell("");
const installSourceId = createCell("");
const installAllowUntrusted = createToggle(false);
const newSourceId = createCell("");
const newSourceURL = createCell("");
const newSourceTrust = createCell("trusted");
/** The remove questions: the open/closed face is the sheet machine's state,
 * the target name/id is the payload cell. */
const confirmRemoveSkill = createKeyed<string>();
const confirmRemoveSource = createKeyed<string>();
/** The section's two levels: what is installed, and how to add one. */
type SkillsPane = SkillsPaneState;
const skillsPane = createSelection<SkillsPane>(skillsPaneMachine);

const trustLabel = (trust: string | undefined): string => {
  switch (trust) {
    case "trusted":
      return "受信任";
    case "untrusted":
      return "未信任";
    case "local":
      return "本地";
    case "builtin":
      return t("settings.skills.trust.builtin");
    default:
      return "未知来源";
  }
};

const trustVariant = (trust: string | undefined): "success" | "warning" | "secondary" => {
  if (trust === "trusted") return "success";
  if (trust === "untrusted") return "warning";
  return "secondary";
};

/** The conflict is a sentence, not a code: the operator's next action is the
 * difference between "unpin" and "fix the source". */
const conflictText = (conflict: string | undefined): string => {
  switch (conflict) {
    case "pinned":
      return "已固定：源里有新版本，但不会自动更新";
    case "modified":
      return "当前副本与版本内容不一致（可能被手动改动）";
    case "source_missing":
      return "订阅源不可用，无法检查更新";
    case "name_mismatch":
      return "源里的技能改了名字，更新被拒绝";
    case "missing_active":
      return "当前副本缺失，内容仍可从不可变版本读取";
    default:
      return "";
  }
};

const shortHash = (hash: string | undefined): string => {
  if (!hash) return "-";
  return hash.length > 12 ? hash.slice(0, 12) : hash;
};

const trustItems = (): SelectItem[] => [
  { value: "trusted", title: "受信任：来源可信，安装后可直接更新" },
  { value: "untrusted", title: "未信任：每次安装/更新都需要显式确认" },
];

function LoadingRows() {
  return (
    <View style={{ gap: space.lg }}>
      <Skeleton lines={2} accessibilityLabel="正在读取技能" testID="settings-skills-loading" />
      <Skeleton lines={2} accessibilityLabel="正在读取订阅源" />
    </View>
  );
}

function ErrorBlock(props: { text: string; code?: string | null; onRetry: () => void }) {
  return (
    <View
      testID="settings-skills-error"
      accessibilityLabel="技能库读取失败"
      style={{
        gap: space.md,
        padding: space.lg,
        borderRadius: radius.lg, ...corners(),
        borderWidth: 1,
        borderColor: color.danger,
        backgroundColor: color.dangerTint,
      }}
    >
      <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
        技能库读取失败
      </Text>
      <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.foreground }}>
        {props.text}
      </Text>
      <If when={!!props.code}>
        <Badge variant="secondary" label={`code: ${props.code ?? ""}`} />
      </If>
      <View style={{ flexDirection: "row", gap: space.sm }}>
        <Button size="sm" variant="outline" icon="refresh" label="重试" onPress={props.onRetry} style={touchStyle()} />
      </View>
    </View>
  );
}

function SkillRow(props: { skill: SkillRecordView }) {
  const skill = () => props.skill;
  const pinned = () => !!skill().pinnedHash;
  const latest = () => (skill().versions ?? [])[0];
  return (
    <View
      testID={`skill-card-${skill().name}`}
      accessibilityLabel={`技能 ${skill().name}`}
      style={{
        gap: space.md,
        padding: space.lg,
        borderRadius: radius.lg, ...corners(),
        borderWidth: 1,
        borderColor: color.border,
        backgroundColor: color.card,
      }}
    >
      <View
        style={{
          flexDirection: isMobile() ? "column" : "row",
          alignItems: isMobile() ? "stretch" : "flex-start",
          gap: space.md,
        }}
      >
        <View style={{ flex: 1, minWidth: 0, gap: space.xs }}>
          <Text
            style={{
              fontSize: typeScale.base,
              fontWeight: weight.semibold,
              color: color.foreground,
              numberOfLines: 1,
              textOverflow: "ellipsis",
            }}
          >
            {skill().name}
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 2 }}>
            {skill().description || "（没有描述）"}
          </Text>
        </View>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>
          <Badge
            variant={trustVariant(skill().trust)}
            icon={skill().trust === "trusted" ? "check" : skill().trust === "untrusted" ? "alert" : "file"}
            label={trustLabel(skill().trust)}
          />
          <Badge variant="secondary" label={`当前 ${shortHash(skill().currentHash)}`} />
          <If when={pinned()}>
            <Badge variant="info" icon="key" label={`固定 ${shortHash(skill().pinnedHash)}`} />
          </If>
          <If when={!!skill().updateAvailable}>
            <Badge variant="warning" icon="arrow-up" label={`可更新 ${shortHash(skill().availableHash)}`} />
          </If>
          <If when={!!skill().conflict}>
            <Badge variant="destructive" icon="alert" label={conflictText(skill().conflict)} />
          </If>
        </View>
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {`${skill().versions?.length ?? 0} 个版本 · ${skill().fileCount ?? latest()?.files ?? 0} 个文件 · ${
            skill().bytes ?? latest()?.bytes ?? 0
          } 字节`}
        </Text>
        <View style={{ flex: 1 }} />
        <Button
          testID={`skill-view-${skill().name}`}
          size="sm"
          variant="ghost"
          icon="file"
          label="查看"
          accessibilityLabel={`查看技能 ${skill().name}`}
          onPress={() => void store.openSkillDetail(skill().name)}
          style={touchStyle()}
        />
        {/* 内置手册由二进制自带且只读：仅可查看；安装同名租户技能即可覆盖。 */}
        <If when={skill().trust !== "builtin"}>
          <Button
            testID={`skill-update-${skill().name}`}
            size="sm"
            variant="outline"
            icon="arrow-up"
            label="更新"
            accessibilityLabel={`更新技能 ${skill().name}`}
            loading={store.skillsBusy()}
            disabled={!skill().updateAvailable || store.skillsBusy()}
            onPress={() => void store.updateSkill(skill().name)}
            style={touchStyle()}
          />
        </If>
        <If when={skill().trust !== "builtin"}>
          <If
            when={pinned()}
            else={
              <Button
                testID={`skill-pin-${skill().name}`}
                size="sm"
                variant="outline"
                icon="key"
                label="固定当前版本"
                accessibilityLabel={`固定技能 ${skill().name} 的当前版本`}
                disabled={store.skillsBusy()}
                onPress={() => void store.pinSkill(skill().name)}
                style={touchStyle()}
              />
            }
          >
            <Button
              testID={`skill-unpin-${skill().name}`}
              size="sm"
              variant="outline"
              icon="x"
              label="解除固定"
              accessibilityLabel={`解除技能 ${skill().name} 的固定`}
              disabled={store.skillsBusy()}
              onPress={() => void store.unpinSkill(skill().name)}
              style={touchStyle()}
            />
          </If>
        </If>
        <If when={skill().trust !== "builtin"}>
          <Button
            testID={`skill-remove-${skill().name}`}
            size="sm"
            variant="destructive"
            icon="trash"
            label="移除"
            accessibilityLabel={`移除技能 ${skill().name}`}
            disabled={store.skillsBusy()}
            onPress={() => confirmRemoveSkill.set(skill().name)}
            style={touchStyle()}
          />
        </If>
      </View>
      <If when={(skill().diagnostics ?? []).length > 0}>
        <View style={{ gap: space.xxs }}>
          {(skill().diagnostics ?? []).map((line) => (
            <Text style={{ fontSize: typeScale.xs, color: color.warning }}>{line}</Text>
          ))}
        </View>
      </If>
    </View>
  );
}

function SourceRow(props: { source: SkillSourceView }) {
  const source = () => props.source;
  return (
    <View
      testID={`skill-source-${source().id}`}
      accessibilityLabel={`订阅源 ${source().id}`}
      style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.sm }}
    >
      <View style={{ flex: 1, gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
          {source().id}
        </Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1 }}>
          {`${source().kind} · ${source().url}`}
        </Text>
      </View>
      <Badge variant={trustVariant(source().trust)} label={trustLabel(source().trust)} />
      <Button
        testID={`skill-source-remove-${source().id}`}
        size="sm"
        variant="ghost"
        label="取消订阅"
        disabled={store.skillsBusy()}
        onPress={() => confirmRemoveSource.set(source().id)}
        style={touchStyle()}
      />
    </View>
  );
}

function DetailDialog() {
  const detail = () => store.skillsDetail();
  const open = () =>
    !!detail() || store.skillsDetailLoading() || !!store.skillsDetailError();
  return (
    <Dialog
      testID="skill-detail-dialog"
      open={open()}
      size="lg"
      title={detail()?.name ?? "技能详情"}
      description="SKILL.md 正文与资源清单。脚本不会在这里执行：需要运行时用 bash 工具，沙箱、作业与输出上限都由 bash 策略负责。"
      onOpenChange={(open) => {
        if (!open) store.closeSkillDetail();
      }}
      footer={
        <View style={{ flexDirection: "row", justifyContent: "flex-end" }}>
          <Button variant="ghost" label="关闭" onPress={() => store.closeSkillDetail()} style={touchStyle()} />
        </View>
      }
    >
      <View style={{ gap: space.lg }}>
        <If when={store.skillsDetailLoading()}>
          <Skeleton lines={4} accessibilityLabel="正在读取技能详情" testID="skill-detail-loading" />
        </If>
        <If when={!!store.skillsDetailError()}>
          <ErrorBlock
            text={store.skillsDetailError() ?? ""}
            onRetry={() => {
              const name = store.skillsDetailName();
              if (name) void store.openSkillDetail(name);
            }}
          />
        </If>
        <If when={!!detail()}>
          <View style={{ flexDirection: "row", gap: space.xs, flexWrap: "wrap" }}>
            <Badge variant={trustVariant(detail()?.trust)} label={trustLabel(detail()?.trust)} />
            <Badge variant="secondary" label={`当前 ${shortHash(detail()?.currentHash)}`} />
            <If when={!!detail()?.pinnedHash}>
              <Badge variant="info" label={`固定 ${shortHash(detail()?.pinnedHash)}`} />
            </If>
            <If when={!!detail()?.sourceId}>
              <Badge variant="outline" label={`来源 ${detail()?.sourceId ?? ""}`} />
            </If>
          </View>
          <Scroll style={{ maxHeight: column.rail }}>
            <Text
              testID="skill-detail-body"
              style={{
                fontFamily: font.mono,
                fontSize: typeScale.xs,
                lineHeight: Math.round(typeScale.xs * lineHeight.normal),
                color: color.foreground,
                userSelect: "text",
              }}
            >
              {detail()?.body ?? ""}
            </Text>
          </Scroll>
          <Separator />
          <View style={{ gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
              资源
            </Text>
            {(detail()?.files ?? []).map((file) => (
              <View
                style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.xxs }}
              >
                <Text style={{ flex: 1, fontFamily: font.mono, fontSize: typeScale.xs, color: color.foreground }}>
                  {file.path}
                </Text>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`${file.size} 字节`}</Text>
              </View>
            ))}
          </View>
          <Separator />
          <View style={{ gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
              版本（不可变）
            </Text>
            {(detail()?.versions ?? []).map((version) => (
              <View
                style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.xxs }}
              >
                <Text style={{ flex: 1, fontFamily: font.mono, fontSize: typeScale.xs, color: color.foreground }}>
                  {version.hash}
                </Text>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                  {`${version.files ?? 0} 个文件 · ${version.bytes ?? 0} 字节`}
                </Text>
                <If when={version.hash === detail()?.currentHash}>
                  <Badge variant="success" label="当前" />
                </If>
                <If when={version.hash === detail()?.pinnedHash}>
                  <Badge variant="info" label="固定" />
                </If>
              </View>
            ))}
          </View>
        </If>
      </View>
    </Dialog>
  );
}

export function SkillsSection() {
  const view = () => store.skills();
  const skills = () => view()?.skills ?? [];
  const sources = () => view()?.sources ?? [];
  const saveSkill = () => {
    const name = newSkillName().trim();
    const description = newSkillDescription().trim();
    if (!name || !description) {
      store.flash({ tone: "warn", text: "技能名字和描述都不能为空" });
      return;
    }
    void store.installSkillFromForm(name, description, newSkillBody()).then((ok) => {
      if (!ok) return;
      newSkillName.set("");
      newSkillDescription.set("");
      newSkillBody.set("");
    });
  };
  const sourceItems = (): SelectItem[] =>
    sources().map((source) => ({
      value: source.id,
      title: `${source.id}（${trustLabel(source.trust)}）`,
    }));
  const installFromSource = () => {
    const name = installSkillName().trim();
    const sourceId = installSourceId();
    if (!name || !sourceId) {
      store.flash({ tone: "warn", text: "选择订阅源并填写技能名字" });
      return;
    }
    void store.installSkillFromSource(name, sourceId, installAllowUntrusted()).then((ok) => {
      if (!ok) return;
      installSkillName.set("");
      installAllowUntrusted.set(false);
    });
  };
  const subscribe = () => {
    const id = newSourceId().trim();
    const url = newSourceURL().trim();
    if (!id || !url) {
      store.flash({ tone: "warn", text: "订阅源的名字和目录都不能为空" });
      return;
    }
    void store.subscribeSkillSource(id, url, newSourceTrust()).then((ok) => {
      if (!ok) return;
      newSourceId.set("");
      newSourceURL.set("");
    });
  };
  const actionError = () => store.skillsActionError();

  return (
    <View style={{ gap: space["3xl"] }}>
      <Card testID="settings-skills">
        <CardHeader
          title="技能"
          description="技能是带资源的 SKILL.md：每次保存产生一个不可变版本，按内容哈希去重。技能里的脚本不会在技能库执行，运行时交给 bash 工具（沙箱、作业与输出上限都在那里）。"
          action={
            <Button
              testID="settings-skills-refresh"
              size="sm"
              variant="outline"
              icon="refresh"
              label="检查更新"
              loading={store.skillsLoading()}
              disabled={store.skillsLoading()}
              onPress={() => void store.loadSkillsPanel(true)}
            />
          }
        />
        <CardContent>
          <Segmented
            testID="settings-skills-tabs"
            accessibilityLabel={t("settings.skills.tabsLabel")}
            value={skillsPane()}
            items={[
              { id: "installed", label: t("settings.skills.tab.installed"), count: skills().length, testID: "settings-skills-tabs-installed" },
              { id: "addable", label: t("settings.skills.tab.addable"), testID: "settings-skills-tabs-addable" },
            ]}
            onChange={(id) => skillsPane.set(id as SkillsPane)}
          />
          <If when={store.skillsLoading() && !view()}>
            <LoadingRows />
          </If>
          <If when={!!store.skillsError()}>
            <ErrorBlock
              text={store.skillsError() ?? ""}
              code={store.skillsErrorCode()}
              onRetry={() => void store.loadSkillsPanel(true)}
            />
          </If>
          <If when={skillsPane() === "installed"}>
          <If when={!store.skillsLoading() && !store.skillsError() && skills().length === 0}>
            <Empty accessibilityLabel="还没有技能" icon="spark" title="还没有技能" description={t("settings.skills.empty.addable")} />
          </If>
          <View testID="settings-skills-installed" style={{ gap: space.md }}>
            {skills().map((skill) => (
              <SkillRow skill={skill} />
            ))}
          </View>
          </If>
          {/* A write's refusal belongs to the section, not to one tab: a
              failed subscription removal must be visible while the reader is
              on 可添加, where the removal was pressed. */}
          <If when={!!actionError()}>
            <View
              testID="settings-skills-action-error"
              style={{
                gap: space.xs,
                padding: space.md,
                borderRadius: radius.lg, ...corners(),
                borderWidth: 1,
                borderColor: color.danger,
                backgroundColor: color.dangerTint,
              }}
            >
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{actionError()?.message ?? ""}</Text>
              <If when={!!actionError()?.code}>
                <Badge variant="secondary" label={`code: ${actionError()?.code ?? ""}`} />
              </If>
            </View>
          </If>
          <If when={skillsPane() === "addable"}>
          <View testID="settings-skills-addable" style={{ gap: space.md }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
              从订阅源安装
            </Text>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              订阅源目录里已有 &lt;name&gt;/SKILL.md 时，用这里把它装进租户库；与 keel skills install
              &lt;name&gt; --source &lt;id&gt; 是同一条路径。
            </Text>
            <FieldGroup>
              <Field label="订阅源">
                <Select
                  testID="skills-install-source"
                  accessibilityLabel="选择订阅源"
                  size="field"
                  items={sourceItems()}
                  value={installSourceId()}
                  placeholder={sources().length === 0 ? "先添加订阅源" : "选择订阅源"}
                  disabled={store.skillsBusy() || sources().length === 0}
                  onChange={(value) => installSourceId.set(value ?? "")}
                />
              </Field>
              <Field label="技能名字" hint="源目录下的子目录名，也是 SKILL.md 里的 name。">
                <Input
                  testID="skills-install-name"
                  accessibilityLabel="要安装的技能名字"
                  value={installSkillName()}
                  onChange={(value) => installSkillName.set(value)}
                  placeholder="team-review"
                  maxLength={64}
                  disabled={store.skillsBusy()}
                  size="field"
                />
              </Field>
              <Field label="未信任源">
                <Switch
                  testID="skills-install-untrusted"
                  checked={installAllowUntrusted()}
                  onChange={(checked) => installAllowUntrusted.set(checked)}
                  label={`允许未信任源 ${installAllowUntrusted() ? "是" : "否"}`}
                />
              </Field>
            </FieldGroup>
            <View style={{ flexDirection: "row", gap: space.sm }}>
              <Button
                testID="skills-install-from-source"
                icon="plus"
                label="从订阅源安装"
                loading={store.skillsBusy()}
                disabled={store.skillsBusy() || !installSourceId() || !installSkillName().trim()}
                onPress={installFromSource}
                style={touchStyle()}
              />
            </View>
          </View>
          <Separator />
          <View style={{ gap: space.md }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
              新建技能
            </Text>
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
              与 Agent 调用 skills.manage create 是同一条写入路径；保存后立即可见。
            </Text>
            <FieldGroup>
              <Field label="名字" hint="小写字母、数字与连字符，例如 deploy-flow。">
                <Input
                  testID="skills-new-name"
                  accessibilityLabel="技能名字"
                  value={newSkillName()}
                  onChange={(value) => newSkillName.set(value)}
                  placeholder="deploy-flow"
                  maxLength={64}
                  disabled={store.skillsBusy()}
                  size="field"
                />
              </Field>
              <Field label="描述" hint="一行说明什么时候用这个技能。">
                <Input
                  testID="skills-new-description"
                  accessibilityLabel="技能描述"
                  value={newSkillDescription()}
                  onChange={(value) => newSkillDescription.set(value)}
                  placeholder="发布前检查与回滚步骤"
                  maxLength={1024}
                  disabled={store.skillsBusy()}
                  size="field"
                />
              </Field>
              <Field label="正文" hint="SKILL.md 的 Markdown 正文（可稍后补全）。">
                <Textarea
                  testID="skills-new-body"
                  accessibilityLabel="技能正文"
                  value={newSkillBody()}
                  onChange={(value) => newSkillBody.set(value)}
                  placeholder={"1. 运行检查\n2. 记录结果"}
                  rows={4}
                  disabled={store.skillsBusy()}
                />
              </Field>
            </FieldGroup>
            <View style={{ flexDirection: "row", gap: space.sm }}>
              <Button
                testID="skills-new-save"
                icon="check"
                label="保存技能"
                loading={store.skillsBusy()}
                disabled={store.skillsBusy() || !newSkillName().trim() || !newSkillDescription().trim()}
                onPress={saveSkill}
                style={touchStyle()}
              />
            </View>
          </View>
          </If>
        </CardContent>
      </Card>

      <If when={skillsPane() === "addable"}>
      <Card testID="settings-skill-sources">
        <CardHeader
          title="订阅源"
          description="订阅源只能指向受管源根内的本地目录，并带一个信任等级：未信任源每次安装/更新都需要显式确认，安装后也不会被升级为受信任。这里的信任选择是管理员操作；Agent 的工具面只能创建未信任源。当前构建只同步本地目录。"
        />
        <CardContent>
          <If when={sources().length === 0}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              还没有订阅源。添加一个本地目录后，可以从它安装技能并检查更新。
            </Text>
          </If>
          <View>
            {sources().map((source) => (
              <SourceRow source={source} />
            ))}
          </View>
          <Separator />
          <View style={{ gap: space.md }}>
            <FieldGroup>
              <Field label="名字" hint="订阅源的稳定 id，例如 team。">
                <Input
                  testID="skill-source-id"
                  accessibilityLabel="订阅源名字"
                  value={newSourceId()}
                  onChange={(value) => newSourceId.set(value)}
                  placeholder="team"
                  maxLength={64}
                  disabled={store.skillsBusy()}
                  size="field"
                />
              </Field>
              <Field label="目录" hint="受管源根内的相对目录（如 team）；绝对路径也必须在该根内。目录本身是技能或包含 <name>/SKILL.md。">
                <Input
                  testID="skill-source-url"
                  accessibilityLabel="订阅源目录"
                  value={newSourceURL()}
                  onChange={(value) => newSourceURL.set(value)}
                  placeholder="team"
                  maxLength={512}
                  disabled={store.skillsBusy()}
                  size="field"
                />
              </Field>
              <Field label="信任">
                <Select
                  testID="skill-source-trust"
                  accessibilityLabel="订阅源信任等级"
                  size="field"
                  items={trustItems()}
                  value={newSourceTrust()}
                  disabled={store.skillsBusy()}
                  onChange={(value) => newSourceTrust.set(value ?? "trusted")}
                />
              </Field>
            </FieldGroup>
            <View style={{ flexDirection: "row", gap: space.sm }}>
              <Button
                testID="skill-source-subscribe"
                icon="plus"
                label="订阅本地目录"
                loading={store.skillsBusy()}
                disabled={store.skillsBusy() || !newSourceId().trim() || !newSourceURL().trim()}
                onPress={subscribe}
                style={touchStyle()}
              />
            </View>
          </View>
        </CardContent>
      </Card>
      </If>

      <DetailDialog />

      <AlertDialog
        testID="skill-remove-confirm"
        open={!!confirmRemoveSkill()}
        title={`移除技能 ${confirmRemoveSkill() ?? ""}？`}
        description="移除后该技能不再出现在 skills ls 与下一次运行的提示词里；不可变版本会在无引用后回收。"
        confirmLabel={`确认移除 ${confirmRemoveSkill() ?? ""}`}
        cancelLabel="取消"
        destructive
        onConfirm={() => {
          const name = confirmRemoveSkill();
          confirmRemoveSkill.set(null);
          if (name) void store.removeSkill(name);
        }}
        onCancel={() => confirmRemoveSkill.set(null)}
      />
      <AlertDialog
        testID="skill-source-remove-confirm"
        open={!!confirmRemoveSource()}
        title={`取消订阅 ${confirmRemoveSource() ?? ""}？`}
        description="仍有技能以它为来源时会被拒绝：先移除那些技能，否则更新来源会消失。"
        confirmLabel={`确认取消订阅 ${confirmRemoveSource() ?? ""}`}
        cancelLabel="取消"
        onConfirm={() => {
          const id = confirmRemoveSource();
          confirmRemoveSource.set(null);
          if (id) void store.unsubscribeSkillSource(id);
        }}
        onCancel={() => confirmRemoveSource.set(null)}
      />
    </View>
  );
}
