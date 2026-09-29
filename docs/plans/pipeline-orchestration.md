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
| **M12 质量加固** | 测试 / CI / SQLite 批量写 / 审计日志 / 限流 / 安全头 / 清理 | **部分完成**（安全头、登录限流、OOB 清理、core/event 死代码、前端 vitest、`make ci` 门禁；批次 4 收口 SSE 移除/删除端点/viewer 脱敏/通知校验/guard 池回收/nuclei 注释；批次 5 收口审计日志 + 自托管 CI runner） |
| **M11 流程编排** | 定时调度 / 资产 diff / 通知 / 报告导出 | **已完成**（M11a 定时调度 `a4e7f5c7`、M11b 资产 Diff `b8b2a9cb`、M11c 通知渠道 `b436a83d`、M11d 报告导出；本地真网冒烟：通知三事件全通 + 定时联动 + 三格式报告下载） |

> 期间并入的实测修复批次（远端提交）：批次 1 扫描健壮性六修（nuclei 引擎池化拆分 /
> ExecutionPolicy 下传 / JobTimeout 兜底 / NXDOMAIN 假阳性 / egress 默认 deny_private=false /
> worker running 状态可见）；批次 2 认证注入（headers/cookies 贯通 http/crawl/vuln）+ DAST
> 深度检测（vuln 策略 dast tag + crawl 喂参）；批次 3 UI 一致性 + 扫描列表服务端分页。

### M12 遗留（批次 4/5 已收口，2026-09）
**已完成（批次 4，安全/完整性小修）**：
- ~~SSE 端点~~（死代码移除：路由/handler/前端 subscribe 助手，前端 5s 轮询保留）；
- ~~项目/扫描删除端点~~（`DELETE /projects/:id` 级联 + `DELETE /scans/:id`（终态限定、资产保留）+ MCP `delete_project`/`delete_scan` + 前端入口）；
- ~~secret 资产 viewer 端脱敏~~（值 + 原始 context 属性，REST 六输出面 + 报告三格式 + 通知消息，agent/admin 明文）；
- ~~通知渠道 per-kind 配置键校验~~（键缺失/未知键 422，掩码回写兼容）；
- ~~guard 代理池长期泄漏~~（引用计数 + 10min 空闲回收，回收安全性：subfinder 池键为原始上游、nuclei 单引擎 job 级）；
- ~~nuclei raw-TCP 残留面文档化~~（分层强制注释 + 默认值回归测试；公网越 scope 残留维持 ADR 0011 已知限制）。

**已完成（批次 5，审计日志 + 自托管 CI）**：
- ~~审计日志表~~（`xlens_audit_log` + `internal/core/audit`；fire-and-forget 写入不阻断被审计操作；actor 归因贯通 REST 中间件与 `/mcp` 门（agent / `mcp:<name>` / 控制台用户 / local / system）；API 层记录登录成败、注册、用户增改、MCP token 签发吊销、服务开关（含 ClientIP），服务层记录 scope/egress/auth 变更、项目与扫描删除、渠道 CRUD；读路径 `GET /audit-logs` system_admin 专属 + 过滤 + with_total 分页 + 前端设置页；保留期 rides `events.retention_days` 同一 6h janitor）；
- ~~自托管 CI runner~~（GitHub 托管 runner 受 billing 限制 → 自有服务器 `runs-on: self-hosted`；触发仅 push(main) + 手动派发，**无 pull_request 触发**，fork PR 永不上机；工具链预装于 runner 用户；runner 内存受限（2C/1.9G）→ CI 走 `make ci XL_LINT=vet`——golangci-lint 单进程 ~4.5G 工作集在该机不可行（实测 35min+ 磨 swap），lint 以 go-vet 档跑（~4min），test/build/web 与本地一致；完整 lint 留作本地纪律；服务器加 6G swap 兜底 race 编译）。

**仍开放（记入 backlog）**：
- SQLite 写放大治理（finding/event 聚合批量事务）——需重构 merger/emit，风险与批次解耦；
- service 层覆盖率 >60%、PD 适配器契约测试。

### Phase 2 能力包（v0.2.0，2026-09 落地）
- **traffic_capture 流量捕获**（ADR 0012）：内嵌 proxify MITM 正向代理（本地 fork `third_party/proxify` + replace 修上游 logger 竞态），`proxy.capture_enabled` 默认关；流量经它即落归因项目端点表（`traffic_capture` 来源、`authoritative` 置信度）+ URL/webapp 资产；CA 首启自生成 + `GET /capture/ca` 下载；scope 非空丢范围外；(method,url) 30s 去抖；实测 HTTP/HTTPS MITM 全链路命中落库。
- **massdns 可选加速器**（ADR 0012）：`adapters.brute.massdns_path` 默认空（单二进制形态不变）；批量 ≥200 名经外部二进制，命中集 dnsx 补全泛解析/CDN/CNAME；失败回退原生。
- **顺带修复 v0.1.x 生产 bug**：cancel 与阶段物化竞态的"取消黑洞"（job 永不租走 → 扫描卡死 cancelling → 项目删除 409 死锁）——`finishCancelling` 重扫晚到 queued job + 确定性回归测试。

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

## M11 流程编排（进行中）

- **M11a 定时调度**（`a4e7f5c7`）：`internal/cronexpr` 自实现 cron（5 字段 + @daily，零依赖）；
  迁移 0009 `scan_schedule`；`ScheduleService` CRUD/启停/RunNow/Fire（经 ScanService.Create
  预授权 Confirm:true）；`cmd/xlens/main.go` `runSchedules`（30s tick + 启动追赶）；REST
  `/schedules` CRUD+enable/disable/run；MCP 8 工具；前端 `web/src/views/tasks/schedules`。
- **M11b 资产 Diff**（`b8b2a9cb`）：`AssetQuery.Since`（sqlite+mem）；`ScanService.Diff`
  （`internal/service/diff.go`）+ `AssetValues()`；REST `GET /scans/:id/diff` +
  `/assets?since=24h|7d|30d`；MCP `scan_diff`；前端扫描详情「本次新增资产」卡 + 资产总览时间筛选。
- **M11c 通知渠道**（`b436a83d`）：`internal/notify`（webhook HMAC 签名 / feishu / dingtalk 加签
  / wecom / serverchan / telegram，`?`/`&` 修复）；迁移 0010（`notification_channel` +
  `notification_state` 游标）；`NotificationService`（CRUD/Test/密钥掩码/Update 掩码回填）+
  事件 worker（`drain`，scan_completed|failed + new_assets + vuln_found）；REST
  `/notifications/channels` + `/notifications/events`；MCP `tools_notify.go`；`NotifyConfig{ConsoleURL}`；
  前端 `web/src/views/settings/notifications`。
- **M11d 报告导出（`1eafcc30`）**：`internal/service/report.go`（`ScanService.Report` 聚合
  Get/Diff/Results 三查询面 + `ScanReport` 结构化载荷；MD/JSON/HTML 三渲染器，HTML 用
  `html/template` 自动转义防注入；`WithClock` 可测时钟）；REST `GET /scans/:id/report?format=`
  附件下载（`Content-Disposition` + 422 未知格式）；MCP `export_scan_report`（统一
  `{format, filename, content}` 包裹，符合数组/对象包装契约）；前端扫描详情「导出报告」
  下拉（blob 下载）；单测四件（默认格式/别名、JSON 结构、HTML 转义含 XSS 金样本、
  校验与双寻址）。

**M11 全部完成**（a 定时调度 / b 资产 Diff / c 通知渠道 / d 报告导出）。

## 风险

1. M8 逐跳 guard 触及多个引擎适配器，需真网回归防误伤正常重定向；
2. vue-flow/dagre 新依赖体积与 naive-ui 风格融合；
3. CI 受 GitHub billing 制约，可能只能落本地/自托管门禁；
4. 工程量大，严格按 M8→M9→M10→M12 推进，逐个 `make all` 绿 + 可演示。
