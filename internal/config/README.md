# internal/config — 配置结构、默认值、YAML 加载与校验

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只做“读配置”，不解析目录、不连数据库、不启动服务。

## Summary

本包定义进程配置的完整结构（`Config` 及其子结构），按“内置默认值 → YAML 文件”的顺序
合并，做启动期校验，并提供占用默认值的兜底逻辑与首次运行配置生成。它不负责
命令行 flag（`cmd/xlens` 处理 `--data-dir`），也不负责把配置翻译成适配器参数
（`cmd/xlens` 的 `buildExecutors`）。最重要的入口是 `Load`、`EngineConfig.For` 和
`WriteDefault`；本包不在扫描主链路上。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| config.go | `Config` 及全部子结构、`defaults()`、`Load`、`validate`、`EngineConfig.For` |
| generate.go | `GenerateToken` 与首次运行 `WriteDefault`（含带注释的 YAML 模板） |
| config_test.go | 默认值、文件覆盖、校验拒绝 |


## 对外契约（Use this package）

| 入口 | 行为与语义 |
|---|---|
| `Load(path string) (*Config, error)` | `path` 为空时只加载默认值；非空时叠加 YAML（YAML 覆盖默认值）。任何阶段失败都返回带上下文的错误（`load defaults:` / `load <path>:` / `unmarshal:`），校验失败返回具体字段错误 |
| `(*EngineConfig).For(capability string) CapabilityConfig` | 查 `Capabilities[capability]`；其中为 0 的 `Concurrency` / `Timeout` / `MaxAttempts` 分别用 `DefaultConcurrency`、`DefaultTimeout`、`DefaultMaxAttempts` 补齐；未配置的能力返回全默认值。不会修改接收者 |
| `GenerateToken() (string, error)` | 用 `crypto/rand` 生成 24 字节并编码为 hex 的 token |
| `WriteDefault(path string) (token string, err error)` | 生成新 token 并以 `O_CREATE|O_EXCL` 原子创建首次运行 YAML（目录 0750、文件 0600，写后 fsync）。目标已存在时返回 OS 错误，不覆盖；写失败清理不完整文件 |

关键默认值（`defaults()`）：`listen=127.0.0.1:8080`、`log.level=info`、`log.format=text`、
`database.host=""`、`database.port=5432`、`database.sslmode=disable`（结构化字段在 `Configured()` 为真时自动生成 DSN；也可直接给 `database.dsn`）、`database.max_open_conns=16`、`database.max_idle_conns=8`、`database.conn_max_lifetime=30m`、`events.retention_days=30`、`engine.default_concurrency=8`、`engine.default_timeout=15m`、
`engine.default_max_attempts=3`、`policy.default_preset=normal`、`adapters.nuclei.restrict_local_network=true`、
`adapters.katana.known_files=all`、`adapters.katana.max_pages/max_results=2000`、
`adapters.katana.max_body_bytes=8 MiB`、`auth.access_ttl=2h`、`auth.refresh_ttl=168h`、
`adapters.subfinder.sources=[]`（被动子域源是显式 opt-in，空列表跳过被动枚举）。
HTTP 认证门禁是运行期设置，不进入配置文件。

`validate()` 的硬性约束：`listen` 非空；`events.retention_days >= 0`；`engine.default_concurrency >= 1`；
`engine.default_max_attempts >= 1`；`policy.default_preset` 非空；所有 `engine.rate.*` 与
`engine.capabilities.<name>.concurrency` 不得为负。

## 状态与生命周期

本包无运行期状态，也不起 goroutine。`Load` 每次返回新的 `*Config`；`defaults()` 每次构造新
map，避免调用方改动污染后续加载。`WriteDefault` 是唯一写文件的入口，只用于首次启动。

## 不变量

1. `defaults()` 的键必须与 `Config` 各字段的 `koanf` tag 对齐，且与 generate.go 中
   `defaultTemplate` 的注释项保持同步；任一处漂移会让“文档里的键”实际无效。
2. `Load` 的合并顺序不得调整：YAML 必须覆盖内置默认值。
3. `Engine.For` 只补齐零值，不得覆盖显式配置（包括显式设为 1 的并发）。
4. `WriteDefault` 必须使用 `O_EXCL` 原子创建，禁止 Stat-后写入或覆盖已有配置；并发首启只能产生一个磁盘 token。

## 依赖

- 出：无 internal 依赖；使用 `github.com/knadh/koanf`（v2 + confmap/file provider + yaml parser）。
- 入：`cmd/xlens`（`boot` 加载/生成配置）、`internal/api`（`HTTPAuthGate` 启动/首次请求时从设置表读取运行期开关并缓存）。
- 红线：不应 import `internal/storage`、`internal/dirs` 或任何 adapter，保持纯配置层。

## 失败模式与日志

本包不写日志，全部通过 `error` 返回。典型失败：YAML 语法错误（`load <path>:`）、类型不匹配
（`unmarshal:`）、必填项缺失或数值越界（`validate` 的中文/英文错误串）。`cmd/xlens` 收到后
打印 `config error:` 并以退出码 1 结束。

## 测试

- `config_test.go`：`TestLoadDefaults`、`TestNucleiRestrictLocalNetworkOptOut`、
  `TestLoadFileOverride`（含 `Engine.For` 补默认值）、`TestValidateRejects`。
  全部使用临时 YAML，无网络依赖。

## 已知限制与技术债

- `defaults()` 与 `defaultTemplate` 靠人工同步，没有生成或比对测试。
- SQLite 已移除；`database.dsn`（或自动生成的 DSN）必须是 PostgreSQL 连接串。

## 延伸阅读

- [cmd/xlens/README.md](../../cmd/xlens/README.md)：配置定位、首次生成与消费方式。
- [internal/dirs/README.md](../dirs/README.md)：`--data-dir` 根目录如何变成 `data/` 下的实际目录。
- [docs/module-map.md](../../docs/module-map.md)：基础设施分层。
