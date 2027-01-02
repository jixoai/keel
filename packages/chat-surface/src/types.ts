// @keel/chat-surface — 框架无关的会话投影核心（零 DOM）。
//
// 输入：keel 事件（已提交事件 + 可选 partial 帧 + 本地乐观输入）。
// 输出：ConversationView（Turn[]），供任意渲染器（NSH / 将来的 web 渲染器）消费。
// 契约单源：openspec/changes/keel-chat-surface/specs/chat-surface/spec.md
// 与 docs/CHAT-SURFACE.md（事件映射表）。

/** 服务端事件（wire 形状）：GET /v1/sessions/{id}/events 的 events[] 元素。 */
export interface WireEvent {
  seq: number;
  kind: string; // user.message | assistant.message | tool.result | compaction | run.finished | decision | external.event | input.edit | input.withdraw
  payload: unknown;
}

/** `input.edit` 的 wire payload：把一条未消费输入置为「编辑中」或解除编辑。
 *
 * `editing=false` 是解除（提交/取消都解冻后续卡片）；`text`/`attachments`/
 * `delivery` 与 `editing=true` 同时出现表示「编辑并保存」——服务端按同一
 * seq 顺序写入编辑后的输入。服务端是冻结判定的唯一权威：`editing` 标记
 * 之前的输入不受影响，其后的未消费输入全部按 seq 冻结。 */
export interface InputEditPayload {
  requestId: string;
  editing: boolean;
  /** 保存的文本；省略表示只切换编辑标记（不读 text 即不动）。 */
  text?: string;
  /** 保存的投递模式；省略保留原值。 */
  delivery?: Delivery;
  /** 保存的附件；省略保留原值（不读 attachments 即不动）。 */
  attachments?: unknown[];
}

/** `input.withdraw` 的 wire payload：撤回一条未消费输入。撤回是终态——
 * 该 requestId 之后不得再被消费，所有客户端的 `pendingInputs[]` 同时消失。 */
export interface InputWithdrawPayload {
  requestId: string;
}

/** 投递模式（与 protocol-v1 一致）。 */
export type Delivery = "queue" | "guide";

/** 用户输入（乐观或权威）。 */
export interface InputView {
  /** 权威事件 seq；乐观输入为 undefined。 */
  seq?: number;
  requestId: string;
  text: string;
  delivery: Delivery;
  /** 服务端把 guide 降级为 queue 时为 true。 */
  downgraded?: boolean;
  /** 已被某个 assistant 的 inputSeqs 消费。 */
  consumed?: boolean;
  createdAt: number;
}

/** 一个 product turn 内的视觉工作段（原始输入 / 每条被消费的 guide）。 */
export interface WorkSegment {
  segmentId: string;
  triggerInput?: InputView;
  /** 该段首/末事件自带的时间戳（epoch ms）。没有事件时间戳的段为空——
   * 渲染器的计时只能来自账本事实或本地时钟，绝不写回。 */
  startedAt?: number;
  endedAt?: number;
  /** 该段内的工具调用与结果（按事件顺序）。 */
  toolCalls: ToolCallView[];
  /** 该段的 assistant 文本（可能为空：纯工具段）。 */
  assistantText?: string;
  assistantThinking?: string;
  /** 该段最后一条已完成 assistant 回答自带的上下文大小（usage：输入+输出+
  * cache 读+写），作为 runSummary.contextTokens 缺失时的诚实回退；未知时省略。 */
  contextTokens?: number;
  /** Provider-native web searches recorded in this segment (additive
  * optional; absent when the segment did no search). `replay` and provider
  * encrypted tokens are never projected — they are replay data, not display
  * facts. Searches append in ledger order: two distinct assistant events
  * carrying an identical search keep two entries, while a duplicate block
  * inside one message's content list is listed once. */
  webSearches?: WebSearchView[];
  /** Inline web citations attached to this segment's text blocks (additive
  * optional; absent when none). Appended per event, deduped within one
  * message's citations only; renderers union them with results by url. */
  citations?: TextCitationView[];
}

export interface ToolCallView {
  toolCallId: string;
  name: string;
  args?: unknown;
  result?: unknown;
  error?: string;
  startedAt?: number;
  finishedAt?: number;
}

/** One web result of a provider-native search (`webSearch` content block's
 * `results[]`). Display facts only: the provider's encrypted content is a
 * replay token and is not part of the view. */
export interface WebSearchResultView {
  url: string;
  title?: string;
  pageAge?: string;
  content?: string;
}

/** One provider-native web search of an assistant turn (`webSearch` content
 * block). Queries were issued; results or `error` came back. `replay` is
 * deliberately absent from the contract: it is never shown. */
export interface WebSearchView {
  provider?: string;
  queries: string[];
  results: WebSearchResultView[];
  error?: string;
}

/** One inline web citation attached to a `text` content block. */
export interface TextCitationView {
  type?: string;
  url: string;
  title?: string;
  citedText?: string;
  startIndex?: number;
  endIndex?: number;
}

export type TurnOrigin =
  | "user_prompt"
  | "queue_drain"
  | "turn_steer"
  | "goal_continuation"
  | "manual_compact";

export type TurnStatus = "running" | "settling" | "completed" | "interrupted" | "failed";

export interface RunSummary {
  turns: number;
  tokensIn: number;
  tokensOut: number;
  stopReason: string;
  durationMs: number;
  /** The execution identity this run resolved to (provider + model id), when
   * the run committed one. */
  provider?: string;
  model?: string;
  /** The latest provider-reported context size of this run (the
   * `run.finished` payload's `context.tokens`, the last request's input size).
   * Absent when the run reported no usage: never defaulted to zero. */
  contextTokens?: number;
}

export interface TurnView {
  turnId: string;
  /** 仅展示用。 */
  ordinal: number;
  origin: TurnOrigin;
  status: TurnStatus;
  visibleInputs: InputView[];
  workSegments: WorkSegment[];
  assistantOutput?: string;
  /** 该回合失败时的原因（账本里 assistant.message / run.finished 的
   * errorMessage）。渲染器据此出错误横幅；重试是对同一输入的再次提交。 */
  error?: string;
  postTurnEvents: Array<{ kind: string; seq: number; note?: string }>;
  runSummary?: RunSummary;
}

export interface DecisionOptionView {
  optionId: string;
  label: string;
  description?: string;
}

/** One question of a multi-question decision (`questions[]`). */
export interface DecisionQuestionView {
  questionId: string;
  prompt: string;
  options: DecisionOptionView[];
  allowFreeText?: boolean;
  skipAllowed?: boolean;
}

/** One recorded answer. Skipped is a deliberate skip with no option/text. */
export interface DecisionAnswerView {
  optionId?: string;
  text?: string;
  skipped?: boolean;
  questionId?: string;
  /** When the answer was recorded (RFC3339 on the wire). */
  at?: string;
  /** Who answered, as the server's credential context names them. The client
   * shows it verbatim; it never infers an identity from the question. */
  answeredBy?: string;
  answeredByKind?: string;
}

export interface DecisionView {
  decisionId: string;
  seq: number;
  /** Server decision kind (confirm, choice, prompt, or plugin-defined). */
  kind?: string;
  question: string;
  options: Array<{ optionId: string; label: string; description?: string }>;
  /** Multi-question decision list (`questions[]`); absent for legacy single. */
  questions?: DecisionQuestionView[];
  /** Per-question answers keyed by questionId (multi-question decisions). */
  answers?: Record<string, DecisionAnswerView>;
  /** Unanswered question count while open; 0 for terminal decisions. */
  remaining?: number;
  /** Derived skip affordance (single question or every batch question). */
  skipAllowed?: boolean;
  /** True when the server accepts a free-text answer. */
  allowFreeText?: boolean;
  /** Server-provided marker: the free-text answer is secret and must be
   * entered through a masked control. Absent/false means a plain input; the
   * client must never infer this from `kind` or the question text. */
  sensitive?: boolean;
  recommendation?: string;
  deadline?: number;
  /** The server froze the countdown (the decision is still open). The visible
   * remaining time is `deadline - pausedAt` and must not keep ticking. */
  paused?: boolean;
  /** When `paused`, the instant the countdown froze (epoch ms). */
  pausedAt?: number;
  status: "open" | "answered" | "timeout" | "cancelled";
  /** The wire event type of the transition that last updated this row
   * (`opened`, `question_answered`, `answered`, `paused`, `resumed`,
   * `extended`, `timed_out`, `cancelled`). A host that synthesizes rows from a
   * journal read has no frame type and omits it. `question_answered` is how a
   * client can tell "one question locked, the rest are still answerable" from a
   * plain refresh. */
  transition?: string;
  /** The questionId locked by the `question_answered` transition, when known:
   * the concrete per-question lock fact for the card's locked-row rendering. */
  lockedQuestionId?: string;
  /** Durable answer as recorded by the decision journal. */
  answer?: DecisionAnswerView | string;
  /** When the decision reached a terminal answered state (epoch ms). */
  answeredAt?: number;
}

export interface QueueItemView {
  requestId: string;
  text: string;
  delivery: Delivery;
  /** 用户显式「立即发送」抢占。 */
  immediate?: boolean;
  /** 该输入引用的已上传附件（`fileId`+展示元数据）。省略表示没有附件。 */
  attachments?: UnknownAttachmentView[];
  /** `input.edit` 置为 true：卡片处于「编辑中」，它与其后的卡片冻结。 */
  editing?: boolean;
  /** 服务端推导：这张卡此刻被冻结（不发送）。客户端不得自行推算。 */
  frozen?: boolean;
  /** 输入的提交时间（epoch ms，账本事件时间戳）；没有时间戳时省略。 */
  createdAt?: number;
}

/** 输入携带的一个附件引用。它与 `GET /v1/files` 的返回值同形：`fileId`
 * 是权威指针，其余字段只是展示事实；未知字段不参与投影。 */
export interface UnknownAttachmentView {
  fileId?: string;
  name?: string;
  mime?: string;
  size?: number;
  url?: string;
}

/** `GET /v1/sessions/{id}` 的 `pendingInputs[]`：一条未消费用户输入的
 * 服务端投影。它是所有客户端卡片的唯一真值——客户端不得自造卡片状态。
 *
 * `seq` 是它在账本里的位置（冻结按 seq 排序）；`frozen` 由服务端按「存在
 * 一条 editing 且 seq 不晚于自己」推导，客户端直接读它，不再本地猜测。 */
export interface PendingInputView extends QueueItemView {
  seq: number;
  /** 服务端推导：该输入此刻被冻结（不发送）。 */
  frozen?: boolean;
}

/** `pendingInputs[]` 的整组投影。`frozenRequestIds` 是冻结集合的扁平形式，
 * 便于客户端一次性回答「这张卡能不能发」。 */
export interface PendingInputsView {
  pendingInputs: PendingInputView[];
  frozenRequestIds?: string[];
}

/** One command invocation as the chat renders it (`command.invoked`).
 *
 * A command is a named USER action, not a message: this row never enters the
 * model context and is never drawn as a user/assistant bubble. The durable
 * invocation ledger is the server's; this view is its projection. One
 * requestId shows one row — a destructive command's pending_decision phase is
 * replaced by its terminal phase, never duplicated. */
export interface CommandInvocationView {
  requestId: string;
  /** The published name (`compact`, `skill:<n>`, `<plugin-id>:<name>`). */
  command: string;
  /** builtin | plugin | skill. */
  source: string;
  /** ok | error | refused | timed_out | cancelled | pending_decision. */
  status: string;
  /** The seq of the event this row shows (the terminal one after a replay). */
  seq: number;
  actor?: string;
  decisionId?: string;
  /** The argument document's hash and length — never its text. */
  argsHash?: string;
  argsBytes?: number;
  durationMs?: number;
  /** The command's bounded structured result. */
  data?: unknown;
  /** The result exceeded the server's bound and was replaced by a marker. */
  truncated?: boolean;
  errorCode?: string;
  error?: string;
}

export interface ConnectionState {
  status: "connecting" | "open" | "reconnecting" | "closed";
  lastSeq: number;
}

export interface ConversationView {
  sessionId: string;
  turns: TurnView[];
  decisions: DecisionView[];
  queue: QueueItemView[];
  /** Command invocations in ledger order (one row per requestId). */
  commands: CommandInvocationView[];
  /** 运行中（session 未 ready）时 true。 */
  busy: boolean;
  /** 用户已请求停止、等待权威确认。 */
  stopping: boolean;
  connection: ConnectionState;
}

/** 渲染器可调用的命令面（由宿主注入实现：BFF/直连均可）。 */
export interface SurfaceCommands {
  send(text: string, opts: { requestId: string; delivery: Delivery }): Promise<void>;
  stop(): Promise<void>;
  answerDecision(
    decisionId: string,
    answer: string,
    text?: string,
    extra?: { questionId?: string; skip?: boolean },
  ): Promise<void>;
  upload?(file: Blob): Promise<{ fileId: string }>;
  /** 编辑一条未消费输入。`text`/`attachments`/`delivery` 省略即保留原值；
   * 返回服务端的权威投影（已消费 → 409 `input_consumed`）。 */
  editInput?(requestId: string, patch: { text?: string; attachments?: unknown[]; delivery?: Delivery }): Promise<PendingInputView>;
  /** 撤回一条未消费输入（幂等；已消费 → 409 `input_consumed`）。 */
  withdrawInput?(requestId: string): Promise<void>;
}

/** 事件源抽象：HTTP/SSE、测试 fixture、或 BFF 代理。 */
export interface EventSource {
  /** 拉取快照（after 之后的事件）。 */
  list(after: number, limit?: number): Promise<WireEvent[]>;
  /** 订阅增量；返回取消函数。partial 帧可选。 */
  stream(opts: {
    after: number;
    partials?: boolean;
    onEvent: (e: WireEvent) => void;
    onPartial?: (p: { text: string; turnId?: string }) => void;
    onState: (s: ConnectionState["status"]) => void;
  }): () => void;
}

/** 核心入口（实现见 engine.ts）。 */
export interface SurfaceEngine {
  view(): ConversationView;
  /** 乐观输入（发送后立即上屏；权威事件到达后收敛）。 */
  submit(text: string, delivery: Delivery, requestId: string): void;
  /** 应用一条权威事件（幂等）。 */
  apply(e: WireEvent): void;
  /** 应用 partial（不落状态，只给渲染器）。 */
  applyPartial(p: { text: string; turnId?: string }): void;
  /** 从快照重建。 */
  hydrate(events: WireEvent[]): void;
  /** 标记停止请求（等待权威确认）。 */
  requestStop(): void;
  subscribe(fn: () => void): () => void;
}
