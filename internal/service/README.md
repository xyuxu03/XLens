# internal/service — 业务编排唯一缝

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包不得 import `internal/adapter`（depguard `service-no-adapter`）；适配器一律由 `cmd/xlens` 注入。
> 本包通过 `asset.*Store`、`model.*Store` 等接口访问持久化，不 import `internal/storage`（测试例外）。

## Summary

`internal/service` 是 REST、MCP、CLI 共用的业务编排层：它把传输层请求翻译成扫描计划、生命周期动作、资产查询、项目范围/egress 策略、调度与批次、通知、报告、系统运维和审计记录。它**不负责**目标执行（planner/scheduler/queue/worker/exec）、资产去重与入库（merger）、协议适配（adapter）或权限判定（auth/api/mcp）；这些都在本层之下或之外。最重要的入口是 `Services` 聚合结构、`ScanService.Create`（扫描唯一创建入口）和 `ProjectService.ResolveID`（公共序号到内部 id 的转换）。扫描链路位置：传输层 → **service** → `planner` → `scheduler` → `queue` → `worker` → `exec` → `reduce` → `merger`；`ScheduleService` 与 `BatchService` 也复用 `ScanService.Create`，不存在第二条创建路径。

## 文件清单

**聚合与项目范围**

| 文件 | 职责一句 |
|---|---|
| service.go | `Services` 聚合、`New` 按 store 能力装配可选服务、`ProjectService` 的范围/分组/egress/auth 变更，以及 `NewEmitFactory`（worker 的 merger 接线）。 |
| auth.go | 从 `project.Config["auth"]` 读出 headers/cookies，并向 web 能力注入；`preflightAuth` 用一次 GET 探测认证是否失效。 |
| proxy.go | 平台出站代理池：CRUD、默认代理、`ResolveEffective`（`""` 继承默认、`direct` 直连、id 选池项）与 egress 引用校验。 |
| screenshot.go | 对已有 Web 资产截图，复用项目的 scope、egress、上游代理和 auth，结果落盘到 `<data>/screenshots`。 |

**扫描生命周期**

| 文件 | 职责一句 |
|---|---|
| scan.go | 目标解析/估算/创建、两阶段确认、暂停/恢复/取消/重试/重跑/删除、结果/汇总/目标页/事件、发现策略与元信息列表。 |
| batch.go | 把多目标提交扇出为多个独立扫描，派生批次状态，支持停止与跨子扫描的结果汇总。 |
| schedule.go | 周期/一次性/监控调度：cron 校验、下次触发计算、启停、立即触发，并调用 `ScanService.Create`。 |
| monitor.go | 比较同一调度相邻两次已完成扫描，生成 new/reappeared/update/removed 变更并持久化。 |
| diff.go | 计算一次扫描“首次发现”的新增资产（基于 `StartedAt`/`CreatedAt` 与资产观测）。 |
| runtime_config.go | 控制台维护的“新扫描默认值”：默认 preset、并发/QPS/PPS、屏蔽域名与 CIDR。 |

**查询与情报**

| 文件 | 职责一句 |
|---|---|
| query.go | 资产/端点/图谱查询、分页封装 `Page`、按类型计数、URL/API 视图、标签与批量删除。 |
| profile.go | 按 domain/ip/cidr/webapp/service 主体，把匹配资产分组为 `Profile`。 |
| intel.go | `IntelService`：目标卡片、按严重度排序的 findings、高价值目标排序、结构化端点搜索与下一步建议。 |
| dashboard.go | 首页概览：全量资产/扫描/严重度计数、7/30 天密集趋势、最近扫描与双向前进的事件流。 |

**策略、流水线与规则**

| 文件 | 职责一句 |
|---|---|
| policy.go | 项目私有的可复用策略：preset + 严格校验的 overlay，`ScanDefault` 供 `preset=custom:<ref>` 使用。 |
| pipeline.go | 用户自定义流水线（ADR 0010）：spec 校验/编译、CRUD、按 id/seq/name 解析、YAML 导入导出。 |
| template.go | 托管 nuclei 模板目录：路径/符号链接防护、1MB 限制、原子写、启停、dry-run 暂存。 |
| dictionary.go | 自定义字典文件：名称白名单、4MB/10 万行/4096 字节上限、路径防护与原子写。 |
| false_positive.go | 漏洞误报抑制规则 CRUD 与输入归一化（实际隐藏由存储查询的 `IncludeSuppressed` 生效）。 |
| fingerprint.go | 自定义指纹规则库与内存快照，供 reduce 阶段 `Match` 使用。 |
| cdn.go | 自定义 CDN 规则和不可变 `cdn.Matcher` 快照。 |

**通知与报告**

| 文件 | 职责一句 |
|---|---|
| notification.go | 通知渠道 CRUD、密钥打码、15 秒轮询事件游标、扫描完成/失败/新资产/漏洞消息分发。 |
| report.go | 将扫描详情、diff、资产与观测渲染为 JSON/Markdown/HTML 报告，支持 viewer 脱敏选项。 |

**设置与系统**

| 文件 | 职责一句 |
|---|---|
| settings.go | `SettingsStore` KV 接缝、`SettingProxyDefaultID` 键与 `Services.RuntimeSettings()`。 |
| system.go | 进程/数据库健康、构建与 schema 版本、GitHub release 检查（只读，不自更新）。 |
| system_backup.go | SQLite 在线备份（`VACUUM INTO`）、备份列举/下载路径校验、恢复暂存与启动时替换/回滚。 |
| system_disk_linux.go | Linux 下 `statfs` 读取数据盘可用空间。 |
| system_disk_other.go | 非 Linux 平台返回“磁盘信息不可用”。 |

**审计**

| 文件 | 职责一句 |
|---|---|
| audit.go | 安全相关操作的 fire-and-forget 审计写入、审计查询参数解析与列表/计数。 |

## 对外契约（Use this package）

### `Services` 与装配

- `New(store, projects, queries, pl, sch, asn, log) *Services` 用一组底层 store 构造服务；`store` 需同时实现 `model.Store` 与 `asset.Store`。可选服务通过类型断言装配：`PipelineService`、`PolicyService`、`ScheduleService`、`BatchService`、`MonitorService`、`ProxyService`、`AuditService`、`DashboardService`、`CDNService`、`FalsePositiveService`、`RuntimeConfigService`。对应字段为 `nil` 表示该存储不支持该能力，调用方必须先判空。
- `Services` 中的 `Notifications`、`Screenshots`、`System`、`Fingerprints`、`VulnTemplateRoot` 以及能力标志（`SubfinderConfigured`、`VulnConfigured`、`VulnTemplateDirs`、`ProxyConfigured`）由 `cmd/xlens/main.go` 在 `New` 之后注入，`New` 不构造它们。
- `NewEmitFactory(store, projects, findings, log) worker.EmitFactory` 为每个 job 构造绑定 project/scan/stage/scope/egress 的 `merger`，并在入库成功时累加 stage findings、追加 `asset_discovered` 事件。它是 worker 写入资产的接线点，不是第二条扫描链路。

### 扫描：估算与创建

- `ScanService.ParseTargets(raw []string) *ParsePreview`：只做解析/规范化预览（含 `Skipped` 与按 `ByType` 计数），不写库，不报错。
- `ScanService.Estimate(ctx, req) (*CreateScanResult, error)`：走与创建相同的 `plan`，返回 `Estimate` 与 `RequiresConfirmation`，但不持久化。
- `ScanService.Create(ctx, req) (*CreateScanResult, error)`：完整创建链路 —— 解析项目、策略与目标，资产选择物化，ASN 展开，运行时屏蔽与入口范围校验，`planner.Plan`，写 target set/scan/stages，唤醒调度器。若估算超预算且 `Confirm=false`，返回带 `Estimate` 的结果并包裹 `ErrConfirmationRequired`（REST 映射为 202；MCP 把它当作正常结果）。
- `CreateScanRequest` 语义：`ProjectID` 支持完整 id 或公共序号；`Pipeline` 缺省为 `dns`；`Strategy` 优先于 `Pipeline` 并清空后者；`Preset` 先取运行时默认再回落 `normal`，`custom:<ref>` 走 `PolicyService.ScanDefault`；`Params` 与 `Override` 都严格解码，未知字段直接报 validation；`AssetIDs`/`AssetQuery` 会把已有资产转成目标快照（始终强制限定当前项目，总量上限 5000）。
- 创建成功后 `WakeScan` 失败只记日志、不回滚；认证材料存在时启动异步 `preflightAuth`（不阻塞创建，仅在被 401/403 拒绝时写 `auth_invalid` 事件）。

### 扫描：生命周期、结果与报告

- `Get/List/Count`、`Pause(mode)`、`Resume`、`Cancel`、`Retry`、`Restart`、`Delete`：`Get` 返回 `ScanDetail`（扫描 + stages + 目标摘要）；`Delete` 仅允许终态，否则返回包裹 `model.ErrInvalidState` 的错误（409）；`Restart` 仅允许终态，从不可变目标快照新建一次运行并使用当前策略/范围。批量动作 `Batch(action, ids, mode)` 要求 1~100 个 id，逐项返回 `BatchResult`，单项失败不影响其他项。
- `Results(ctx, scanID, assetType, limit, offset, withTotal)`：资产按项目 + scan 过滤，`limit` 默认 500、上限 1000，`offset` 负数归零；未知 `assetType` 返回 validation；`withTotal=true` 额外 COUNT。`Summary` 返回按类型资产计数与进度。
- `Events/EventsByType(scanID, sinceSeq, ..., limit)` 是 SSE/replay 源：`sinceSeq` 为排他游标，`limit` 默认 200、上限 1000；会先确认扫描存在。
- `Diff(scanID)` 返回本次新增资产：`Since` 取 `StartedAt`，缺失时取 `CreatedAt`；`Total/ByType/Assets` 中资产列表最多保留 1000 条，但 `Total`/`ByType` 覆盖全量。
- `Report(ref, format, opts...)` 支持 `json`、`md`/`markdown`、`html`（空值默认 md），文件名 `xlens-scan<seq>-report.<ext>`；`WithSecretMasking()` 在渲染前统一脱敏资产与观测。

### 项目：scope、egress 与 auth

- `Create/Get/List`：`Get` 与 `ResolveID` 同时接受 `proj_<uuid>` 和纯正整数序号（1~18 位，无符号/空白）；空引用在 `ResolveID` 中原样返回空串。项目名必填；scope 由 `merger.NewScope` 校验；`group` 最长 80。
- `UpdateScope(ctx, id, domains, cidrs)` 整体替换范围；`UpdateGroup` 把组名写入 `Config["group"]`（空值删除）。
- `UpdateEgress` 的合法键只有 `deny_private`（bool）、`deny_metadata`（bool）、`proxy_id`（string）、`allow_cidrs`/`deny_cidrs`（CIDR 列表）；未知键或非法 CIDR 返回 validation。`proxy_id` 的 `""` 表示继承平台默认，`direct` 表示显式直连，其他值必须是代理池中存在的 id。
- `UpdateAuth` 只接受 `headers`（string→string）与 `cookies`（原始 Cookie 字符串），空/nil 清除；其他键报错。
- `Delete` 在项目仍有非终态扫描时返回 `model.ErrInvalidState`（409）；删除通知渠道时是“解绑为全局”而不是销毁，随后由 storage 级联删除项目资产、扫描、调度与策略。

### 查询、画像与情报

- `QueryService` 的所有查询参数都要求**内部完整 id**；公共序号到内部 id 的转换由传输层调用 `Projects.ResolveID`/`Scans.ResolveID` 完成。`ListAssets` 默认 200、上限 1000；`ListAssetsPage`/`ListEndpointsPage` 默认 100、上限 1000，`Offset<0` 归零，空列表返回 `[]` 而非 `null`，并携带 `Total`/`HasMore`。
- `ListURLs` 默认 500、上限 1000；`ListAPIs` 只保留 `Confidence=="authoritative"`（OpenAPI/GraphQL）端点；`WebAppAPIs` 用 origin 前缀做内存过滤。
- `ProfileService` 的五个入口（domain/ip/cidr/webapp/service）都以 `Search` 子串匹配资产再按类型分组，缺省 500（未设额外上限）；空主体返回 validation。
- `IntelService` 是只读聚合：`TargetCard` 把 host/domain/URL 归一化为 origin，聚合 webapp、端点、findings、secrets、证书、技术栈，给出 0~100 `ValueScore` 与 `NextActions`；findings/secrets/证书/技术栈等聚合子查询失败会被吞掉并返回部分卡片（端点查询失败仍返回错误）。`ListFindings` 按 severity 排序（critical→info），`Limit` 默认 500、上限 5000，Host 是匹配目标的子串；`HighValueTargets` 遍历项目 webapp（最多 1000）后按分数排序，默认 20、上限 100；`SearchEndpoints` 直接复用 `ListEndpointsPage`。

### 调度、批次与监控

- `ScheduleService` 的 `kind` 为 `cron`（默认）、`once`、`monitor`，只允许 `cron`/`once`/`monitor`；`once` 必须有未来 `run_at`，`cron`/`monitor` 必须有 5 段 cron。strategy 与 pipeline 必须二选一；targets 非空；preset 缺省 `normal`；name 缺省 `strategy+pipeline`。cron 由 `internal/cronexpr` 解析（5 段、支持 `@hourly/@daily/...`、DOM/DOW 采用 Vixie 语义），`Next` 按调用方时区计算、最多向前找 5 年，找不到返回 validation。
- `Fire` 以 `Confirm=true`、`ScheduleID` 调 `ScanService.Create`，随后推进 `NextRunAt` 并 `RecordRun`；**扫描创建失败不会作为 Fire 错误返回**，而是写入调度的 `last_error` 并告警（只有 store 失败或 next 计算失败才返回错误）。`RunNow` 无视 enabled 立即触发；`SetEnabled(true)` 会拒绝已执行/已过期的一次性调度；`Update` 拒绝已执行的一次性调度。`Resolve` 只接受 `sched_` 前缀 id 或纯数字序号，否则 validation。
- `BatchService.Create` 为每个主目标建立一个独立扫描（`Confirm=true`、`BatchID`），返回 `BatchView`，部分目标失败进入 `Errors` 而批次仍为 `partial`。`Get/List` 会按子扫描重新推导状态；`Stop` 只取消非终态子扫描；`Results` 汇总各子扫描的按类型计数。批次头假定调用方传入内部 project id（REST 层会先 `ResolveID`）。
- `MonitorService.Changes(scheduleRef)` 以同一调度最近两次 completed 扫描为基线，历史更早运行用于区分 `reappeared`；结果按 latest scan 过滤并持久化。调度只有 0/1 次 completed 时直接返回已有变更。

### 错误语义、分页与脱敏

- `ValidationError` + `IsValidation(err)` 表示请求级错误；REST 实际映射为 **422**（`service.go` 注释写“HTTP 400/422”，与实现略有出入）。
- not found 统一包裹 `model.ErrNotFound`（404）；重名等冲突包裹 `model.ErrConflict`（409）；非法状态用 `model.ErrInvalidState`（409）。部分入口（如 `PolicyService.Resolve`、pipeline 名称冲突、通知/schedule Resolve）会把底层错误重写为 service 级 not-found/conflict，便于传输层映射。
- 分页参数普遍采用“非正数回落默认、超过上限截断、偏移负数归零”；列表结果不会返回 `null`（在分页封装中显式置空切片）。
- 脱敏不是本层的统一后置处理：`QueryService`/`IntelService` 返回原始资产，REST 在 `secretHidden`（viewer）时调用 `asset.MaskedAssets`/`MaskedObservations`，MCP 在 viewer 时调用同类函数；`NotificationService` 对渠道配置的 `secret`/`bot_token`/`key`/`token` 自动打码并支持 `******` 回填；`Report` 只有显式 `WithSecretMasking` 才脱敏。新增读取入口必须复用这些函数，否则 viewer 会看到明文。

## 状态与生命周期

本包大多数服务无自有状态，状态集中在底层 store。真实运行期状态包括：`FingerprintService` 与 `CDNService` 的 RWMutex 保护的内存规则快照（构造时加载，CRUD 后重载）；`NotificationService.Run(ctx)` 的 15 秒 ticker 与持久化事件游标（由 `cmd/xlens` 以 goroutine 启动，ctx 取消退出）；调度 runner 本身在 `cmd/xlens`（30 秒 tick，启动时补跑过期任务）；`ScreenshotService` 的容量 2 信号量。文件类状态：`<data>/screenshots/<project>/<sha256(assetID)>.png`、`<data>/nuclei-templates` 与同级 `nuclei-templates-disabled`/`nuclei-dry-runs`、`<data>/dictionaries`、`<data>/backups`、`<data>/restore-staging`。本包不拥有数据库连接或 goroutine 的关闭权，均随进程 ctx 退出。

## 不变量

1. **扫描只能经 `ScanService.Create` 创建**：REST、MCP、调度、批次都走同一条 `plan` → `planner.Plan` → 持久化 → `scheduler.WakeScan` 链路；绕过它会跳过范围校验、策略快照、估算确认和审计。
2. **入口范围与出站约束必须随任务快照下传**：`plan` 里的 `enforceEntryScope`/`enforceRuntimeBlocklist` 只做入口检查，`enforcementFor` 生成的 scope/egress 必须进入 stage/job 策略快照，执行器在发包前还会复核；只做其中一层会让越界目标进入队列。
3. **公共寻址是双形态但不完全统一**：项目/扫描/批次/流水线接受“纯数字序号或完整 id”，策略按“id 或 name”，调度与通知要求 `sched_`/`ntf_` 前缀 id 或数字序号。判错形态会落到 id 查询或 validation，不能假定所有入口行为一致。
4. **viewer 脱敏是传输层契约**：service 返回明文资产；REST/MCP 必须按角色调用 `MaskedAssets`/`MaskedObservations`，报告必须传 `WithSecretMasking()`；遗漏即造成 viewer 越权读。
5. **审计写入不得影响主流程**：`AuditService.Record` 无返回值、nil 安全、使用 `context.Background()` 写入，失败只记 warn；任何调用点不得因审计失败回滚业务。
6. **可选服务可能为 nil**：`Pipelines`/`Policies`/`Schedules`/`Batches`/`Monitor`/`Notifications`/`Proxies`/`Audit`/`CDNs`/`FalsePositives` 在 store 不支持时为空；传输层已做判空，新调用点必须同样处理。
7. **资产写入不走本层**：本包只读资产；唯一写入路径是 `NewEmitFactory` 返回的 merger 闭包。误在 service 里直接 upsert 会绕过范围/去重/观察记录。

## 依赖

- 出：`internal/core/asset`（项目/资产/查询/脱敏）、`internal/core/audit`、`internal/core/cdn`、`internal/core/fingerprint`；`internal/scanner/model`（store 契约与扫描记录）、`planner`、`scheduler`、`pipeline`、`policy`、`target`、`merger`、`count`、`worker`、`exec`（截图代理守卫）；`internal/discovery`（策略目录）、`internal/capability`（ASN、截图契约）、`internal/cronexpr`、`internal/netx`、`internal/notify`。外部库：`google/uuid`、`gopkg.in/yaml.v3`、`golang.org/x/mod/semver`、`modernc.org/sqlite`（系统备份）。
- 入：`cmd/xlens` 装配全部服务、注入适配器并启动调度/通知 goroutine；`internal/api` 与 `internal/mcp` 只通过 `*service.Services` 调用；`internal/scanner/scheduler` 的测试直接使用 `NewEmitFactory`/`NewQueryService` 做集成验证，`internal/storage` 的测试用 `service.DashboardStore` 做接口编译检查。
- 红线：`internal/service/**` 禁止 import `internal/adapter`；反向也禁止 adapter import service。本包当前不 import `internal/storage`，只依赖 store 接口；测试中 `internal/storage/mem` 是唯一例外。

## 失败模式与日志

- 创建扫描后唤醒失败：`slog.Warn("wake scan", "scan", ...)`，创建成功但调度不会立即被唤起，需等调度器 tick。
- 认证预检失败：网络错误被忽略；收到 401/403 时写 `auth_invalid` 事件并 `Warn("auth preflight: configured auth material looks rejected...")`。
- 调度触发失败：`Fire` 写 `last_error`，runner 记 `Warn("schedule fired with error")`；启动补跑和 30 秒 tick 的列表/触发错误记 `schedule list failed`/`schedule fire failed`。
- 通知投递失败：`Warn("notification delivery failed", "channel", ..., "kind", ...)`，单渠道失败不影响其他渠道；事件游标读写失败分别记录 `notify cursor read/write failed`；worker panic 被 recover 为 `notification worker panic`。
- 审计写入失败：`Warn("audit record failed", "action", ...)`，业务继续。
- 代理引用失效：`ResolveEffective` 回落到平台默认并 `Warn("project proxy unavailable...")`；代理池删除被项目引用时返回 validation。
- 系统备份/恢复：路径、大小、SQLite 头、`PRAGMA quick_check`、schema 版本任一失败即拒绝；恢复在启动前执行，失败会从自动 pre-restore 备份回滚。

## 测试

- 单元/契约测试：`idref_test.go`、`refseq_internal_test.go`（双寻址）、`auth_test.go`/`auth_preflight_test.go`（auth 与失效探测）、`batch_test.go`、`schedule_test.go`、`monitor_test.go`、`dashboard_test.go`、`diff_test.go`、`policy_test.go`、`pipeline_test.go`、`intel_test.go`、`report_test.go`、`notification_test.go`、`settings_test.go`（含代理池与运行配置）、`scan_proxy_test.go`、`scan_results_test.go`、`template_test.go`、`dictionary_test.go`、`poc_test.go`、`cdn_test.go`、`system_test.go`、`platform_parity_test.go`。
- 这些测试使用 `internal/storage/mem` 与 `httptest`，不依赖真实网络或外部 PD 二进制；`system_test.go` 会创建临时 SQLite 文件。扫描全链路的端到端覆盖在 `cmd/xlens/e2e_sqlite_test.go` 与 MCP e2e 测试中。
- 无直接单测的入口主要是 `ScanService.Restart/AppendStage`、`MonitorService` 的异常路径、`SystemService` 更新检查的非 200/超大响应路径；建议补错误分支与并发触发（runner + `RunNow`）测试。

## 已知限制与技术债

> 架构治理（W1–W5）已修复的项以 **✅ 已修复** 标注，保留记录以便追溯。

- **✅ 已修复（W1-A）**：`ScanService.Create` 现在通过 `store.CreateScanAggregate` 在**单个事务**里写 target set + scan + stages；中途失败不再留下不完整记录。
- **✅ 已修复（W1-B）**：`ScheduleService.Fire` 由 `scan_schedule_active` 部分唯一索引保证"每个调度同时只有一个非终态扫描"；并发触发会返回 `model.ErrScheduleAlreadyRunning`，不再各建一个。
- **✅ 已修复（W1-C）**：`ScreenshotService.path`、`NewEmitFactory` 已改为传调用方 ctx；`IntelMonitorService` 的通知 goroutine 改用 `context.WithoutCancel`。`AuditService.write` 的分离写入是**有意为之**（nolint 标注）。
- **✅ 已修复（W3/W4）**：本包已按域拆分为 `contract` / `platform` / `rules` / `project` / `intel` / `scan` / `orchestration` / `notify` 子包，根包只保留 `Services` 聚合与 `New` 装配。
- **✅ 已修复（W5）**：`internal/storage/mem` 手工内存替身已删除，测试改用 `internal/storage/storagetest`（真实 SQLite）。这一变更暴露并修复了 AI/graph/exec 测试从未创建被引用 project/scan 行的问题。
- `New` 不构造 `System`、`Fingerprints`、`Screenshots`、`Notifications`，它们由 `cmd/xlens` 补齐；任何嵌入方必须自行赋值，否则对应接口不可用。
- `kind=monitor` 的触发语义与 `cron` 相同（`nextFor` 只特判 `once`），差异计算完全在读取时由 `MonitorService` 完成。
- `IntelService.HighValueTargets` 对最多 1000 个 webapp 逐个调用 `TargetCard`（N+1 查询）；`TargetCard` 的子查询错误被吞掉，可能返回不完整卡片。
- `ScanService.Restart` 固定使用 `Preset: "normal"`，不保留原扫描的自定义 preset/override；注释称使用“当前策略”，实际是默认 preset。
- `AuditService` 注释称写入是 “fire-and-forget”，但 `Record`/`RecordEntry` 实际同步调用 `store.RecordAudit`；调用方只是拿不到错误、业务不会因审计失败而失败，请求仍会等待这次 DB 写入。
- `ValidationError` 注释写“HTTP 400/422”，但 `internal/api` 的 `mapError` 只映射 422。
- `CreateScanRequest.Strategy` 注释列出的策略为 `subdomain|web|network|full|tls`，实际 `internal/discovery` 还注册了 `vuln`；`Params` 注释只提 `max_rounds/max_jobs_per_stage`，实际还接受 `tags`、`severities`、`no_brute`、`dast`。
- `HighValueTargets` 注释提到“admin-ish paths”，但 `scoreTarget` 并未读取路径特征，实际分数只来自 findings、secrets、auth、端点与技术栈广度。
- `Services` 根包注释仍只描述 M4 的四个服务，已落后于当前聚合面（子包 README 已各自更新）。

## 延伸阅读

- 执行引擎：[planner](../scanner/planner/README.md)、[scheduler](../scanner/scheduler/README.md)、[merger](../scanner/merger/README.md)、[worker](../scanner/worker/README.md)。
- 持久化与仓储契约：[internal/storage](../storage/README.md)。
- 分层红线和包索引：[docs/module-map.md](../../docs/module-map.md)；传输层：[internal/api](../api/README.md)、[internal/mcp](../mcp/README.md)。
