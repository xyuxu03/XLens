# XLens 交付前问题修复记录

- 修复日期：2026-11-16
- 对应报告：`XLENS_PRE_RELEASE_AUDIT.md`
- 基线：`0903d0cf` 及审计报告 XL-001 至 XL-053
- 说明：原报告保留为审计历史；本文件记录修复实现与验证。外部真实模型、第三方 ICP/GitHub/NVD 和公网目标不在本地验证中调用，相关实现由单元/集成测试覆盖。

## 1. 修复总览

| 范围 | 结果 |
|---|---|
| P0/P1/P2/P3 共 53 项 | 已逐项实施代码、配置、前端或部署修复 |
| 数据库 | 新增 0031–0034 迁移；从版本 30 升级及重复迁移测试通过 |
| 前端 | 类型检查、Vitest、Oxlint、ESLint、生产构建通过 |
| 后端 | 全仓 `go test ./...` 通过；最终 Race 结果见交付时测试日志 |
| 敏感文件 | 当前配置、DB、WAL/SHM、auth-secret 权限均为 0600；未修改其内容 |

回归中额外修复了完整指纹库在 Race 插桩下索引构建超时的问题：以线性构建的 UTF-8 字节 Aho-Corasick 索引替换原通用 rune 索引，保持匹配及置信度语义不变；`core/fingerprint` 普通测试和 Race 均通过。

## 2. 逐项修复映射

| 编号 | 修复结果与主要证据 |
|---|---|
| XL-001 | `dead` Job 在 DAG/Recipe 中均使阶段失败，进度新增 dead；`scheduler/integrity_test.go` 验证唯一 dead 不再形成 completed。 |
| XL-002 | Worker 心跳任何续租失败都会取消执行 Context；`worker/lease_integrity_test.go` 验证旧执行器收到 cancellation。 |
| XL-003 | Chat 消息、Run、Action 绑定用户和项目；旧无归属数据隔离；secret 工具结果不返回明文；项目删除清理 scoped transcript。 |
| XL-004 | `ai/redact.go` 统一处理认证字段、Cookie、URL userinfo/query、JWT、私钥及 secret；模型只收到脱敏证据。 |
| XL-005 | Chat 写工具进入服务端 proposed Action，审批绑定参数、项目和所有者；未批准无扫描/计划副作用。 |
| XL-006 | 新增 AI Workbench：资产分析、Run/Insight、Assist 审批、JS 分析和 Candidate 状态；聊天待审批会联动刷新。 |
| XL-007 | 批次在落库前逐目标 Estimate，超预算返回 202 与 estimates；确认前不创建 Batch/Scan；前端展示并显式确认。 |
| XL-008 | AI 模型 Transport 默认拒绝私网/回环/link-local/metadata、环境代理和重定向；`allow_private` 是受控显式开关。 |
| XL-009 | 所有 AI Run 注册取消函数；完成前检查最新状态，存储 CAS 阻止 cancelled → completed。 |
| XL-010 | Candidate 写入和缓存重放错误向上传播；JS 持久化与 Run 状态使用事务，不再静默成功。 |
| XL-011 | `useCapabilities` 统一 viewer/admin/system_admin 能力；路由和主要写操作按角色隐藏/禁用，后端仍强制校验。 |
| XL-012 | 项目删除通过 `WithDeleteCleanup` 同步清理截图目录，严格校验项目 ID、路径边界和 symlink。 |
| XL-013 | 普通 HTTP 请求统一 2 MiB body 限制，超限时返回 413；配置读/头部/空闲超时，SSE 不受全局 WriteTimeout 影响。 |
| XL-014 | 程序创建的配置、DB、备份、恢复暂存文件使用 0600；启动检查既有敏感文件权限；当前实际文件已调整为 0600。 |
| XL-015 | 任务搜索/策略下沉后端；资产导出完整分页且失败中止；项目任务统计使用 `with_total`。 |
| XL-016 | 新增 backup/restore、systemd、部署/备份恢复手册、根 CI、模块地图；CLI 演练覆盖 migrate → backup → restore。 |
| XL-017 | Oxlint 与 ESLint 均 0 error/0 warning；类型检查、测试和生产构建通过。 |
| XL-018 | `netx` 在 resolver/DialContext 校验实际 IP，并复核 RemoteAddr；HTTP/CONNECT/redirect、TLS、naabu、fingerprintx、认证预检和截图均接入。 |
| XL-019 | 每次 Job lease 使用随机 token；MarkRunning/Heartbeat/Complete/Fail 全按 token 校验；同 owner 旧 attempt 无法修改新租约。 |
| XL-020 | `stage_output` 增加 job/producer 幂等键，重试和新 attempt 不重复写入；写入前校验当前 lease，旧生产者被拒绝。 |
| XL-021 | Scan 增加短生命周期 scheduler DB 租约，Run 与 lifecycle 共用，跨进程互斥并支持过期接管。 |
| XL-022 | Optional 只放宽失败传播，不再提前消费；feedback 向后继阶段传播 generation，游标保留以消费增量。 |
| XL-023 | DNS 传播 emit/取消/resolver 错误；naabu/katana 优先处理取消；fingerprintx 将输出错误与普通识别失败分离。 |
| XL-024 | 必需无执行器阶段明确失败；阶段 retry 转为 Job max_attempts；capability 级配置作为 queue fallback。 |
| XL-025 | terminal Scan 拒绝 AppendStage；Retry 沿依赖图恢复被级联取消且尚无 Job 的下游。 |
| XL-026 | Graph relation target 复用 scope/egress 过滤；relation 资产和边写错误向 Job 返回。 |
| XL-027 | scoped Chat 固定服务端项目；scan/schedule/list_projects 按边界过滤，模型参数不能覆盖绑定项目。 |
| XL-028 | API Key 绑定 scheme/host/effective-port；origin 改变时不复用旧 Key，必须重新输入。 |
| XL-029 | Insight 缓存加入 singleflight 和冲突后重读；唯一键包含 project；缓存哈希基于未截断原始输入。 |
| XL-030 | Chat 限制消息、历史、整轮输入和 Token；Assist 无 provider usage 时使用估算并记录来源。 |
| XL-031 | Project/Scan/Stage/Policy/Proxy/Notification 使用脱敏响应；viewer 无法读取认证材料；日志和审计不记录代理 userinfo。 |
| XL-032 | 用户增加 session_version；禁用、降权、改密后 access/refresh 即时失效，REST/MCP 共用检查。 |
| XL-033 | 数据目录跨平台实例锁防止多控制面；首启配置 O_EXCL 原子创建，避免 token 覆盖。 |
| XL-034 | 项目活动检查、通知解绑和条件删除位于同一 BEGIN IMMEDIATE；与扫描创建写锁串行。 |
| XL-035 | runtime Background 统一截图、认证预检、AI Assist、WPS、同步等任务；ICP 实现 Recover/Shutdown，关库前等待。 |
| XL-036 | 非 loopback 且无静态 token/账号系统时拒绝启动；宽松模式不自动暴露公网。 |
| XL-037 | SQLite DSN 合并并覆盖必要 PRAGMA；连接后验证 foreign_keys、busy_timeout、synchronous 和 WAL。 |
| XL-038 | 日志轮转失败恢复可写状态、返回错误并写 stderr，不再向关闭文件报告成功。 |
| XL-039 | Schedule 使用 run_count/next_run CAS claim；通知按 event/channel/type 持久化 ACK，失败不推进游标。 |
| XL-040 | 列表 limit/offset、状态/时间/布尔查询校验；重复项目 409；内部错误不直接泄露详细文本。 |
| XL-041 | Katana 页面/结果/JS/表单/body 配置、capability timeout/max attempts、default_preset 均接入运行路径。 |
| XL-042 | AI Run/Action 版本 CAS；Insight+Run 事务；启动按类型恢复或 interrupted；审批只有一个消费者。 |
| XL-043 | Candidate URL 规范化、非法枚举 fail-closed、observation 保留历史；晋升区分同证据和独立复现。 |
| XL-044 | `xlens user` 在首次 Parse 前注册公共 flags；登录限流使用真实 `userName` 与兼容字段。 |
| XL-045 | `/health` 与 `/health/ready` 分离；就绪检查 DB/scheduler；监听错误统一清理，Shutdown 不伪报成功。 |
| XL-046 | 通知和模板同步复用安全 Transport，逐 DNS/重定向校验；受控私网通知必须显式提供规则。 |
| XL-047 | 首注册事务内已有 system_admin 时直接关闭注册；并发测试仅允许一个账号。 |
| XL-048 | 自动截图记录失败；全部失败返回聚合错误，不再返回无告警的成功。 |
| XL-049 | ICP 两个 CSV 导出中和公式前缀，覆盖空白、控制字符和 BOM。 |
| XL-050 | 漏洞参考和模板链接通过 `safeHttpUrl` 仅允许 HTTP/HTTPS，其他协议显示纯文本。 |
| XL-051 | 规则模板在创建目录前逐级 Lstat 拒绝 symlink，外部目录/文件不得新增。 |
| XL-052 | Target 随 Scan 进入 expanded/done；完成事件先读取最终聚合；completion hook 纳入 runtime 管理。 |
| XL-053 | `search_assets` 返回真实 total/has_more；Chat 轮次耗尽返回 max_turns_exceeded，不再空答案 completed。 |

## 3. 新增与扩展测试

- 扫描：`dead` 误完成、Lease 丢失取消、输出跨 attempt 幂等、scheduler 跨进程互斥、阶段 Retry、terminal Append、旧 DAG feedback 去重。
- 出网：受控 DNS 到 loopback、RemoteAddr 复核、HTTP/CONNECT、重定向、naabu/TLS/fingerprint、认证 preflight。
- AI：用户/项目隔离、审批所有权及并发、SSRF、API Key origin、证据脱敏、取消、恢复、缓存、完整哈希、Candidate 事务/历史、Token 预算。
- 认证/API：凭据哨兵、session 撤销、首注册并发、项目删除竞态、分页和 400/409/413、登录限流、CSV。
- 前端：AI API 契约、角色能力、完整资产分页、URL 协议、任务后端筛选。
- 运维：实例锁、配置原子创建、权限、日志故障、备份恢复、从迁移版本 30 升级及重复迁移。

## 4. 验证边界

修复不依赖 README 或 HTTP 200 作为功能证明。真实外部模型、第三方在线服务、公网扫描和跨操作系统人工 UI 检查没有在本机执行；这些保留为部署后的环境验证项，不能据此声称第三方服务始终可用。
