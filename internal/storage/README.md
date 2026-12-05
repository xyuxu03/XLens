# internal/storage — PostgreSQL 持久化实现与仓储组合

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只负责 PostgreSQL 读写、迁移与仓储组合；不得 import `internal/service`、`internal/api`、`internal/mcp` 或 `internal/adapter`。

## Summary

本包是 XLens 唯一的生产持久化实现，基于 `database/sql` + 纯 Go 的
`github.com/jackc/pgx/v5/stdlib`。PostgreSQL 是唯一数据库；不引入 Redis，
没有 SQLite 运行模式，也不存在 SQLite 导入路径。

关键入口：
- `Connect` / `ConnectWithOptions` 打开有界连接池，校验可写（拒绝只读副本）；
- `Migrate` 用 goose 执行内嵌在 `migrations_pg/` 的 PostgreSQL schema；
- `Backup` / `RestoreOffline` 通过参数数组调用 `pg_dump` / `pg_restore`，
  带超时与明确错误；DSN 密码通过 `PGPASSWORD` 传递（不进入 argv、不写
  临时密码文件），stderr 在返回前脱敏原始/URL 编码密码；
- `NewStore` 把仓储组合成单一门面。

仓储覆盖项目与资产、扫描/阶段/作业队列、目标集、观察时间线、事件、
stage 输出与游标、用户、MCP token、策略、调度、通知、审计、设置、
代理、指纹、CDN 规则、误报抑制、ICP 备案、情报监控、页面监控、敏感规则
与字典词条（固定三类）。

本包**不负责**业务编排、权限判断、扫描调度或资产去重策略，这些分别属于
`internal/service`、`internal/auth` 与 `internal/scanner/*`；仓储只执行调用方
给出的语义。

## 设计要点

### 占位符
仓储 SQL 直接使用 PostgreSQL 原生的 `$1, $2, ...` 占位符；动态 builder
通过 `itoa(len(args))` 维护连续编号（同一占位符可在多个子句中复用）。
连接使用 `github.com/jackc/pgx/v5/stdlib` 注册的标准 `pgx` 驱动，不再有
`?`→`$n` 的驱动包装。

### 类型策略（原生 PostgreSQL）
- JSON 文档/字符串数组：`JSONB`（属性过滤用 `->>`、`jsonb_array_elements_text`，
  子串匹配用 `strpos`；不再提供历史兼容函数）；
- 时间戳：`TIMESTAMPTZ`（绝对时刻；Go 侧仍以 `time.Time` 读写，`parseTime`
  归一化为 UTC，API JSON 时间输出保持 `Z` 结尾的 RFC3339Nano）；
- 布尔标志：`BOOLEAN`（绑定真实 `bool`，不再是 `INTEGER 0/1`）；
- 计数：`BIGINT`；事件/输出自增 id：`BIGSERIAL`；
- 二进制：`BYTEA`。

### 并发与租约
- `job` 抢占：`SELECT ... FOR UPDATE OF j SKIP LOCKED` + 同事务 UPDATE；
- `RequeueExpired`：锁定过期行 `FOR UPDATE SKIP LOCKED` 后逐行 requeue/dead；
- 展示序号 `seq`：每个表独立 PostgreSQL sequence（`nextval`）；
- 首个账号注册：`pg_advisory_xact_lock` 串行化；
- 项目删除与扫描创建：项目行 `FOR UPDATE` 与 FK `KEY SHARE` 锁实现线性化；
- 调度 CAS：`next_run_at IS NOT DISTINCT FROM ?`。

### 错误映射
`*pgconn.PgError` 的 SQLSTATE 映射到稳定 sentinel：
`23505`（unique）→ `ErrConflict` / `ErrScheduleAlreadyRunning`（按索引名），
`23503`（foreign key）→ `ErrNotFound`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| db.go | `Connect`/`ConnectWithOptions`、健康检查、`pg_dump`/`pg_restore` 备份恢复、SQLSTATE 映射。 |
| migrate.go | goose PostgreSQL 迁移、时间/JSON 辅助、`withTx`。 |
| migrations_pg/0001_init.sql | 当前完整 PostgreSQL schema（JSONB/TIMESTAMPTZ/BOOLEAN）。 |
| migrations_pg/0002_pagewatch.sql | page_watch/page_observation/content_blob/finding_triage。 |
| migrations_pg/0003_sensitive_rules.sql | sensitive_rule/sensitive_rule_override + finding_triage asset FK。 |
| migrations_pg/0004_page_watch_automation.sql | page_watch 自动化列（next_run_at/active_scan_id/last_error/last_attempt_at/consecutive_failures）+ due/active 索引。 |
| migrations_pg/0005_drop_legacy_ai.sql | 删除历史 AI 表；历史数据不恢复。 |
| migrations_pg/0006_ai_workflows.sql | 新增 `ai_workflow_run/action/insight`（保留为迁移历史；已被 0008 撤销）。 |
| migrations_pg/0007_dictionaries.sql | 固定三类字典的词条表 `dictionary_entry`（UNIQUE(name,kind,value)）与种子状态 `dictionary_state`。 |
| migrations_pg/0008_drop_ai_workflows.sql | 按 FK 安全顺序删除 `ai_workflow_insight/action/run` 三表，并删除 `settings` 中的 `ai.runtime` 行；数据不恢复。 |
| dictionary_repo.go | 字典词条：去重追加（事务内分块 `ON CONFLICT DO NOTHING`）、分页/搜索、按 id/全量删除、种子状态读写。 |
| store.go | `Store` 组合全部仓储；编译期接口断言。 |
| helpers.go | JSON/属性/字符串切片与通用 `collect` 解码辅助。 |
| project_repo.go | 项目 CRUD、scope/egress/config 更新、展示用 `seq`。 |
| asset_repo.go | 资产与边 upsert、查询、计数、标签增删、批量删除。 |
| scan_repo.go | Scan 与 Stage 的创建、状态/进度更新、查询与删除。 |
| batch_repo.go | 多目标扫描批次 `scan_batch` 的创建与分页查询。 |
| change_repo.go | 监控差异 `asset_change` 的幂等写入与按调度查询。 |
| job_repo.go | 持久作业队列：幂等入队、SKIP LOCKED 租约、心跳、重试、过期回收。 |
| target_repo.go | 目标集与目标行的批量创建、追加、游标式读取。 |
| observation_repo.go | 观察时间线按唯一键 upsert，属性右覆盖合并。 |
| endpoint_repo.go | 端点按 `(project_id, method, url)` upsert，置信度/鉴权信号合并。 |
| event_repo.go | 扫描事件追加（`RETURNING seq`）、游标读取、全局事件流、保留期清理。 |
| output_repo.go | stage 强类型输出追加与按 stage 游标读取；`stage_cursor` upsert。 |
| finding_repo.go | 共享 `content_blob` 内容寻址存储与保留期清理。 |
| dashboard_repo.go | 仪表盘全量聚合（资产/扫描/严重度/技术栈/日趋势）。 |
| user_repo.go | 账号 CRUD；`RegisterUser` 以 advisory lock 原子分配首个 `system_admin`。 |
| mcp_token_repo.go | MCP token 哈希、列表、撤销、最后使用时间与策略更新。 |
| policy_repo.go | 项目级扫描策略定义 CRUD。 |
| schedule_repo.go | cron/一次性调度的 CRUD、到期查询与运行记录。 |
| notify_repo.go | 通知渠道 CRUD 与通知事件游标。 |
| audit_repo.go | 审计日志写入、过滤查询、计数与过期清理。 |
| settings_repo.go | 运行时设置 KV 覆盖层（yaml 回退）。 |
| proxy_repo.go | 出站代理池 CRUD。 |
| fingerprint_repo.go | 自定义指纹规则 CRUD（`fingerprint_rule`）。 |
| cdn_repo.go | 自定义 CDN 规则 CRUD（`cdn_rule`）。 |
| false_positive_repo.go | 漏洞误报抑制规则 CRUD（`finding_suppression`）。 |
| icp_repo.go | ICP 备案任务/结果与缓存读写。 |
| intel_monitor_repo.go | GitHub/CVE 情报监控的持久化。 |
| pagewatch_repo.go | 页面监控、观测历史、共享正文 blob 与通用 finding triage。 |
| sensitive_repo.go | 用户自定义敏感规则与项目级启停覆盖。 |
| finding_repo.go | 通用 finding triage 状态读写。 |
| storagetest/storagetest.go | 每个测试独立 PostgreSQL schema；仓库根 `.xlens-test-dsn` 缺失时显式 skip。 |

## 对外契约（Use this package）

### 打开与迁移

- `Connect(ctx, dsn string) (*sql.DB, error)` / `ConnectWithOptions`：DSN 必须是
  PostgreSQL 连接串；空值或非 PostgreSQL 形式（含历史 SQLite 文件路径）直接报错。
  默认池 16/8，
  `ConnMaxLifetime=30m`，`Ping` 5 秒超时；启动时执行
  `SELECT 1` 与 `pg_is_in_recovery()`，只读副本拒绝启动。
- `Migrate(ctx, dsn string) error`：用原始 `pgx` 驱动执行
  `migrations_pg/` 的 goose `Up`；迁移文件同样使用原生 `$n` 占位符。
- 生产启动顺序：`ConnectWithOptions` → `Migrate`；两者失败都直接退出，
  不会以“半连接”状态提供服务。

### 组合门面

- `NewStore(db *sql.DB) *Store`：构造全部仓储并共享同一个 `*sql.DB`；
  `Store` 无独立生命周期，`sql.DB` 由调用方关闭。
- `store.go` 的组合覆盖 core/asset、core/audit、core/user 与 scanner model
  的存储接口（测试中以接口断言核对）。

### 发现批量写入（emit 微批的事务边界）

- `(*Store).WriteFindingBatch(ctx, blobs, assets, edges, endpoints, observations, events)`
  是 emit 微批的落库面：**一个 flush = 一个 PostgreSQL 事务**，代替
  “每 Finding 若干个独立事务”。顺序固定为 content_blob → 资产 → 边 →
  端点 → observation → scan_event；证据先于引用它的资产写入且同事务提交，
  观察者要么同时看到两者、要么都看不到（不存在“资产成功而证据缺失”）。
- 行级 upsert 复用单条路径的同一事务函数（`upsertAssetTx`/`upsertEdgeTx`/
  `recordObservationTx`/`upsertEndpointTx`/`appendEventTx`/`putContentBlob`）：
  合并语义、唯一约束、`first_seen`/`last_seen`、事件 `seq`（BIGSERIAL，
  按插入顺序全局单调）与单条路径完全一致；批内重复主体已由
  `merger.PrepareBatch` 合并成一个 upsert。
- 任一语句失败整体回滚，绝不产生半批状态；重跑的作业以幂等 upsert 收敛到
  相同终态。事件与资产同事务意味着：与旧的逐条路径“事件写失败被忽略”不同，
  批量路径里事件失败也会使整个 flush 失败——宁可重试也不接受半可见的批。

### 幂等与合并语义

- `UpsertAsset`/`UpsertEdge`：事务内先读后写；attrs 浅合并、调用方键胜出；
  tags 保序求并集；非空 `Source`/`SourceScanID` 覆盖；`first_seen` 保留，
  `last_seen` 刷新。
- `UpsertEndpoint`：`INSERT … ON CONFLICT (project_id, method, url) DO UPDATE`；
  置信度、鉴权信号、空字段的合并规则保持不变。
- `RecordObservation`：按唯一键查找后合并 attrs 并刷新时间。
- `EnqueueJob`：`ON CONFLICT (stage_id, dedup_key) DO NOTHING`；批量入队在
  一个事务内执行。
- `SetSetting`、`SetStageCursor`、`SetNotifyCursor`：`ON CONFLICT … DO UPDATE`；
  `UpsertAssetChanges`/`UpsertResults` 使用 `ON CONFLICT DO NOTHING`。
- 展示序号 `CreateProject`/`CreateScan`/`CreateBatch`/`CreateSchedule` 等：
  `INSERT … VALUES (nextval('<table>_seq_num'), …)`，并发安全且无需表级锁。

### 事务与租约边界

- `withTx` 使用 `database/sql` 的 `BeginTx`。需要串行的路径显式加行锁：
  - `LeaseJob`：`SELECT … FOR UPDATE OF j SKIP LOCKED`；
  - `RequeueExpired`：`FOR UPDATE SKIP LOCKED` 后逐行 requeue/dead；
  - `RegisterUser`：`pg_advisory_xact_lock`；
  - `DeleteProjectAtomic`：项目行 `FOR UPDATE`，与创建扫描的 FK
    `KEY SHARE` 锁线性化。
- 租约 CAS 使用 `lease_expires_at` 的 `TIMESTAMPTZ` 时刻比较；调度 CAS
  使用 `next_run_at IS NOT DISTINCT FROM $n` 处理 NULL。

### 错误语义

- 通用读不到：`model.ErrNotFound`；唯一冲突：`model.ErrConflict`；
  租约失效：`model.ErrLeaseLost`。
- `isUniqueViolation` / `isForeignKeyViolation` 读取 `*pgconn.PgError` 的
  SQLSTATE（23505 / 23503）；调度并发冲突按索引名
  `scan_schedule_active` 映射为 `model.ErrScheduleAlreadyRunning`。

## 状态与生命周期

运行期状态只有调用方持有的 `*sql.DB` 连接池与 `Store` 内的仓储指针；本包
不启动 goroutine、不持有定时器。迁移以只读 `embed.FS` 存在于二进制中。
本地文件的备份/恢复由 `cmd/xlens` 调用本包的 `pg_dump`/`pg_restore`
包装完成；数据库连接由 `cmd/xlens` 关闭。

## 不变量

1. 时间列统一为 `TIMESTAMPTZ`（`formatTime` 写 UTC RFC3339Nano 文本参数，
   PostgreSQL 解析为绝对时刻；`parseTime` 读回并归一化为 UTC）。排序与范围
   比较按真实时间进行。
2. JSON 列必须经过 `mustJSON`/`rawJSON`；字符串参数以文本格式交给 PostgreSQL
   解析为 JSONB，读取时仍解码为 `[]byte`/`json.RawMessage`。
3. 需要“读—合并—写”的路径必须在 `withTx` 内完成；并发正确性由行锁/
   唯一索引/序列保证，而不是单写者假设。
4. `migrations_pg/` 只追加新文件；已发布迁移不得改写。
5. 外键级联删除依赖 PostgreSQL FK，不允许关闭约束。
6. 连接池上限、`ConnMaxLifetime` 由 `database.*` 配置控制；不要无限放大。

## 依赖

- 出：`internal/core/asset`、`internal/core/audit`、`internal/core/cdn`、
  `internal/core/fingerprint`、`internal/core/user`、`internal/scanner/model`。
- 入：`cmd/xlens` 负责 `ConnectWithOptions`/`Migrate`/`NewStore`；
  `internal/service` 通过接口消费；`internal/auth` 的测试使用本包。
- 驱动：`github.com/jackc/pgx/v5/stdlib`（纯 Go，无 cgo）。

## 失败模式与日志

本包不写日志。典型失败：DSN 为空/非 PostgreSQL、连接失败、只读副本、
迁移失败（goose 错误链向上返回）、唯一/外键冲突、租约失效、
`pg_dump`/`pg_restore` 超时或非零退出。外部命令错误包含截断后的 stderr，
不包含 DSN。

## 测试

- 集成：`integration_test.go`、`*_repo_test.go`、`migration_integrity_test.go`、
  `runtime_integrity_test.go`，每个测试通过 `storagetest` 创建独立 schema。
- 需要仓库根 `.xlens-test-dsn`（`make test-pg TEST_DSN=...` 写入）；缺失时显式 `t.Skip`，不会伪造通过。
- 备份测试额外要求 `pg_dump`/`pg_restore` 在 PATH 中，否则跳过。

## 已知限制与技术债

- `migrations_pg/` 在当前发布前直接维护为原生类型；发布后只追加新文件。
- 事件/审计清理依赖上层 janitor（`PruneEvents`/`PruneAudit`），本包不自动调度。
- PostgreSQL `TIMESTAMPTZ` 精度为微秒；调用方若要求纳秒级精确回比，需先截断。

## 延伸阅读

- [internal/auth](../auth/README.md)：账号与 MCP token 如何使用本包。
- [docs/module-map.md](../../docs/module-map.md)：分层与 depguard 红线。
- [README.md](../../README.md)：仓库总览。
