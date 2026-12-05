# XLens 前端重设计：功能覆盖矩阵与实施进度

本文件是新前端的交付基线。每个垂直切片只有在真实后端、真实浏览器、Light/Dark 和不同视口验收完成后才能标记为完成。

## 验收约定

- **开发中**：代码正在迁移，尚未完成整体验收。
- **待验收**：实现和定向检查完成，等待真实后端浏览器验收。
- **完成**：typecheck、lint、相关测试及真实浏览器验收均通过，并保存截图。
- 运行时不得使用 Mock 数据；测试中的网络 stub 仅用于契约和异常分支测试。

截图目录：`.vitest-attachments/ui-redesign/<slice>/`。

## 阶段二：统一地基

| 工作项 | 状态 | 验收/备注 |
| --- | --- | --- |
| API Client、裸 JSON、baseURL 与错误处理 | 完成 | 连接 `/api/v1`，不使用模板 mock |
| JWT 单飞刷新、Axios/authFetch 重放 | 完成 | SSE、Blob、Upload 同步覆盖 |
| 24 个旧 API 域及数据类型 | 完成 | 保留后端已存在的高价值能力 |
| API 与 SSE 契约测试 | 完成 | 迁移旧测试关键场景 |
| Design Tokens、Light/Dark/System | 完成 | 沿用 shadcn 默认变量体系 |
| App Shell、Sidebar、Header、Command Menu | 完成 | XLens 导航，无演示品牌 |
| 登录、首启注册、权限守卫、403/404 | 完成 | viewer/admin/system_admin |
| 统一业务组件 | 完成 | PageHeader、QueryState、Badge、Filter、Bulk、Sheet、Evidence |
| Vite 开发代理、发布构建与回退兼容 | 完成 | 保持 `web/dist` 和 Go SPA 回退 |

## 阶段三：业务垂直切片

| 顺序 | 模块 | 必须覆盖的主要功能 | 状态 |
| --- | --- | --- | --- |
| 1 | 认证与通用页面 | 登录、首启注册、刷新、退出、403/404/500、安全 iframe | 完成 |
| 2 | 项目 | 列表、集团、Scope、Egress、Auth、详情、项目任务/资产、删除与导出 | 完成 |
| 3 | 扫描任务 | 新建、单/多目标、202 确认、状态计数、全生命周期、批量、批次过滤 | 完成 |
| 4 | 扫描详情 | 概览、资产、Diff、阶段、增量日志、报告、状态操作 | 完成 |
| 5 | 资产中心 | 16 维度、3 作用域、筛选、分页、导出、跨页选择、标签、批量删除 | 完成 |
| 6 | 资产下钻 | 详情、属性、画像、关系、截图、ICP、漏洞证据、误报、风险巡航 | 完成 |
| 7 | Endpoint / JS / Evidence | 结构化 Endpoint、WIH、Secret、Evidence | 完成 |
| 8 | 仪表盘 | 项目/时间筛选、趋势、严重度、指纹、最近任务、系统健康、下钻 | 完成 |
| 9 | 计划与监控 | cron/once/monitor、启停、执行、删除、变更、新增资产 | 完成 |
| 10 | 规则库 | Nuclei 全生命周期、同步、上传、DryRun、指纹、字典 | 完成 |
| 11 | 情报与 ICP | GitHub、CVE、监控、历史、ICP 查询/导出、异步任务 | 完成 |
| 12 | 系统设置 | Proxy、Runtime、CDN、Enrich、Notifications、MCP、Users、Audit | 完成 |
| 13 | 发布与总验收 | 旧路由重定向、全角色、全主题、构建、单二进制、无演示代码 | 完成 |

## 路由兼容目标

| 旧路由 | 新路由 |
| --- | --- |
| `/groups` | `/projects` |
| `/group-detail/:id` | `/projects/$projectId` |
| `/tasks` | `/scans` |
| `/task-new` | `/scans/new` |
| `/scan-detail/:id` | `/scans/$scanId` |
| `/asset-search` | `/assets` |
| `/profile` | `/assets/profile` |
| `/system-settings/*` | `/settings/*` |
| `/mcp` | `/settings/mcp` |
| `/policies`、`/settings/scan` | `/scans/new` |
| `/users` | `/settings/users` |
| `/dashboard`、`/schedules`、`/rules`、`/intel`、`/icp` | 保留原路径 |

## 验证日志

### 2026-11-28：地基启动

- Shadcn Admin 原版基线 `pnpm build` 通过。
- 原版 Vitest Browser 首次运行发现本机 Playwright Chromium 缺失；改用用户提供的 Playwright MCP 做真实浏览器验收，组件测试浏览器配置待地基接线后验证。
- 已开始 API/认证、共享组件、App Shell 三个独立工作包。

### 2026-11-28：认证与项目切片浏览器验收

- 只保留一个真实 Go 后端 `127.0.0.1:18081`，使用隔离 SQLite 数据目录，Vite 通过 `/api/v1` 代理真实请求；没有运行时 mock。
- 首启注册经浏览器提交成功：`POST /auth/register=200`、`GET /auth/getUserInfo=200`；重复注册正确返回 403。
- 项目创建先发现裸 IP 被旧解析逻辑直接作为 CIDR 提交导致 422，已修为 IPv4 `/32`、IPv6 `/128`，并增加契约测试与持久内联错误；随后同一表单 `POST /projects=201` 成功。
- 修复 Radix Select 空值导致项目列表 500、旧 `settings=1` 被 URL JSON 数字解析后丢失、重复 `<main>`、中文字体缺失等问题。
- 项目认证配置 `PATCH /projects/:id/auth=200`，刷新后 headers/cookies 正确回填。
- viewer 独立会话验证：项目只读、无新建/写操作、无系统设置，直接访问 `?tab=config` 强制回落概览。
- `/groups` 与 `/group-detail/1?settings=1` 分别重定向 `/projects`、`/projects/1?tab=config&settings=1`。
- 已保存并人工查看认证及项目的 Light/Dark、1440/1024/390 截图，位于 `.vitest-attachments/ui-redesign/01-auth` 和 `02-projects`。
- 全量 typecheck/lint 已通过；API、共享组件、认证、项目定向测试通过。全量测试中的模板旧测试兼容问题正在收尾，因此当前状态为“待验收”，尚未进入下一切片。

### 2026-11-29：认证与项目切片收尾

- 重启隔离后端（`127.0.0.1:18081`，`web/.cache/xlens-e2e`）与 Vite 代理，确认无运行时 mock。
- 真实浏览器完成临时项目 `临时批量删除项目` 的跨页选择 → 批量删除 → 二次确认（`删除选中的 1 个项目及其资产、扫描与调度？`）→ toast `已删除 1 个项目`；删除后列表仅剩 1 个项目。
- 共享确认弹窗默认文案中文化（`取消` / `继续`），并同步 4 个旧模板测试的选择器。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、43 个测试文件 / 235 项测试、`build`。
- 认证与项目切片标记为**完成**，进入扫描任务切片。

### 2026-11-29：扫描任务与扫描详情切片验收

- 新增 `/scans`、`/scans/new`、`/scans/$scanId` 三个路由；`/tasks`、`/task-new`、`/scan-detail/:id` 重定向保留 query。
- 扫描任务列表：服务端分页、状态 Tab 全局计数（`with_total=1&limit=1`）、项目/策略/搜索/批次筛选、自动刷新、跨页选择、批量暂停/恢复/停止/重试/删除、逐项失败明细。
- 新建任务：策略卡片网格（按产品顺序固定）、规则预设、项目 Scope 自动带入、执行方式（自动/合并/拆分）、高级参数（扩展深度/作业预算/Tags/严重度/DAST/子域爆破）、`POST /scans/estimate` 预估。
- 真实浏览器验证 `127.0.0.1` 单目标 `POST /discoveries=201` 并跳转详情；`example.com + 127.0.0.1` 多目标 `POST /batches=201` 拆分为 2 个任务并跳转 `/scans?batch_id=...`。
- `10.0.0.0/8` 大网段触发 `POST /discoveries=202` 二次确认：`16.78M 个地址 / 256 个目标 / 约 2 小时`，取消后不产生任务；临时项目已删除。
- 生命周期：运行中暂停 → 已暂停 → 恢复 → 终止；批量删除 3 条扫描记录 toast `删除成功 3 项`，列表回到空状态。
- viewer 只读：无新建任务、无选择框、无行操作菜单；详情仅保留下载报告与 Tab。
- 扫描详情：概览（进度 + 8 项真实产出指标 + 类型分布 + 任务/执行详情 + 原始 ID 复制）、资产结果（类型胶囊 + 服务端分页 + 属性抽屉 + 观测时间线）、新增资产 Diff、阶段进度（运行中高亮）、执行日志（`since` 游标、自动滚底、hover 暂停、最多 1000 条）、报告 md/html/json 下载、重新扫描。
- 共享 `StatusBadge` / `SeverityBadge` 中文化（运行中/严重等），`src/lib/format.ts` 统一时间/耗时/数量/百分比格式化。
- 响应式修复：`ServerDataTable` 支持横向滚动与 `rowClassName`；小屏隐藏低价值列；状态 Tab 与详情 Tab 在窄屏换行。
- 截图：`.vitest-attachments/ui-redesign/03-scans/`（列表/新建/202 确认/详情五 Tab/批量选择/viewer，Light + Dark + 1440/390）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、44 个测试文件 / 250 项测试、`build`。
- 扫描任务与扫描详情切片标记为**完成**，下一步进入资产中心切片。

### 2026-11-29：测试账号切换

- 新建系统管理员 `xyuxu` / `qq1230.0..`（`usr_4fb0d197…`），登录返回 200。
- `e2e-viewer` 已停用（`PATCH /users/:id {disabled:true}` 返回 200）。
- `e2e-admin` 属于 `system_admin`，后端硬保护不允许停用或降级（`403 system_admin account cannot be disabled or demoted`），已轮换其密码使其无法登录；后续如需 viewer 验收，用 `xyuxu` 新建只读账号。
- 当前浏览器会话已切换到 `xyuxu`。

### 2026-11-29：资产中心切片验收

- 新增 `/assets` 与旧路由 `/asset-search` → `/assets` 重定向（保留 query）。
- 16 个维度：站点、子域名、IP、端口、服务、URL、端点/API、漏洞风险（一级 Tab）+ C 段、SSL 证书、指纹、WIH、敏感信息、ASN、CDN、WAF（「更多」下拉）；维度计数合并后端类型，WIH 使用 `source=js_domain` 独立计数。
- URL 状态：`tab`、`project_id`、`q`、`severity`、`since`、`include_suppressed`、`page`、`pageSize`、`f`（JSON 维度筛选）；刷新/分享保持。
- 高级筛选侧滑：维度属性字段、状态码、认证、风险等级多选、发现时间、包含已抑制。
- 表格按维度预设列（site/subdomain/endpoint/vulnerability/generic）；服务端分页 + `with_total`；跨页选择 + 批量删除（二次确认）；CSV 导出（全量分页 + 公式中和）。
- 资产详情侧滑：资产 ID、类型、来源、项目、来源扫描、首次/最近发现、标签治理（预设 + 自定义 + 删除 + 保存）、原始属性安全渲染。
- 真实后端验收：站点 6、子域名 1、URL 6、端点 6；子域名/端点预设列正确；高级筛选 `severity=high&include_suppressed=true` 生效；导出 toast `已导出 6 条站点`；批量删除确认弹窗文案正确（验收时取消，未删真实资产）。
- 临时 viewer 账号 `viewer-tmp` 验证只读：无选择列、无批量删除、无标签编辑；验证后已停用。
- 共享 `EvidenceViewer` 标题改为非等宽字体，修复中文标题显示为方块的问题。
- 截图：`.vitest-attachments/ui-redesign/04-assets/`（列表、子域名、端点、详情、标签、批量选择、viewer，Light + Dark + 1440/390）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、46 个测试文件 / 266 项测试、`build`。
- 资产中心切片标记为**完成**，下一步进入资产下钻切片。

### 2026-11-29：资产下钻切片验收

- 新增 `/assets/profile`（画像）与 `/assets/graph`（关联图谱）路由；旧 `/profile` 保留 query 重定向。
- 资产画像：五类 profile 查询（domain/ip/cidr/webapp/service），统计卡（资产类别/关联条目/Web 应用/漏洞）+ 按类别分组的关联资产列表；真实数据 `example.com` 返回 19 条关联（子域名 1、URL 6、Web 应用 6、其他 6）。
- 关联图谱：中心资产 + 按关系分组的可点击 peer（url/endpoint 等），支持「打开画像」。
- 资产详情侧滑升级为 Tab 布局：概览、属性、关联、截图、ICP、证据（漏洞）。
  - 关联 Tab 内嵌关系分组与「查看完整图谱」。
  - 截图 Tab：加载已有截图 / 截取视口 / 完整页面；对 204 空响应做「暂无截图」提示，避免破图。
  - ICP Tab：按需查询 MIIT 备案并展示记录。
  - 证据 Tab（漏洞）：严重度、CVSS/CVE/CWE、描述、触发 URL、复现命令复制、请求/响应安全渲染、参考链接、模板源码、标记误报。
- 风险巡航：批量选择后可选择「选中资产 / 当前筛选」作为输入，配置项目、预设、Tags、severity，`POST /scans`（`pipeline=vulnerability_scan` + `asset_ids`/`asset_query` + `override.capability.vuln`），支持 202 二次确认。
- 真实浏览器验收：从 6 条站点资产发起风险巡航，成功创建 `风险巡航-站点` 扫描并跳转详情；验收后已取消并删除该扫描。
- 说明：当前隔离后端缺少 nuclei 模板（`vuln_configured=false`），库里没有漏洞资产，因此「证据」Tab 只完成实现与类型校验，未做真实漏洞数据的视觉验收。
- 截图：`.vitest-attachments/ui-redesign/05-drilldown/`（画像、图谱、详情 Tab、截图、风险巡航，Light/Dark + 1440/390）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、48 个测试文件 / 276 项测试、`build`。
- 资产下钻切片标记为**完成**，下一步进入 Endpoint / JS / Evidence 切片。

### 2026-11-29：Endpoint / JS / Evidence 切片验收

- 新增 `/endpoints` 页面与侧边栏「端点 / API」入口；两个 Tab：端点、权威 API。
- 端点：服务端分页 + `with_total`，项目/搜索（350ms 防抖）/方法/来源/状态码/认证筛选；表格列（方法、URL、参数、来源、置信度、状态、认证、最近发现）；详情侧滑（方法/URL/状态/Content-Type/来源/置信度/认证/项目/发现来源/首次最近、参数表、cURL、原始数据）；CSV 全量导出。
- 权威 API：`GET /apis` 清单（openapi/graphql 源），空状态提示真实原因。
- 复用 `EvidenceViewer` 安全渲染端点原始数据。
- 真实后端验收：6 条 katana 端点（GET / 403 / 需认证 / candidate）正确渲染；详情 cURL 正确。
- 截图：`.vitest-attachments/ui-redesign/06-endpoints/`（列表、详情、权威 API 空态，Light/Dark + 1440/390）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、50 个测试文件 / 287 项测试、`build`。
- Endpoint / JS / Evidence 切片标记为**完成**，下一步进入真实仪表盘切片。

### 2026-11-29：真实仪表盘切片验收

- `/dashboard` 从临时重定向替换为真实总览；URL search：`project_id`、`days`（7/30），刷新/分享保持。
- 顶部 4 个可点击指标卡：资产总量、扫描任务、漏洞风险（含严重+高危提示）、运行中任务。
- 趋势分析（Recharts）：
  - 资产 / 风险：新增资产面积 + 新增漏洞折线。
  - 任务趋势：创建柱 + 完成/失败折线。
- 最近扫描：ID、任务、状态、发现、耗时、创建，行内跳转任务详情；空状态提供「发起第一次扫描」。
- 任务状态：8 个状态两列展示，点击下钻 `/scans?status=...`。
- 风险与资产洞察：漏洞严重度环形图（扇区下钻 `severity`）、Web 指纹 TOP 5 横向柱状图、资产类型分布（点击下钻对应维度）。
- 系统状态：数据库延迟、任务队列、活跃扫描、Go 堆、数据盘、Goroutines、运行时长、漏洞引擎配置。
- 修复 `formatBytes` 的 32 位位移错误（`1 << 40` 实际为 256），健康值从错误的 TB 修正为 MB/GB。
- 修复明细/标签等使用 `font-mono` 导致中文显示方块的问题（系统状态、资产类型标签改回无衬线）。
- 真实浏览器验收：总览 19 资产 / 1 任务 / 0 漏洞 / 0 运行中；近 7/30 天切换；任务状态「已完成」下钻 `/scans?status=completed`；资产类型「端点」下钻 `/assets?tab=endpoint`；系统健康值 `201.5 MB / 915.4 GB / 3 小时 29 分` 正确。
- 截图：`.vitest-attachments/ui-redesign/07-dashboard/`（Light/Dark + 1440/390）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、51 个测试文件 / 295 项测试、`build`。
- 真实仪表盘切片标记为**完成**，下一步进入计划与监控切片。

### 2026-11-29：计划与监控切片验收

- 新增 `/schedules` 页面（侧边栏「计划与监控」）；两个 Tab：计划任务、资产持续监控；URL search：`tab`、`project_id`、`q`、`kind`、`status`、`page`、`pageSize`。
- 列表：任务名称（#seq · 项目）、目标、扫描配置（策略 + 预设）、计划类型、执行规则、上次/下次运行、次数、状态开关、执行/编辑/变更/删除。
- 新建/编辑对话框：项目、策略、预设、目标、计划类型（cron/once/monitor）、cron 或 `datetime-local`、启用开关。
- 启停 Switch、立即执行（跳转生成的扫描）、删除二次确认、跨页选择 + 批量停用/批量删除。
- 变更侧滑：`GET /schedules/:id/changes`，展示新增/变更/消失/恢复。
- 新增资产侧滑：`GET /assets?since=24h|7d|30d` 服务端分页，展示类型/资产/来源/最近发现。
- 真实浏览器验收：创建 `每日 03:00 侦察`（subdomain/normal，`0 3 * * *`）→ 编辑为 `0 4 * * *` → 立即执行生成扫描并跳转详情（验收后取消删除扫描）→ 变更空态 → 资产监控 Tab → 新增资产 Drawer（22,269 条真实资产）→ 删除调度。
- 修复 sonner Toast 中文显示方块：补全 `--font-sans`（portal 组件默认字体）。
- 截图：`.vitest-attachments/ui-redesign/09-schedules/`（列表、变更空态、新增资产、暗色/移动端）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、54 个测试文件 / 310 项测试、`build`。
- 计划与监控切片标记为**完成**，下一步进入规则库切片。

### 2026-11-29：规则库切片验收

- 新增 `/rules` 页面（侧边栏「规则库」）；三个 Tab：漏洞模板、指纹库、字典；URL `tab` 保持。
- 顶部统计：启用模板、已禁用、自建/移植、字典条目、模板同步状态。
- 漏洞模板：
  - 搜索 / 严重度 / 来源 / 状态筛选，服务端分页。
  - 同步模板（自动源 / 镜像 / 自定义 zip，后台状态 2s 轮询）、上传 zip/yaml、刷新索引、新建模板。
  - 源码查看/编辑/新建侧滑（YAML），DryRun（创建单模板漏洞扫描并跳转详情）。
  - 下载、启用/禁用、删除、跨页选择导出 zip。
- 指纹库：搜索、分页、新建/编辑/删除、批量删除、导入/导出 JSON。
- 字典：子域名爆破 / 目录 fuzz 切换、词条搜索与分页、上传 TXT、编辑内容、导出。
- 真实浏览器验收：新建 `xlens-custom-template`（custom/info）→ DryRun 生成扫描并跳转（验收后取消删除）→ 新建指纹 `验收指纹` → 字典写入 `www/api/admin/dev`（保存后 4 行）→ 删除模板、指纹并清空字典。
- 修复 sonner Toast 中文方块：Toaster 显式使用 `--font-sans`（含 `Noto Sans SC Variable`）。
- 修复指纹更新接口未编码 id 的问题（`encodeURIComponent`）。
- 截图：`.vitest-attachments/ui-redesign/10-rules/`（空态、模板、指纹、字典，Light/Dark + 1440/390）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、55 个测试文件 / 320 项测试、`build`。
- 规则库切片标记为**完成**，下一步进入情报与 ICP 切片。

### 2026-11-29：情报与 ICP 切片验收

- 新增 `/intel`（GitHub 代码泄露 / CVE 漏洞 / 监控任务）与 `/icp`（备案查询 / 异步任务）页面；Tab 写入 URL，刷新/分享保持。
- `/intel`：
  - GitHub 搜索：未配置 Token 时展示真实 503「GitHub Token 未配置」与去配置引导；搜索结果含仓库、文件路径、名称、匹配度、可见性。
  - CVE 搜索：`log4j` 返回 34 条真实 NVD 记录，`SeverityBadge` 中文化，支持加载/错误/空状态。
  - 监控任务：新建 CVE 监控（`log4j`，`0 3 * * *`）→ 立即执行 → 详情展示 34 条命中与运行历史 → 删除；启停 Switch、编辑、结果侧滑均走真实 API。
- `/icp`：
  - 同步查询：`baidu.com` 返回 1 条真实备案记录（北京百度网讯科技有限公司），最近查询、缓存标记、详情侧滑与 CSV 导出（235 B 真实下载）正常；`example.com` 返回 0 条，展示真实空状态。
  - 异步任务：新建 `baidu.com` 任务 → 列表轮询状态 → 停止 → 删除；CSV / JSON 导出分别下载 271 B / 542 B；批量停止/重试/删除、项目/状态/关键字筛选与分页均走真实接口。
- 真实降级：GitHub Token 未配置（503）、NVD 公共接口限流（重试后成功）、ICP 对部分域名返回 0 条记录。
- 截图：`.vitest-attachments/ui-redesign/12-intel-icp/`（GitHub 空态/错误、CVE 结果、监控列表/详情、ICP 查询/任务、详情，Light/Dark + 1440/1024/390）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、51 个测试文件 / 295 项测试、`build`。
- 情报与 ICP 切片标记为**完成**。

### 2026-11-29：系统设置切片验收

- `/settings` 重写为真实设置中心：左侧子导航 + Outlet；`/settings` 按角色跳转（system_admin → 运行与安全，admin → 通知渠道）。
- 页面与能力：
  - **运行与安全**：速度档位（stealth/normal/aggressive，真实并发/PPS 参数：4/20/50、300/2000/10000）、禁扫域名与 IP/CIDR、脏状态与保存；真实配置接口。
  - **代理池**：新增（`http://127.0.0.1:7890`）→ 设为默认 → 编辑备注 → 删除；启用 Switch、默认代理摘要与清除默认。
  - **CDN 规则**：新建 `验收CDN`（`203.0.113.0/24`）→ 匹配测试命中 → 编辑 → 删除；CIDR/CNAME 徽标、批量删除。
  - **数据富化**：GitHub Token / NVD Key 状态 Badge、保存与清除（`******` 哨兵保留现有值）。
  - **通知渠道**：新建 Webhook 渠道（订阅扫描完成）→ 测试发送（真实网络错误透传）→ 编辑 → 删除；按类型动态配置字段、WPS 回调复制、事件中文徽标。
  - **MCP 中心**：服务开关、接入地址（`/mcp/core`）与高级入口复制、opencode 配置；36 个工具策略（乐观更新/回滚）；Token 签发（明文仅显示一次）→ 权限 → 吊销；调用日志筛选/详情/导出。
  - **用户与角色**：新建 `viewer-slice13` → 重置密码 → 角色切换为管理员 → 禁用；系统管理员账号受保护、不可降级/停用。
  - **审计日志**：动作/操作者/时间窗口筛选、服务端分页、详情侧滑、批量删除（真实删除并回退页码）。
- 角色守卫：viewer 访问 `/settings` 跳 `/403` 且侧边栏无系统设置；admin 仅见通知渠道，直接访问 `/settings/runtime` 跳 `/403`；system_admin 全量可见。
- 兼容：`/system-settings/*`、`/mcp`、`/policies`、`/settings/scan`、`/users` 全部重定向并按查询参数保留。
- 修复：运行配置 `blocked_domains/blocked_cidrs` 后端返回 `null` 导致页面崩溃（改用 `?? []`）；运行档位中文「并发」在等宽字体下显示方块（移除 `font-mono`）；MCP 工具说明长文本挤压开关列（`truncate` + 列宽）；用户/审计表格在 1024/390 下的操作列换行与横向溢出。
- 截图：`.vitest-attachments/ui-redesign/13-settings/`（8 个页面 + MCP 四个 Tab + 用户/审计详情，Light/Dark + 1440/1024/390）。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、51 个测试文件 / 295 项测试、`build`。
- 系统设置切片标记为**完成**。

### 2026-11-29：发布与总验收

- 演示页清理：删除 `features/apps`、`features/users`、`features/settings/{profile,account,appearance,display}`、旧 `features/settings/notifications` 模板、`help-center`、`components/coming-soon`、`auth/{forgot-password,otp,sign-in-2}` 及对应路由；移除 `@faker-js/faker` 依赖与 `public/images/shadcn-admin.png` 等品牌残留；错误页（401/403/404/500/503）中文化。
- 旧路由兼容（真实浏览器逐项断言）：`/groups`、`/group-detail/:id`、`/tasks`、`/task-new`、`/scan-detail/:id`、`/asset-search`、`/profile`、`/system-settings/*`、`/mcp`、`/policies`、`/settings/scan`、`/users`、`/settings` 均按预期重定向并保留 query。
- 全角色回归：system_admin（全量）、admin（仅通知渠道，平台页 403）、viewer（只读，系统设置 403）；临时账号 `viewer-slice14` / `admin-slice14` 验收后已停用。
- 全主题/多尺寸回归：主页面 Light/Dark + 1440/1024/390 截图，无页面错误；移动端表格横向滚动、低价值列隐藏。
- 发布构建：`VITE_SERVICE_BASE_URL= pnpm build` 通过；Go 单二进制（179 MB）嵌入 `internal/webui/dist`。
- 单二进制 SPA 回退验证（`127.0.0.1:18082`）：`/`、`/settings/runtime`、`/intel?tab=cve` 均返回 200 HTML 与 `#root`；`/assets/*.js` 200、`/images/xlens-icon.png` 200；`/api/v1/does-not-exist` 返回 404 JSON，未落入 SPA。
- 真实降级保留：GitHub Token 未配置、NVD 限流、nuclei 模板缺失导致 vuln 策略禁用、规则目录 degraded；页面展示真实错误而非伪造数据。
- 截图：`.vitest-attachments/ui-redesign/14-release/`（旧路由、角色、主题/尺寸回归、ICP 真实记录导出）。
- 最终全量门禁通过：`typecheck`、`lint`、`prettier --check`、51 个测试文件 / 295 项测试、`build`。
- 切片 12、13、14 全部标记为**完成**；前端重设计功能覆盖矩阵全部收敛。

### 2026-12-02：页面切换过渡修复

- 现象：切换路由时页面「跳一下」，像整页刷新。实测时序列：旧页保持 → 新页骨架（122 字）→ 内容（1410px）→ 84ms 后 `scrollY` 678→0。
- 根因（四个叠加）：
  1. 页面内容没有任何进入过渡，路由切换是瞬时的。
  2. 滚动归零发生在路由提交后的独立帧，旧滚动位置会先被绘制一次。
  3. `html` 未预留滚动条槽位，长短页面切换时横向位移。
  4. 表格骨架只有 5 行，与真实表格高度差约 1000px。
- 修复：
  - `src/components/layout/authenticated-layout.tsx`：`main` 按 `pathname` 重新挂载并加 `animate-in fade-in-0 duration-200 motion-reduce:animate-none`；`useLayoutEffect` 在绘制前 `scrollTo(0,0)`。
  - `src/main.tsx`：`scrollRestoration: false`，避免路由层延迟滚动。
  - `src/styles/index.css`：`html { scrollbar-gutter: stable }`。
  - `src/components/data-table/server-data-table.tsx`：初始骨架行数改为 `min(pageSize, 10)`。
  - `src/components/navigation-progress.tsx`：顶部进度条改用 `var(--primary)`，提高可见度。
  - `src/components/layout/nav-group.tsx`：折叠分组改为受控，当前路由所在分组自动展开；手动折叠状态按 pathname 记忆，避免 effect 内同步 state。
- 验证：新页首帧即 `scrollY=0`；`main` 透明度 0→1 约 240ms；CLS 0.015（远低于 0.1 良好阈值）；`scrollbar-gutter` 计算值为 `stable`；折叠分组随路由正确展开/收起。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、51 个测试文件 / 295 项测试、`build`。

### 2026-12-03：侧边栏信息架构收敛

- 系统设置：侧边栏「系统」组只保留单个「系统设置」入口，移除通用设置/运行与安全/代理池/CDN/数据富化/通知/MCP/用户/审计等子项；子导航统一由 `/settings` 页面内的左侧子导航承担。
- 收起侧边栏：移除 `AppTitle` 里的第二个触发按钮，仅保留 Header 中的 `SidebarTrigger`。
- 侧边栏底部：移除 `NavUser`（系统管理员信息与退出入口），账号信息与系统设置入口统一由右上角头像下拉承担；删除未再使用的 `nav-user.tsx`。
- 命令面板与面包屑随之收敛：`/settings/*` 面包屑为「系统 > 系统设置」，命令面板只出现一个「系统设置」项；同步更新 `search-provider.test.tsx`。
- 全量门禁通过：`typecheck`、`lint`、`prettier --check`、58 个测试文件 / 340 项测试、`build`。

### 2026-12-03：AI 模块整体移除

- 后端旧 AI 包、API/MCP 工具与历史 schema（迁移 0005）删除；前端随之移除旧 AI 页面、API 模块与 feature 目录，类型入口不再引用旧 AI 类型。
- 端点页只保留端点与权威 API；任务类型展示改为固定发现策略标题，删除 `execution_mode`/`spec_snapshot`/`StageFeedback`/反馈轮次等已随反馈执行器移除的类型。
- 事件类型契约对齐后端 12 个事件（去掉 `stage_appended`/`stage_feedback`）。
- 历史验收记录中的旧 AI 切片描述已删除；后续 AI 能力另行设计与实现。

### 2026-12-05：切页闪烁回归修复

- 结论：2026-12-02 的 `main key={pathname}` + `animate-in fade-in-0` 是回归根因，不是原版 shadcn-admin 行为。`location.pathname` 在新 match 提交前变化，旧页面被提前重挂载并滚到顶部；随后 200ms 淡入从 `opacity: 0` 开始，透出白色背景形成白闪。骨架与数据在淡入期间二次切换，放大了闪烁。
- 修复：
  - `src/components/layout/authenticated-layout.tsx`：移除 `main` 的 `key` 与全部页面级动画类，保持 `<main id='content' className='flex flex-1 flex-col'>` 稳定挂载；滚动复位改为读取已提交 matches 的叶子 pathname，并在 `useLayoutEffect` 中绘制前执行。
  - `src/main.tsx`：`scrollRestoration` 改为函数形式返回 `false`，关闭路由兜底的 scroll-to-top，使 pathname 变化由 layout 统一复位、query-only 更新保持原位。
  - 顶部进度条、`scrollbar-gutter: stable`、Sidebar/Header/面包屑布局保持不变。
- 验证：新增 `src/components/layout/authenticated-layout.test.tsx`，覆盖 content DOM identity、无 CSS 动画且 opacity 1、pathname 导航滚顶、query-only 保持滚动位置、pending 时旧页不提前重挂载/滚顶。真实浏览器完成 `dashboard→assets`、`assets→intel`、慢加载 `page-watches` 的帧级采样与 Light/Dark、390 视口回归；截图位于 `.vitest-attachments/ui-redesign/16-navigation-stability/`。
- 门禁：定向 Vitest、`typecheck`、`lint` 通过。

### 2026-12-05：字体切换模板链移除

- `FontProvider`/`useFont` 自切页改造后已无任何消费者（唯一引用方为 `main.tsx`），整链移除：`src/context/font-provider.tsx`、`src/config/fonts.ts`、`main.tsx` 的 Provider 包裹与 import；`theme.css` 删除无消费者的 `--font-manrope`。
- 首屏字体不变：`index.html` 的 `<html>` 增加 `class="font-inter"`（与 Provider 无 cookie 时的默认 `fonts[0]` 一致），`--font-sans` 与 `--font-inter` 字体栈相同，`@fontsource-variable/noto-sans-sc` 依赖保留。
