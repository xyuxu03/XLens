# internal/storage — SQLite 持久化实现与仓储组合

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只负责 SQLite 读写、迁移与仓储组合；不得 import `internal/service`、`internal/api`、`internal/mcp` 或 `internal/adapter`。

## Summary

本包是 XLens 唯一的生产持久化实现，基于纯 Go 的 `modernc.org/sqlite`（ADR 0007）。它提供数据库打开与 PRAGMA 配置（`Connect`）、内嵌 SQL 迁移（`Migrate`），以及把 24 个仓储组合成一个门面的 `Store`（`NewStore`）。仓储覆盖项目与资产、扫描/阶段/作业队列、目标集、观察时间线、事件、stage 输出与游标、用户、MCP token、策略、流水线、调度、通知、审计、设置、代理、指纹、CDN 规则与误报抑制。AI 运行与洞察由独立的 `AIRepo` 承载，不进入扫描核心接口。

本包**不负责**业务编排、权限判断、扫描调度或资产去重策略，这些分别属于 `internal/service`、`internal/auth` 与 `internal/scanner/*`；仓储只执行调用方给出的语义。主链路中，planner 生成的数据经 `Store` 落库，scheduler/worker 通过 `JobRepo` 的租约接口取任务，merger 通过 `UpsertAsset`/`UpsertEdge` 写资产。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| db.go | `Connect` 打开 SQLite，`buildDSN` 注入 WAL/busy_timeout/foreign_keys/synchronous。 |
| migrate.go | `Migrate` 用 goose 执行内嵌迁移；时间与时区辅助、`immediateTx`。 |
| store.go | `Store` 组合全部仓储；编译期断言 asset/model/user/audit 接口。 |
| helpers.go | JSON/属性/字符串切片与通用 `collect` 解码辅助。 |
| project_repo.go | 项目 CRUD、scope/egress/config 更新、展示用 `seq`。 |
| asset_repo.go | 资产与边 upsert、查询、计数、标签增删、批量删除。 |
| scan_repo.go | Scan 与 Stage 的创建、状态/进度/反馈更新、查询与删除。 |
| batch_repo.go | 多目标扫描批次 `scan_batch` 的创建与分页查询。 |
| change_repo.go | 监控差异 `asset_change` 的幂等写入与按调度查询。 |
| job_repo.go | 持久作业队列：幂等入队、租约抢占、心跳、失败重试、过期回收。 |
| target_repo.go | 目标集与目标行的批量创建、追加、游标式读取。 |
| observation_repo.go | 观察时间线按唯一键 upsert，属性右覆盖合并。 |
| endpoint_repo.go | 端点按 `(project_id, method, url)` upsert，置信度/鉴权信号合并。 |
| event_repo.go | 扫描事件追加、按游标读取、全局事件流、保留期清理。 |
| output_repo.go | stage 强类型输出追加与按 stage 游标读取；`stage_cursor` upsert。 |
| dashboard_repo.go | 仪表盘全量聚合（资产/扫描/严重度/技术栈/日趋势）。 |
| user_repo.go | 账号 CRUD；`RegisterUser` 原子分配首个 `system_admin`。 |
| mcp_token_repo.go | MCP token 哈希、列表、撤销、最后使用时间与策略更新。 |
| pipeline_repo.go | 用户自定义流水线模板 CRUD。 |
| policy_repo.go | 项目级扫描策略定义 CRUD。 |
| schedule_repo.go | cron/一次性调度的 CRUD、到期查询与运行记录。 |
| notify_repo.go | 通知渠道 CRUD 与通知事件游标。 |
| audit_repo.go | 审计日志写入、过滤查询、计数与过期清理。 |
| settings_repo.go | 运行时设置 KV 覆盖层（yaml 回退）。 |
| proxy_repo.go | 出站代理池 CRUD。 |
| fingerprint_repo.go | 自定义指纹规则 CRUD（`fingerprint_rule`）。 |
| cdn_repo.go | 自定义 CDN 规则 CRUD（`cdn_rule`）。 |
| false_positive_repo.go | 漏洞误报抑制规则 CRUD（`finding_suppression`）。 |
| ai_repo.go | 可选 AI 运行与洞察的独立仓储（`ai_run`/`ai_insight`）。 |
| ai_repo_test.go | AI run/insight 存取与缓存查找测试。 |
| asset_write_test.go | 资产合并/写入语义测试。 |
| cdn_repo_test.go | CDN 规则 CRUD 与校验测试。 |
| dashboard_repo_test.go | 仪表盘聚合查询测试。 |
| policy_repo_test.go | 项目策略 CRUD 与名称冲突测试。 |
| integration_test.go | 真实 SQLite 文件上的迁移、序号、租约、事务与级联删除。 |

## 表结构与迁移

迁移文件位于 `migrations/`，由 `//go:embed migrations/*.sql` 编译进二进制，goose 按编号顺序执行。已发布的迁移只应追加、不应改写。

| 迁移 | 新增内容 |
|---|---|
| `0001_init.sql` | `project`、`asset`、`edge`、`endpoint`、`target_set`、`target`、`scan_policy`、`scan`、`scan_stage`、`job`、`observation`、`scan_event`、`stage_output`、`stage_cursor`、`xlens_user` |
| `0002_event_retention.sql` | `scan_event(created_at)` 索引 |
| `0003_job_policy.sql` | `job.policy` 阶段策略快照 |
| `0004_scan_seq.sql` | `scan.seq` 与唯一索引 |
| `0005_endpoint_from.sql` | `endpoint.from_url` |
| `0006_project_seq.sql` | `project.seq` 与唯一索引 |
| `0007_mcp_tokens.sql` | `xlens_mcp_token` |
| `0008_pipeline.sql` | `pipeline`、`scan.spec_snapshot`、`scan_stage.on_failure` |
| `0009_scan_schedule.sql` | `scan_schedule` |
| `0010_notification.sql` | `notification_channel`、`notification_state`（含 `notify` 初始游标） |
| `0011_audit_log.sql` | `xlens_audit_log` |
| `0012_endpoint_auth.sql` | `endpoint.auth_required` 与索引 |
| `0013_settings.sql` | `settings` KV |
| `0014_proxies.sql` | `proxy` |
| `0015_observation_scan_subject.sql` | `observation(scan_id, subject_type, subject_value)` 索引 |
| `0016_fingerprint_rule.sql` | `fingerprint_rule` |
| `0017_schedule_kind.sql` | `scan_schedule.kind`/`run_at` 与索引 |
| `0018_cdn_rule.sql` | `cdn_rule` |
| `0019_finding_suppression.sql` | `finding_suppression` |
| `0020_mcp_token_policy.sql` | `xlens_mcp_token.allowed_tools/expires_at/disabled` |
| `0021_fixed_recipe.sql` | `scan.execution_mode`、`scan_stage.ordinal` 与索引 |
| `0022_scan_batch.sql` | `scan_batch`、`scan.batch_id` 与索引 |
| `0023_asset_change.sql` | `scan.schedule_id`、`asset_change` 与索引 |
| `0024_ai_foundation.sql` | `ai_run`、`ai_insight` |

## 对外契约（Use this package）

### 打开与迁移

- `Connect(ctx, path string) (*sql.DB, error)`：`path` 为空直接报错；`:memory:` 使用共享缓存内存库；文件路径自动附加 `journal_mode(WAL)`、`busy_timeout(10000)`、`foreign_keys(1)`、`synchronous(NORMAL)`。连接池固定 `SetMaxOpenConns(8)`/`SetMaxIdleConns(8)`，`ConnMaxLifetime(0)`；`Ping` 超时 5 秒，失败会关闭连接。
- `Migrate(ctx, path string) error`：用同一 DSN 打开独立连接执行 goose `Up`，成功与否都关闭该连接。进程启动时先 `Migrate` 再 `Connect`；`Migrate` 返回的错误会包上 `migrate up`、`goose provider` 等上下文。

### 组合门面

- `NewStore(db *sql.DB) *Store`：构造 24 个仓储并嵌入同一个 `*sql.DB`；`Store` 本身无独立生命周期，`sql.DB` 由调用方关闭。
- `store.go` 中的编译期断言保证 `*Store` 满足 `asset.Store`、`asset.ProjectStore`、`asset.QueryStore`、`model.Store`、`model.BatchStore`、`model.ChangeStore`、`model.OutputStore`、`model.CursorStore`、`model.PipelineStore`、`model.PolicyStore`、`model.FalsePositiveStore`、`model.ScheduleStore`、`model.NotifyStore`、`user.MCPTokenStore`、`audit.Store`。`UserRepo` 的方法形状满足 `user.Store`，但 `store.go` 未写该断言；`AIRepo` 单独断言 `ai.Store`。

### 幂等与合并语义

- `UpsertAsset`/`UpsertEdge`：在 `BEGIN IMMEDIATE` 中先读后写。attrs 浅合并、调用方键胜出；tags 保序求并集；非空 `Source`/`SourceScanID` 覆盖；`first_seen` 保留，`last_seen` 刷新。唯一键分别是 `(project_id, type, value)` 与 `edge.id`。
- `UpsertEndpoint`：单条 `INSERT … ON CONFLICT (project_id, method, url) DO UPDATE`。`confidence` 按 `authoritative > candidate > weak` 保留高置信度；`auth_required` 一旦为真即粘滞；空 params/content_type/status_code/from_url 不覆盖已有值。
- `RecordObservation`：在 `BEGIN IMMEDIATE` 中按 `(scan_id, stage_id, subject_type, subject_value, state)` 查找，存在则合并 attrs 并刷新 `observed_at`/`capability`，否则插入。
- `EnqueueJob`：`ON CONFLICT (stage_id, dedup_key) DO NOTHING`，返回 `created bool`；`EnqueueJobs` 在一个 `BEGIN IMMEDIATE` 中逐条执行并返回新建数量。空 `dedup_key` 在 `JobRepo` 层面同样受唯一索引约束（schema 注释说明 scheduler 总会生成 key）。
- `SetSetting`、`SetStageCursor`、`SetNotifyCursor`：均为 `ON CONFLICT … DO UPDATE`；`UpsertAssetChanges` 使用 `INSERT OR IGNORE`，返回真正新增的行数。
- `CreateProject`/`CreateScan`/`CreateBatch`：用 `INSERT … SELECT COALESCE(MAX(seq),0)+1 … FROM <table>` 原子分配展示序号并回读。该聚合查询即使表为空也返回一行，因此正常路径总会插入；重复 id 会触发唯一约束错误。三者对 `RowsAffected()==0` 的处理不一致：`CreateProject`/`CreateScan` 返回 `nil`，`CreateBatch` 返回 `model.ErrConflict`，但该分支在正常 SQL 下几乎不可达，调用方不能把它当作幂等保证。

### 事务与租约边界

- `immediateTx` 在专用 `*sql.Conn` 上执行 `BEGIN IMMEDIATE`，成功才 `COMMIT`，失败用后台 context `ROLLBACK`；任何已打开的 `Rows` 必须在回调返回前关闭。
- `LeaseJob` 在一个 `immediateTx` 内选择最早的 queued 作业（只允许 `scan.status IN ('pending','running')`）、`attempt+1`、写入 lease owner/过期/心跳并回读；无作业返回 `model.ErrNotFound`。
- `EnqueueJobs`、`RequeueExpired`、`CreateTargetSet`、`AppendTargets`、`RegisterUser`、`UpsertAsset`、`UpsertEdge`、`RecordObservation`、`DeleteAssets` 使用 `immediateTx`。`AppendStageOutputs` 使用普通 `BeginTx`（延迟事务），是当前少数例外。

### 错误语义

- 通用读不到：`model.ErrNotFound`；唯一/约束冲突：`model.ErrConflict`；租约失效：`model.ErrLeaseLost`。`model.ErrInvalidState` 是上层扫描生命周期错误，本包不产生。`model.IsNotFound` 可判定前者。
- 账号仓储使用 `user.ErrNotFound`/`user.ErrConflict`；MCP token 使用 `user.ErrMCPTokenNotFound`。`isUniqueViolation` 只识别 SQLite 唯一约束错误。
- 写操作影响 0 行时，多数更新方法返回 `model.ErrNotFound`；创建方法对 `RowsAffected==0` 的映射不一致（`CreateProject`/`CreateScan` 返回 `nil`，`CreateBatch` 返回 `model.ErrConflict`），而重复 id 实际会先触发唯一约束错误。

## 状态与生命周期

运行期状态只有调用方持有的 `*sql.DB` 连接池与 `Store` 内的 24 个仓储指针；本包不启动 goroutine、不持有定时器。迁移以只读 `embed.FS` 存在于二进制中，不依赖外部 `.sql` 文件。数据库文件的创建、备份、关闭由 `cmd/xlens` 负责；本包没有 `Close` 方法。

## 不变量

1. Go 代码写入的时间列统一为 UTC 的 `RFC3339Nano` 文本（`formatTime`）；唯一例外是 `settings.updated_at`，由 SQLite `strftime('%Y-%m-%dT%H:%M:%fZ','now')` 生成（毫秒精度）。解析失败返回零值而不是报错（`parseTime`），因此损坏时间会静默退化。
2. JSON 列必须经过 `mustJSON`/`rawJSON`，nil 映射为 `{}` 或 `[]`，不能写入裸 `NULL` 到 `NOT NULL` 列。
3. 任何“读—合并—写”必须在 `immediateTx` 内完成，否则 SQLite 单写者模型下会丢失合并结果或触发 `SQLITE_BUSY`。
4. 迁移编号只能追加；已发布文件被改写会让不同版本二进制产生不同 schema。
5. `foreign_keys(1)` 是外键级联删除的前提；去掉 PRAGMA 会让 `DeleteProject`/`DeleteScan` 留下孤儿行。
6. 连接池上限 8 是长事务与并发 worker 的平衡点；调大前需确认 `busy_timeout` 仍足以覆盖写锁等待。

## 依赖

- 出：`internal/core/asset`、`internal/core/audit`、`internal/core/cdn`、`internal/core/fingerprint`、`internal/core/user`、`internal/scanner/model`、`internal/ai`。
- 入：`cmd/xlens` 负责 `Connect`/`Migrate`/`NewStore` 与注入；`internal/service` 通过 `model.Store`、`asset.*`、`user.*` 等接口消费；`internal/auth` 的测试使用 `storage/mem`，生产路径由 `cmd/xlens` 注入 `*Store`。
- 红线：`internal/api/**` 与 `internal/mcp/**` 不得 import 本包；`internal/service/**` 不得 import 具体适配器。当前源码未发现违例。

## 失败模式与日志

本包不写日志。典型失败包括：迁移失败（goose 错误向上返回，进程应退出）、唯一约束冲突（原始 SQLite 错误或映射后的 `ErrConflict`）、写锁等待超过 10 秒（`SQLITE_BUSY`）、外键失败（项目/扫描引用不存在）。排查线索优先看调用方日志中的错误链与 `internal/service` 的请求上下文；本包没有 scan event 或 slog 键。

## 测试

- `asset_write_test.go`、`cdn_repo_test.go`、`dashboard_repo_test.go`、`policy_repo_test.go`、`ai_repo_test.go`：各仓储的合并/查询行为。
- `integration_test.go`：真实 SQLite 文件上的迁移、扫描序号、租约、事务与级联删除，是最接近生产路径的测试。
- 无直接测试的部分：`Migrate` 的失败分支、`Connect` 的非法路径与 PRAGMA 生效、并发压力下的 `SQLITE_BUSY`；建议补这些边界。

## 已知限制与技术债

- `db.go` 注释说写事务见 `sqlx.go`，但仓库中不存在该文件，实际实现是 `migrate.go` 的 `immediateTx`；属于注释漂移。
- `internal/scanner/model/store.go` 的 `Store` 注释仍写 “storage (PostgreSQL)”，与 ADR 0007 的 SQLite 单引擎现状矛盾。
- `DashboardRepo`、`FingerprintRepo`、`AIRepo` 的方法没有进入 `model.Store`，服务层通过包内局部接口消费；这使 `storage/mem` 无法覆盖这些能力。
- 部分迁移的 Down 只删索引、保留列（如 `0004`、`0005`、`0012`、`0022`、`0023`），回滚不是 schema 完全还原。
- `project_repo.go` 注释称重复 id 是 “idempotent create”，但 `INSERT … SELECT` 在 id 重复时会触发唯一约束错误；`RowsAffected==0` 的 `nil` 分支实际几乎不可达，注释与实现不符。
- 事件与审计的清理依赖上层 janitor（`PruneEvents`/`PruneAudit`），本包不自动调度。

## 延伸阅读

- [internal/storage/mem](../storage/mem/README.md)：内存实现与缺失能力。
- [internal/auth](../auth/README.md)：账号与 MCP token 如何使用本包。
- [docs/module-map.md](../../docs/module-map.md)：分层与 depguard 红线。
- [README.md](../../README.md)：仓库总览。
