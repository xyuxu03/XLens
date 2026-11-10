# internal/adapter/nuclei — 模板漏洞扫描

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包是 ProjectDiscovery 边界：nuclei 的 `output.ResultEvent` 与 SDK 选项不得越过本包；不得 import `internal/api`、`internal/mcp`、`internal/service`。

## Summary

本包实现 `capability.VulnerabilityScanner`，把 nuclei 的 `output.ResultEvent` 归一化为 `capability.VulnResult`（模板 ID、严重度、标签、CVE/CWE/CVSS、参考链接、命中请求/响应转储等）。它负责按模板目录、severity、tag 过滤并执行扫描，用池化的线程安全引擎消除重复加载 13k 模板的开销，并在需要代理或限制内网访问时切换到单实例引擎。它不负责模板下载/同步/上传（在 `internal/api/nuclei_sync.go` 与 `internal/service/template.go`）和结果入库。对外入口是 `New`、`Scan`、`Close`，在 `cmd/xlens` 中注册为 `vuln_scan`；按设计只在显式 `vuln` 发现策略中被编排，固定资产侦察 recipe 不包含该阶段。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| adapter.go | `New`/`Scan`/`Close`、`engineFor` 引擎池、`singleEngine`、`sharedOpts`、`toVulnResult`、模板目录合并 |
| adapter_test.go | 线程安全引擎构建、单实例引擎代理/沙箱、真实模板命中 |
| preinit/preinit.go | 在 nuclei 初始化前设置 `NUCLEI_CONFIG_DIR` |
| data/nuclei/reporting-config.yaml | nuclei 报告配置占位（随包提交） |

## 对外契约（Use this package）

- `New(cfg Config, log *slog.Logger) *Adapter`：`Config` 含 `TemplateDirs`、`Severities`、`Tags`、`TemplateThreads`（默认 25）、`HostThreads`（默认 10）、`Timeout`、`RestrictLocalNetwork`、`DefaultTemplateRoot`。构造不加载模板，首次 `Scan` 才按目录集建引擎。
- `Adapter.Scan(ctx, q capability.VulnScanQuery, emit func(capability.VulnResult) error) error`：目录优先 `q.TemplateDirs`，其次 `cfg.TemplateDirs`；仅当任务没有显式目录（或与配置目录相同）且托管根存在 YAML 时，追加 `DefaultTemplateRoot`（上传模板可被自动使用）。没有任何目录时直接返回 `no nuclei templates configured` 错误，绝不返回空成功。severity/tag 优先任务值，其次配置值。
- 引擎选择：`q.Proxy != ""` 或 `cfg.RestrictLocalNetwork` 为真时走 `singleEngine`，它是唯一支持 `WithProxy` 与 `WithSandboxOptions` 的模式，由调用方 `defer Close()`；否则走 `engineFor` 的池化 `ThreadSafeNucleiEngine`，键为“排序目录 + 认证头”，认证头是引擎级配置因此必须进键。
- `Adapter.Close()`：关闭并清空所有池化引擎，`cmd/xlens` 在退出时调用。
- emit 串行执行，首个 emit 错误后停止投递；`ctx` 取消一律返回 `ctx.Err()`。回调仅在 `TemplateID` 非空时产出结果。

`sharedOpts` 统一设置模板目录、禁用更新检查、模板/主机并发、interactsh 关闭（XLens 不运营 OOB 基础设施）；代理与沙箱只能由 `singleEngine` 添加，因为线程安全引擎会以 `ErrOptionsNotSupported` 拒绝它们。

## 状态与生命周期

`Adapter` 持有 `mu` 与 `map[string]*ThreadSafeNucleiEngine`，引擎绑定 `context.Background()`（进程级、非 job 级），因此单个 job 结束不会销毁引擎；每次执行把 job 上下文传给 `ExecuteNucleiWithOptsCtx`。`Close` 是唯一的整体释放入口。单实例引擎是 job 级临时对象，不进池。

## 不变量

1. `sharedOpts` 不得加入 `WithSandboxOptions` 或 `WithProxy`，否则所有 vuln 任务都会因选项不支持而失败。
2. 池键必须包含模板目录与认证头；漏掉头会把一个凭据的扫描结果复用到另一个凭据。
3. 无模板时必须返回错误而不是空结果，避免“空成功”掩盖配置问题。
4. `WithInteractshOptions` 只能在引擎创建时设置一次。
5. 结果中的 `MatchedAt` 为空时用 URL 兜底；请求/响应转储必须经 `truncateDump` 截断到 8KB。

## 依赖

- 出：`internal/capability`；外部为 `nuclei/v3/lib` 与 `nuclei/v3/pkg/output`、`gologger`；并通过空白导入 `internal/adapter/nuclei/preinit` 触发环境预置。
- 入：`cmd/xlens`（注册 `vuln_scan`、注入 `DefaultTemplateRoot`、接 `Close`）。
- 红线：不得 import `internal/api`、`internal/mcp`、`internal/service`；当前无违例。

## 失败模式与日志

建引擎或加载模板失败返回 `create nuclei engine` / `load templates` 包装错误；执行失败包装为 `nuclei execute`。`RestrictLocalNetwork` 默认 true，原始 TCP 模板无法拨入私有/回环/链路本地地址；硬编码公网主机的原始 TCP 模板仍可出界，这是 ADR 0011 记录的残余风险，靠模板目录可信度与 merger 侧 `out_of_scope` 标记兜底。本包不打常规进度日志，引擎内部日志被 gologger 压到 Error。

## 测试

- `adapter_test.go`：`TestThreadSafeEngineBuilds` 防回归沙箱/代理选项问题；`TestSingleEngineHonorsProxyAndSandbox` 验证单实例路径；`TestScanEmitsResults` 用 httptest 与最小模板做端到端命中。均不依赖外网。
- `testdata/xlens-it-probe.yaml` 为集成探测模板。

## 已知限制与技术债

- `Config.Timeout` 被默认成 20 分钟但 `Scan` 从未读取，实际超时来自执行策略的 `VulnScanQuery.Timeout`；属于未使用的配置字段。
- `preinit` 只识别 `XLENS_NUCLEI_CONFIG_DIR`，但 `cmd/xlens` 未设置该变量，因此默认使用相对当前工作目录的 `./data/nuclei`，可能与应用解析出的数据目录不一致；属于可疑的隐式依赖。
- 模板同步、上传、禁用不在本包；本包只做目录合并与只读加载。
- severity 为空时上游可能传入含空字符串的切片，本包拼成空过滤器，效果等同不过滤；行为正确但依赖上游约定。

## 延伸阅读

- [internal/adapter/nuclei/preinit](preinit/README.md)
- [internal/scanner/policy](../../scanner/policy/README.md)
- [docs/module-map.md](../../../docs/module-map.md)
