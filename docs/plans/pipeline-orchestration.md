# XLens 可编排 Pipeline 实施规划

> 日期：2026-09-23　依据：`architecture.md`、ADR 0004/0008/0009/0010
> 状态：实施中。每个里程碑结束仓库**可构建、可测试**（`make lint test build` 绿）。

## 总览

目标：在不破坏 ADR 0004（类型契约/禁自由谓词）与 ADR 0009（Strategy 默认面）的前提下，
为 BugBounty / 护网红队信息收集补上一层「可编排 Pipeline」，同时先修复安全与正确性地基，
最后做工程质量加固。本轮范围（用户拍板）：

| 里程碑 | 内容 | 状态 |
|---|---|---|
| **M8 安全与正确性地基** | P0 四项 + recover + nuclei 默认 restrict | **已完成**（ADR 0011 guard 代理，`make all` 绿，真网回归通过） |
| **M9 Pipeline 核心（后端）** | Spec/编译/注册表/持久化/引擎增强/REST+Service | **已完成**（迁移0008、spec.go/编译器+选项白名单、PipelineService、引擎6项、REST CRUD/validate/import/export/converters；真网冒烟通过） |
| **M10 AI 体验 + 前端 DAG 编排器** | MCP 工具 / vue-flow 编辑器 / tasks 接入 | **已完成**（10 个 MCP 工具 + vue-flow DAG 编辑器；顺带修复 cd1fd90f 引入的登录页 i18n `@` 崩溃） |
| **M12 质量加固** | 测试 / CI / SQLite 批量写 / 审计日志 / 限流 / 安全头 / 清理 | **部分完成**（安全头、登录限流、OOB 清理、core/event 死代码、前端 vitest、`make ci` 门禁；其余见下） |
| ~~M11 流程编排~~ | 定时调度 / 资产 diff / 通知 / 报告导出 | **本轮缓后** |

### M12 遗留（记入 backlog，非本轮）
- SQLite 写放大治理（finding/event 聚合批量事务）——需重构 merger/emit，风险与本轮解耦；
- 审计日志表（登录成败、用户/Token 管理、scope/egress 变更）；
- SSE 端点票据化或移除（当前前端用 5s 轮询，SSE 为死代码）；
- 项目/扫描删除与归档端点；secret 资产 viewer 端脱敏；
- service 层覆盖率 >60%、PD 适配器契约测试；自托管 CI runner（GitHub Actions 受 billing 限制）；
- guard 代理池长期 TTL 清理；nuclei raw-TCP 模板公网越 scope 残留（restrict_local_network 兜底）。

## M8 安全与正确性地基（先行）

**动机**：编排会放大流量面；先把「双层强制（入口 + 扫侧）」做实，否则编排越多越危险。

| # | 问题 | 修法 | 落点 |
|---|---|---|---|
| P0-1 | 引擎二次请求绕过 guard（httpx 重定向 10 跳 / katana RDN / nuclei 模板） | 统一受控 Dialer/Transport，逐跳过 scope+egress | `internal/netx/` + 各 adapter |
| P0-2 | api_extract 不走项目代理且对 URL 不 guard | netx.Transport(proxy) + 逐 URL guard | `adapter/apiextract` |
| P0-3 | IP/CIDR 目标从不做 scope 检查 | guard.hostAllowed 对 IP/prefix 也查 scope | `exec/guard.go` |
| P0-4 | 快照解码失败被吞、enforcement 静默降级 | policyOf fail-fast，job 标记 failed | `exec/exec.go` |
| P1-1 | 全代码 0 recover，PD 库 panic = 进程崩溃 | worker/adapter 入口 defer recover → Fail | `worker`、`exec` |
| P1-7 | nuclei restrict_local_network 默认 false | 默认 true + 文档化 | `config/defaults` |

验收：e2e 覆盖 302→元数据拦截、IP 越 scope 拒绝、坏快照 fail-fast、注入 panic 不崩进程。

## M9 Pipeline 核心（后端）

1. **迁移 0008**：`pipeline` 表（id/seq/name/scope/spec/schema_version/version/created_by/时间戳）；`scan` 加 `spec_snapshot`。
2. **`pipeline/spec.go`**：Spec v1 + `Compile()`（converter 自动推断 + 结构化诊断）。
3. **`pipeline/contract.go`**：Option 白名单 schema + `ConvertersFor(from,to)`。
4. **`pipeline/registry.go`**：builtin + DB 双源；内置名保留。
5. **引擎 6 项增强**（Optional / on_failure / per-stage override / Batch / feedback 净新 job / spec 快照）。
6. **REST**：`POST/GET/PUT/DELETE /pipelines`、`POST /pipelines/validate`、`POST /pipelines/:id/estimate`、`GET /converters`；修 `/scans/estimate` 路径。
7. **Service**：`pipeline.go` CRUD/validate/compile；`scan.go` 加载自定义 pipeline。

## M10 AI 体验 + 前端 DAG 编排器

- MCP：`list/get/create/update/delete/validate/run_pipeline`、`list_converters`、YAML import/export。
- 前端：`@vue-flow/core` + `dagre`；`settings/pipelines` DAG 编辑器（节点/连线/能力面板/Option Schema 属性表单/实时校验/试算/运行/YAML 导入导出）；`tasks/new` 自定义 Pipeline 入口；`tasks/detail` spec 快照展示。

## M12 质量加固

测试补强（api/mcp/service/adapter/前端 vitest）、CI 门禁、SQLite 批量写、审计日志、
登录限流、安全响应头、SSE 票据化、OOB 清理、删除端点、死代码清理
（`scan_policy` 死表、`core/event` 死总线）。

## M11（缓后）

定时调度 / 资产 diff / 通知渠道 / 报告导出 —— Pipeline 编排稳定后单独立项。

## 风险

1. M8 逐跳 guard 触及多个引擎适配器，需真网回归防误伤正常重定向；
2. vue-flow/dagre 新依赖体积与 naive-ui 风格融合；
3. CI 受 GitHub billing 制约，可能只能落本地/自托管门禁；
4. 工程量大，严格按 M8→M9→M10→M12 推进，逐个 `make all` 绿 + 可演示。
