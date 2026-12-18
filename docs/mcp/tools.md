# MCP 工具契约草案

下面是业务层的输入输出，不是可直接请求的 HTTP 示例。各工具提供严格 inputSchema 和 outputSchema，拒绝未知字段。返回 structuredContent 和对应的文本序列化；图片按授权单独读取。时间为 RFC3339，温度为摄氏度，耗材为克，直径为毫米，进度为 0 至 100，置信度为 0 至 1。未知量统一用 null 加原因。

## 第一阶段

scope 可选 account_ids、group_ids、printer_ids；不同维度取交集，同一维度取并集，显式空数组拒绝。只读可按别名搜索，重名返回候选项。分页默认 20、最大 100，next_cursor 为空表示结束。只读调用全部使用本机观测，不触发刷新或隐式下载。

| 工具 | 关键输入 | 关键输出 |
| --- | --- | --- |
| deck_capabilities | 可选 printer_id | 契约版本、可用账号别名和组 ID、可用工具、权限、能力缺失原因、限制和服务时间。 |
| fleet_summary | scope、group_by、include_ai | 全集互斥计数、任务占用、过期与未知、告警数、可选 AI 覆盖、快照及事件起点。 |
| printers_list | scope、snapshot_id、buckets、model、query、sort、cursor | 设备 ID、别名、机型、状态来源、任务摘要、进度、ETA、风险标记、能力。 |
| printer_detail | printer_id、可选 snapshot_id | 运行实例、盘、阶段、层数、喷嘴与热床当前及目标温度、AMS 槽位及耗材、HMS 和打印错误、连接、新鲜度、操作阻止原因。 |
| fleet_issues | scope、severity、kind、snapshot_id | 缺料、存储卡、离线、报告过期、进度停滞、AI 漏检等；含原始业务码、首次与最近观测、证据和建议。 |
| events_list | scope、kinds、task_run_id、时间窗或 cursor | 前后状态、来源、时间、原因、缺口、下一页与续读游标。 |
| jobs_list | scope、时间窗、outcome、cursor | 可追溯的本地任务实例、起止、来源、结局、证据完整性。 |
| fleet_metrics | scope、from、to、timezone、group_by | 任务结果、运行和暂停时长、未观测时长、覆盖率、成功率及分母。 |
| ai_settings_get | 无 | 全局启用、服务商、模型、间隔、阈值、疑似通知、冷却、图片预算、凭据就绪布尔值、配置版本。 |
| ai_coverage | scope、snapshot_id、filter | 每机当前任务是否符合调度、最近尝试与成功、下次应检、超时、跳过原因、模型判定与通知状态。 |
| ai_logs_list | printer_id、可选 task_run_id、status、cursor | 日志 ID、采集和分析时间、任务、描述、理由、置信度、重试、参考匹配、告警结果与图片可用性。 |

示例：第一次问“这个组多少台在打”，工具 fleet_summary 的 arguments 和返回业务对象如下。只查状态的 Agent 不返回 AI 字段。

~~~json
{"scope":{"group_ids":["g_demo"]},"include_ai":true}
~~~

~~~json
{
  "as_of":"2026-12-18T10:00:00Z","snapshot_id":"snap_1","event_cursor":"cur_1",
  "scope":{"group_ids":["g_demo"]},"partial":false,"total":8,
  "counts":{"printing":3,"preparing":1,"paused":1,"idle":1,"finished":1,"failed":0,"cancelled":0,"offline":0,"stale":1,"unknown":0},
  "active_count":5,"unconfirmed_count":1,
  "ai":{"eligible":4,"covered":2,"overdue":1,"pending_first":1,"coverage_ratio":0.5},
  "warnings":["STALE_DEVICE_PRESENT"]
}
~~~

partial 指数据源读取不全；已知道某台过期仍可完成全量分类。unconfirmed_count 为 offline、stale、unknown 之和。追问“列出那三台”，使用同一快照，不能换一批数据：

~~~json
{"snapshot_id":"snap_1","scope":{"group_ids":["g_demo"]},"buckets":["printing"],"sort":"eta_asc"}
~~~

示例事件：报告了暂停及同时出现的缺料提示，不能据此断言暂停的直接原因。

~~~json
{"event_id":"ev_7","kind":"job_transition","printer_id":"p_5","task_run_id":"r_3","from":"printing","to":"paused","reason":null,"evidence":["material_warning"],"source":"cloud_mqtt","observed_at":"2026-12-18T10:02:15Z","received_at":"2026-12-18T10:02:16Z","occurred_at":null}
~~~

## AI：检测、判定、通知分开查询

- eligible 以当前任务身份、可信在线信息与现有调度支持的 RUNNING、PAUSE、PAUSED 为准，即使全局开关关闭也要看见应覆盖的规模。列出不符合条件的准备阶段、未知任务、过期、离线、非支持状态等原因。eligible 为零时覆盖率为 null。另列实际调度所见状态与差异，避免把忙锁或跳过误报成执行。
- covered 要求启用、当前任务同一实例、最近有效帧已成功解析，帧年龄不超过检测间隔加宽限期（建议 60 秒）。首次到期前没有结果为 pending_first。过期无成功为 overdue；未启用或未配置为 disabled 或 blocked，按后者优先于时效分类。各桶互斥。最新尝试失败仍需显示，旧的有效帧仅在有效窗口内计覆盖。单列最近一次成功、最近错误、最近告警，区分无帧、重复旧帧、并发忙、超时、限流、模型响应截断、解析失败和配额不足。无法观测原因时返回 unknown。
- 在调度入口补充每轮心跳、每台最近决策与到期时间。配置开启但调度无心跳时标为 scheduler_stale；覆盖率仅说明近期帧是否有效。服务商切换后标明实际检测所用模型与配置版本。旧任务结果不可当作新任务结果。
- 仅使用可关联到当前任务的模型缩略图。reference 为 matched、missing、ambiguous 或 expired；无匹配时仅用现场帧，禁止按文件名推测。无现场帧不调用模型。日志图是当次提交帧，已清理则明确 expired，不能用最新摄像头替换。按设备最多展示最近三个任务组，历史查询额外报告可见时间范围。
- 模型结果 normal、suspect_spaghetti、spaghetti 与检测失败分开。达到阈值且为炒面或允许通知的疑似，才进入同一设备任务的冷却检查。返回 suppressed_low_confidence、suspect_disabled、cooldown、sent、failed、unknown 等决策。飞书接口接受不代表用户已读。模型判定不自动暂停或取消；复核意见单独记录。

## 后续工具

| 工具 | 输入与边界 |
| --- | --- |
| models_search / model_plates | 按关键词和标签查有权访问的模型，再用 model_id、version_id 列盘、切片有效性、机型、喷嘴、材料、预计时长和用量。远端文件未缓存返回未就绪。 |
| print_preflight | 不下发，输入明确版本、plate_index、目标设备 ID、传输方式、逐机耗材及选项，输出可用性、阻止原因、缺失条件。 |
| ai_log_image | 指定日志 ID 和 frame 或 reference；单次限一张，授权后读取留存图，审计、限制尺寸并移除元数据。 |
| status_refresh | 明确 printer_ids，合并在途请求，返回刷新编号和冷却时间；用 printer_detail 验证状态时间是否推进。 |
| ai_settings_plan | expected_revision 与白名单 patch，返回差异、影响范围、调用量估算、审批信息。 |
| print_plan / job_control_plan | 前者沿用预检输入，后者只接受 printer_id、task_run_id 和 pause、resume、cancel。生成有时限的不可变计划。 |
| plan_get / plan_commit / operation_get | 按 ID 查询审批状态；仅批准后使用计划 ID 和幂等键提交；按操作 ID 查询逐机结果。 |

AI 配置示例（不实际修改）：

~~~json
{"expected_revision":"cfg_9","patch":{"check_interval_seconds":180,"confidence_threshold":0.9,"notify_suspect":true}}
~~~

若有 4 台持续符合条件，间隔由 300 秒到 180 秒，理想调用量从每小时 48 次变为 80 次，不含重试、排队、停机或新增设备。按服务商、账号设置预算和并发；无计价依据不估金额。配置字段限 enabled、vision_provider、该服务商允许的 model、check_interval_seconds、confidence_threshold、notify_suspect、alert_cooldown_seconds。与 Web 共用范围和模型校验。服务商切换要明确图像发往何处，启用前核验所选密钥与飞书均就绪。密钥、Webhook、任意模型地址、提示词和自动删除策略不接受 MCP 写入。

## 失败约定

协议错误由 SDK 处理。业务失败使用 isError，给出 code、可公开的 message、retryable、next_action 和可选 retry_after_seconds。部分结果带 partial、逐项失败和已知数量；不得将不可见资源放入错误详情。身份失败在传输层处理。

| 业务码 | Agent 下一步 |
| --- | --- |
| NOT_FOUND_OR_FORBIDDEN / AMBIGUOUS_TARGET | 不透露未授权资源；对已授权重名目标请求明确选择。 |
| SNAPSHOT_EXPIRED / CURSOR_EXPIRED / HISTORY_GAP | 重取快照、标记缺口或限定可查范围。 |
| STALE_STATE / TASK_CHANGED / CONFIG_CHANGED | 重新读取并准备新计划。 |
| MODEL_RESTRICTED / EXTENSION_UNAVAILABLE / PLATE_NOT_PRINTABLE / MATERIAL_MISMATCH | 解释阻止条件，不能自动改变通道、盘号或执行路径。 |
| APPROVAL_REQUIRED / PLAN_EXPIRED / DEVICE_BUSY | 查计划、重建或等待；禁止自动提交未审批操作。 |
| RATE_LIMITED / PROVIDER_UNAVAILABLE / IMAGE_EXPIRED | 仅按建议间隔重试可重试的读请求；过期图无法复原。 |
| IDEMPOTENCY_CONFLICT / OUTCOME_UNKNOWN | 查原操作、等待设备证据或人工核实，禁止盲目改键重发。 |
