# device-sandbox

## ADDED Requirements

### Requirement: Device management owns SSH credentials

Device management MUST use a built-in SSH client; credentials and known_hosts MUST live only in device management and MUST NOT be stored in Sandbox.

#### Scenario: invalid or duplicate device add is rejected
- **WHEN** `keel device add` is given a non-SSH address
- **THEN** it MUST fail with `device_probe_failed`
- **AND** when the SSH address already exists, it MUST fail with `device_exists`

#### Scenario: device add probes reachability by default
- **WHEN** `keel device add --name prod-1 --address ssh://deploy@10.0.4.21:22` runs without an opt-out
- **THEN** it MUST probe the SSH target before accepting the device
- **AND** a probe failure MUST fail with `device_probe_failed` and write no row
- **AND** a passed probe MUST record `probed = true` and `status = online`

#### Scenario: device add can skip the probe, visibly
- **WHEN** `keel device add ... --no-probe` runs
- **THEN** it MUST NOT contact the SSH target
- **AND** the device MUST be stored with `probed = false` and `status = unverified`
- **AND** the CLI output and the `--json` answer MUST both state that reachability was not verified
- **AND** the store MUST NOT record `online` for a skipped probe

#### Scenario: a skipped device can be verified later
- **WHEN** `keel device probe <device>` runs against a device added with `--no-probe`
- **THEN** a passed probe MUST record `probed = true` and `status = online`

### Requirement: A Device is its own root Sandbox

A Device MUST store its SSH target (`ssh://user@host:port`) separately from its root Sandbox address (`device://<device-id>`). The Device MUST itself be represented as the root Sandbox, and OwnerBot MUST have full read/write/delete capability on the current device.

#### Scenario: device add creates root sandbox
- **WHEN** OwnerBot runs `keel device add --name prod-1 --address ssh://deploy@10.0.4.21:22` after a successful probe
- **THEN** the Device record MUST keep `ssh_address = ssh://deploy@10.0.4.21:22`
- **AND** a separate `device://prod-1` root Sandbox MUST exist with `parent_address = null`
- **AND** `keel sandbox list --device prod-1` MUST show the root Sandbox at that address
- **AND** Sandbox records MUST NOT contain any key, passphrase, or known_hosts content

### Requirement: Device removal is guarded by its dependency plan

Adding a Device MUST preserve the SSH target and create its root Sandbox. Device → Sandbox is a source → derived pair. The conservative default MUST refuse when a child Sandbox or a Session selection would change, and the structured error MUST name every derived object with its reason token. The dependency list and its `planHash` MUST come from one server projection shared by the GUI dialog and the force path.

#### Scenario: source unchanged keeps derived silent
- **WHEN** the removal dependency list is read (`GET /v1/devices/{id}/dependencies` or `keel device deps`)
- **THEN** no device, Sandbox, association or event row MUST be written
- **AND** the list MUST be the same one a subsequent refusal or force answer carries

#### Scenario: device removal refuses by default with a named list
- **WHEN** a Device has a child Sandbox, or any of its Sandboxes is selected by a Session
- **THEN** `keel device remove <device>` MUST fail with `device_has_dependencies`
- **AND** the structured body MUST name every derived Sandbox, Session selection, Project grant and Bot grant, each with a stable reason token
- **AND** the refusal MUST change no row
- **AND** the root Sandbox alone MUST NOT trigger this refusal

#### Scenario: GUI and force share one dependency list
- **WHEN** the device settings removal dialog opens
- **THEN** it MUST render the server's dependency projection and its `planHash`, not a frontend-assembled list
- **AND** confirming the dialog MUST send that `planHash` to the same force path, while cancelling MUST leave the device untouched

### Requirement: Forced device removal is one transaction pinned to its plan

`--force` MUST present the `planHash` it read and MUST delete exactly the listed objects in one transaction, never re-planning: a changed list MUST answer `device_dependencies_changed` with the fresh plan and delete nothing. The transaction MUST lock the device and Sandbox rows in a stable order through the delete, so a concurrent insert is either listed or fails; any failure MUST roll the whole removal back.

#### Scenario: force removes source and derived in one transaction
- **WHEN** `keel device remove <device> --force --plan <planHash>` (or `DELETE /v1/devices/{id}?force=true&planHash=<hash>`) runs with the hash of the list it read
- **THEN** the Device, every Sandbox on it, and the Session/Project/Bot association rows MUST be removed in one transaction
- **AND** a failure at any step MUST leave every row intact (no half-commit)
- **AND** the successful answer MUST echo the plan that was acted on
- **AND** a Session row MUST survive losing its sandbox selection

#### Scenario: a changed dependency list refuses force
- **WHEN** a dependency appears or disappears after the list was read, and force presents the stale `planHash`
- **THEN** the server MUST answer `device_dependencies_changed` with the fresh plan and delete no row
- **AND** the GUI MUST refresh its list from that answer and require a new confirmation
- **AND** the CLI MUST print the fresh list and require `--plan <newHash>`

#### Scenario: a concurrent selection cannot be cascade-deleted unlisted
- **WHEN** a Session selection (or project/Bot grant) is inserted while a force removal is in flight
- **THEN** the insert MUST either commit before the removal locks (and the stale hash MUST refuse) or block on the locked Sandbox rows and fail once the removal commits
- **AND** a successful force MUST never delete a selection that was absent from its plan

### Requirement: No current-device guard exists in this slice

The earlier `device_current_immutable` claim is superseded: Keel has no current-device marker, so this slice MUST NOT enforce such a guard. When that concept lands it MUST be an independent check, not a substitute for `planHash`.

#### Scenario: current-device refusal is not claimed
- **WHEN** an operator removes any Device in this slice
- **THEN** the only removal rules MUST be the dependency plan and its hash
- **AND** no current-device refusal MUST be reported that the backend cannot perform

### Requirement: A Sandbox is configuration bound to one device

A Sandbox MUST be pure configuration: exactly one `device_id`, an owning Bot, and path/command allow/deny policy plus access. A Sandbox MUST NOT be associated with more than one Device.

#### Scenario: child sandbox inherits the same device
- **WHEN** OwnerBot runs `keel sandbox create --parent device://local --name support --owner bot-owner --allow-path /srv/keel/support`
- **THEN** `sandbox://local/support` MUST be created with `device_id = local`
- **AND** its parent MUST be `device://local`

#### Scenario: cross-device parent is rejected
- **WHEN** a create/update uses a parent Sandbox on a different Device
- **THEN** the command MUST fail with `sandbox_device_mismatch`

### Requirement: A Sandbox parent chain is acyclic and reaches the device root

A device root Sandbox MUST have `parent_address = null`; every non-root Sandbox MUST have exactly one `parent_address` pointing to another Sandbox on the same Device. The non-root parent chain MUST be acyclic and MUST terminate at the Device's root Sandbox, and creating or updating a Sandbox MUST reject a violation.

#### Scenario: parent cycle is rejected
- **WHEN** a Sandbox update sets its parent to itself or one of its descendants
- **THEN** the command MUST fail with `sandbox_parent_cycle`

#### Scenario: parent chain must reach the device root
- **WHEN** a non-root Sandbox is created or updated with a parent that is not a Sandbox on the same Device whose chain reaches that Device's root Sandbox
- **THEN** the command MUST fail with `sandbox_parent_not_device`

#### Scenario: device root has no parent
- **WHEN** a Device is added
- **THEN** its root Sandbox MUST be created with `parent_address = null`
- **AND** it MUST NOT be required to point at a parent Device address

### Requirement: Project, Bot and Session associations are independent tables

The system MUST store three independent association tables: `project_sandboxes(project_id, sandbox_id, access)`, `bot_sandboxes(bot_id, sandbox_id, access)`, and `session_sandboxes(session_id, sandbox_id)`.

#### Scenario: project association does not derive bot or session rows
- **WHEN** `keel project sandbox add prj-release sbx-local-release --access write` succeeds
- **THEN** `project_sandboxes` MUST contain the row
- **AND** `bot_sandboxes` and `session_sandboxes` MUST NOT be modified
- **AND** the effective access of a project member Bot MUST include the Sandbox through the project group

#### Scenario: session set must be a subset
- **WHEN** `keel session sandbox set <session> <sandbox...>` includes a Sandbox outside the Bot's effective authorization
- **THEN** the command MUST fail with `sandbox_not_authorized`
- **AND** selecting a subset MUST persist explicit `session_sandboxes` rows

### Requirement: Association removal keeps independent grants

Project association MUST be an authorization group for member Bots, not ownership; a Bot MAY receive extra Sandboxes outside any Project; a Session MUST explicitly select the Sandboxes Bash may use. Removing a Project association MUST NOT delete the Sandbox, and MUST NOT remove a Bot's extra grant or a Session's explicit row unless that operation is separately requested.

#### Scenario: removing project association keeps extra grant
- **WHEN** a Bot has both a project grant and a `bot_sandboxes` extra grant for the same Sandbox
- **AND** the project association is removed
- **THEN** the Sandbox MUST remain in the Bot's effective set through the extra grant

### Requirement: Sandbox access is read/write/delete with no implicit delete

Access MUST be expressed as read/write/delete; the default MUST NOT grant delete. The Sandbox owner and OwnerBot on the current device MUST have full read/write/delete capability. A direct grant MUST write the same `bot_sandboxes` table used by Bot extra grants; there MUST NOT be a separate `sandbox.grants` store, and granting access to another Bot MUST be a separate action.

#### Scenario: grant delete is explicit
- **WHEN** a Bot is granted read/write
- **THEN** it MUST NOT be able to delete the Sandbox
- **AND** only a grant including `delete` or the owner/OwnerBot permission MUST allow deletion

### Requirement: Sandbox deletion is rejected while the Sandbox is in use

Deleting a Sandbox MUST be rejected while it has children or is used by any Session; deleting the device root Sandbox MUST be rejected.

#### Scenario: delete in-use sandbox is rejected
- **WHEN** a Sandbox has child Sandboxes or a Session references it
- **THEN** `keel sandbox delete <sandbox>` MUST fail with `sandbox_has_children` or `sandbox_in_use`
- **AND** the Sandbox and its associations MUST remain intact

### Requirement: CLI-first acceptance

Every Device/Sandbox operation exposed in the UI MUST have a CLI equivalent with stable exit codes and `--json` output. The required commands are `keel device list|add|remove|deps|probe`, `keel sandbox list|create|update|delete|grant`, `keel project sandbox add|remove`, `keel bot sandbox add|remove`, and `keel session sandbox set|list`. The acceptance stories in `design/work-ia/DESIGN.md §5.6` MUST pass before UI implementation.

#### Scenario: CLI acceptance story
- **WHEN** the seven-step story in DESIGN §5.6 is executed on a fresh tenant
- **THEN** each step MUST produce the documented state change or stable error code
- **AND** `device list`, `sandbox list`, `session sandbox list` MUST show the resulting state
- **AND** no command may silently ignore an invalid device, parent, owner, permission, or association

### Requirement: Device and Sandbox management surfaces five states

The Device/Sandbox management surface MUST provide loading, empty, error, permission-denied, and success states. Empty MUST offer the next action; error MUST keep loaded rows and offer retry; permission MUST be read-only with reasons; success MUST show probe status and counts without fake metrics.

#### Scenario: probe failure keeps the list
- **WHEN** `keel device probe <device>` fails
- **THEN** the device row MUST show an inline error with retry
- **AND** other devices and Sandboxes MUST remain visible

#### Scenario: read-only device management
- **WHEN** the account lacks `device.manage` or `sandbox.manage`
- **THEN** the sheet MUST show a read-only notice
- **AND** add/probe/remove/create/grant actions MUST be disabled with a reason, not silently hidden when context requires them

### Requirement: Device and Sandbox management reads the server's projection

「部署与诊断 › 设备」MUST 提供设备 tab 与 Sandbox tab。设备 tab MUST 展示状态、SSH 连接地址、来源、根 Sandbox 地址与探测结果；Sandbox tab MUST 按设备分组展示 Sandbox 树的行地址、父地址、所有者 Bot 与默认访问。两个 tab MUST 各自提供加载、空、错（保留已加载行并可重试）、权限（只读并点名所需能力）、成功五态。设备行 MUST NOT 用猜测填充服务端没有的字段：来源未投影时 MUST 显示「未记录」。

#### Scenario: device list names only server facts
- **WHEN** 设备列表读取成功且某行没有来源字段
- **THEN** 该行 MUST 显示「未记录」而不是「本机」「SSH 配置」或「手动」
- **AND** 探测状态 MUST 来自服务端的 `probed` / `status`

#### Scenario: a failed probe keeps the row
- **WHEN** `POST /v1/devices/{id}/probe` 失败
- **THEN** 该设备行 MUST 保留，并显示行内失败句与重试
- **AND** 其它设备与 Sandbox MUST 仍然可见

#### Scenario: sandbox tab is read-only without sandbox.read
- **WHEN** 账号没有 `sandbox.read`
- **THEN** Sandbox tab MUST 显示权限面并点名 `sandbox.read`
- **AND** MUST NOT 渲染空列表冒充「没有 Sandbox」

### Requirement: Sandbox detail is one redacted address document

Sandbox 详情面板 MUST 只通过 `GET /v1/device-sandboxes/{address}` 读取一个地址：地址身份、项目/Bot/会话三类授权与 `effectiveAccess`。面板 MUST NOT 展示主机绝对路径或任何 ENV 值；服务端返回的 profile MUST 只按脱敏摘要（挂载点、规则数、命令名、ENV 键名、配额、版本）渲染，客户端解析器 MUST 丢弃未声明的字段。一个不存在或不可见的地址 MUST 与无法读证的文档共用同一张「地址读不到」的脸。

#### Scenario: invisible and missing answer the same face
- **WHEN** 详情读取返回 404（地址不存在或调用方不可见）
- **THEN** 面板 MUST 显示同一张不可读脸
- **AND** MUST NOT 因该回答确认地址是否存在

#### Scenario: no host path or ENV value is rendered
- **WHEN** 服务端的 profile 摘要带有额外的环境变量值或主机路径字段
- **THEN** 客户端 MUST 只保留已声明的字段并丢弃其余字段
- **AND** 面板 MUST NOT 渲染该值或路径

### Requirement: Grant panels edit only their own association row

项目 Sandbox 授权组、Bot 有效授权与 Session Bash Sandbox MUST 是三个独立面板，分别只写 `project_sandboxes`、`bot_sandboxes` 与 `session_sandboxes`；任何面板 MUST NOT 删除 Sandbox、改写另一张关联表或把关联推导成成员/会话。Bot 面板 MUST 按来源（项目授权组 / Bot 额外授权 / 所有者）标注每一行，并且只有 Bot 额外授权行可改访问或移除。Session 面板的候选 MUST 是 Bot 的有效授权集合，服务端 `sandbox_not_authorized` MUST 显示为一句拒绝而不是通用错误。一次写入成功后 MUST 重读服务端列表。

#### Scenario: project grant removal keeps other grants
- **WHEN** 一个 Bot 同时有项目授权组和 Bot 额外授权
- **AND** 在项目面板移除该 Sandbox
- **THEN** 该 Sandbox MUST 因 Bot 额外授权仍在 Bot 的有效集合里
- **AND** `bot_sandboxes` 与 `session_sandboxes` MUST NOT 被修改

#### Scenario: a session cannot select outside the bot's effective set
- **WHEN** 会话面板提交一个不在 Bot 有效授权内的 Sandbox
- **THEN** 服务端 MUST 回答 `sandbox_not_authorized`
- **AND** 面板 MUST 显示对应的句子并保持已保存集合不变

#### Scenario: panels name the backend keys they need
- **WHEN** 账号缺少某个面板的写入能力
- **THEN** 面板 MUST 保持可读并禁用写入，同时点名缺少的能力
- **AND** 项目授权组 MUST 以 `project.manage` 为准，Bot 与 Session 关联 MUST 以 `sandbox.manage` 为准（合并后的路由键；`sandbox.grant` 不是后端能力键）
