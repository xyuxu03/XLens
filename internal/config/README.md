# internal/config — 配置结构、默认值、YAML/环境变量加载与校验

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只做“读配置”，不解析目录、不连数据库、不启动服务。

## Summary

本包定义进程配置的完整结构（`Config` 及其子结构），按“内置默认值 → YAML 文件 → `XLENS_`
环境变量”的顺序合并，做启动期校验，并提供占用默认值的兜底逻辑与首次运行配置生成。它不负责
命令行 flag（`cmd/xlens` 处理 `--config` / `--data-dir`），也不负责把配置翻译成适配器参数
（`cmd/xlens` 的 `buildExecutors`）。最重要的入口是 `Load`、`EngineConfig.For` 和
`WriteDefault`；本包不在扫描主链路上。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| config.go | `Config` 及全部子结构、`defaults()`、`Load`、`validate`、`EngineConfig.For` |
| generate.go | `GenerateToken` 与首次运行 `WriteDefault`（含带注释的 YAML 模板） |
| config_test.go | 默认值、文件覆盖、环境变量覆盖、校验拒绝 |
| http_auth_test.go | HTTP Basic Auth 配置、必填校验与环境变量覆盖 |

## 对外契约（Use this package）

| 入口 | 行为与语义 |
|---|---|
| `Load(path string) (*Config, error)` | `path` 为空时只加载默认值与环境变量；非空时叠加 YAML。环境变量前缀 `XLENS_`，前缀去掉后转小写，`__` 映射为 `.`（如 `XLENS_DATABASE__PATH` → `database.path`）。任何阶段失败都返回带上下文的错误（`load defaults:` / `load <path>:` / `load env:` / `unmarshal:`），校验失败返回具体字段错误 |
| `(*EngineConfig).For(capability string) CapabilityConfig` | 查 `Capabilities[capability]`；其中为 0 的 `Concurrency` / `Timeout` / `MaxAttempts` 分别用 `DefaultConcurrency`、`DefaultTimeout`、`DefaultMaxAttempts` 补齐；未配置的能力返回全默认值。不会修改接收者 |
| `GenerateToken() (string, error)` | 用 `crypto/rand` 生成 24 字节并编码为 hex 的 token |
| `WriteDefault(path string) (token string, err error)` | 生成新 token 并写入首次运行 YAML（目录 0750、文件 0600）。目标已存在时返回错误 `config already exists at <path>`，不覆盖 |

关键默认值（`defaults()`）：`listen=127.0.0.1:8080`、`log.level=info`、`log.format=text`、
`events.retention_days=30`、`engine.default_concurrency=8`、`engine.default_timeout=15m`、
`engine.default_max_attempts=3`、`policy.default_preset=normal`、`adapters.nuclei.restrict_local_network=true`、
`adapters.katana.known_files=all`、`adapters.katana.max_pages/max_results=2000`、
`adapters.katana.max_body_bytes=8 MiB`、`auth.access_ttl=2h`、`auth.refresh_ttl=168h`、
`http_auth.realm=Restricted`。`adapters.subfinder.sources` 默认是一组无需 API key 的被动源。

`validate()` 的硬性约束：`listen` 非空；`http_auth.enabled=true` 时用户名与密码必填；
`http_auth.realm` 不得含换行；`events.retention_days >= 0`；`engine.default_concurrency >= 1`；
`engine.default_max_attempts >= 1`；`policy.default_preset` 非空；所有 `engine.rate.*` 与
`engine.capabilities.<name>.concurrency` 不得为负。

## 状态与生命周期

本包无运行期状态，也不起 goroutine。`Load` 每次返回新的 `*Config`；`defaults()` 每次构造新
map，避免调用方改动污染后续加载。`WriteDefault` 是唯一写文件的入口，只用于首次启动。

## 不变量

1. `defaults()` 的键必须与 `Config` 各字段的 `koanf` tag 对齐，且与 generate.go 中
   `defaultTemplate` 的注释项保持同步；任一处漂移会让“文档里的键”实际无效。
2. `Load` 的合并顺序不得调整：环境变量必须最后加载，才能覆盖 YAML。
3. `Engine.For` 只补齐零值，不得覆盖显式配置（包括显式设为 1 的并发）。
4. `WriteDefault` 必须先 `os.Stat` 再写，禁止覆盖已有配置，否则会重置 master token 与部署参数。

## 依赖

- 出：无 internal 依赖；使用 `github.com/knadh/koanf`（v2 + confmap/env/file provider + yaml parser）。
- 入：`cmd/xlens`（`boot` 加载/生成配置）、`internal/api`（`HTTPBasicAuth(cfg config.HTTPAuthConfig)`）。
- 红线：不应 import `internal/storage`、`internal/dirs` 或任何 adapter，保持纯配置层。

## 失败模式与日志

本包不写日志，全部通过 `error` 返回。典型失败：YAML 语法错误（`load <path>:`）、类型不匹配
（`unmarshal:`）、必填项缺失或数值越界（`validate` 的中文/英文错误串）。`cmd/xlens` 收到后
打印 `config error:` 并以退出码 1 结束。环境变量拼写错误不会报错（koanf 只覆盖已知键）。

## 测试

- `config_test.go`：`TestLoadDefaults`、`TestNucleiRestrictLocalNetworkOptOut`、
  `TestLoadFileOverride`（含 `Engine.For` 补默认值）、`TestEnvOverride`、`TestValidateRejects`。
- `http_auth_test.go`：`TestHTTPAuthConfig`、`TestHTTPAuthRequiresCredentialsWhenEnabled`、
  `TestHTTPAuthEnvironmentOverride`。
- 全部使用临时 YAML 与 `t.Setenv`，无网络依赖。

## 已知限制与技术债

- `GenerateToken` 注释写“random 32-hex master token”，实际生成 24 字节 → 48 个 hex 字符；
  注释与实现不一致（现状 + 疑似问题，未改代码）。
- 环境变量只能覆盖已知键，未知 `XLENS_*` 被静默忽略；没有“未知键告警”。
- `defaults()` 与 `defaultTemplate` 靠人工同步，没有生成或比对测试。
- 数据根目录存在两套变量：`cmd/xlens` 显式读 `XLEN_DATA_DIR`，而本包的 `data_dir` 键可由
  `XLENS_DATA_DIR` 覆盖。两者语义不同（前者是目录解析覆盖，后者是配置项），易混淆。

## 延伸阅读

- [cmd/xlens/README.md](../../cmd/xlens/README.md)：配置定位、首次生成与消费方式。
- [internal/dirs/README.md](../dirs/README.md)：`data_dir` 如何变成实际目录。
- [docs/module-map.md](../../docs/module-map.md)：基础设施分层。
