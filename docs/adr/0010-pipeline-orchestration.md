# ADR 0010: Pipeline 编排——受契约约束的结构化能力组合（人机统一）

日期: 2026-09-23
状态: 已接受

## 背景

ADR 0009 曾决定「不做 DAG 编辑器、不做用户自定义规则 DSL」，把 Discovery Strategy
收敛为唯一用户面概念，动机是防止产品滑向「工作流编排平台」、避免把引擎概念暴露给用户。

但产品主场景（BugBounty 找资产 / 护网红队外网信息收集）带来新需求：
- 红队老手需要把「子域爆破 + 特定 nuclei tag + 特定爬取深度 + 证书反哺」编排成
  可复用、可定时、可交接的作战单元；
- AI（MCP）需要一个**可生成、可校验、可运行、可交接给人评审**的结构化交付物，
  而不是每次现场 `append_stage` 拼装；
- 二者本质是同一个对象的两个视角——同一份 Pipeline 定义，人用表单/DAG 编辑，
  AI 用 JSON/YAML 生成。

因此需要在**不破坏 ADR 0004（类型契约、禁止自由谓词）与 ADR 0009（Strategy 仍是
默认推荐面）**的前提下，补上一层「可编排 Pipeline」。

## 决策

1. **「可编排」被约束为结构化能力组合，不是自由 DSL**。
   Pipeline 只能引用已注册的 capability 与 converter，编译期全量校验；
   无 shell、无脚本、无自由 where/tags 谓词；过滤语义只能通过新增注册 Converter
   表达（代码 + 单测）。ADR 0004 的底线不变。这也保证 AI 无法注入任意 PD 参数。

2. **三层产品面共存，共用同一执行内核**：
   - `Strategy`（默认、零配置，普通用户/Agent 首选，ADR 0009 不变）；
   - `Pipeline`（进阶、结构化组合，本 ADR 引入）；
   - 单能力工具（外科手术式精确入口）。
   三者最终都经 `planner→scheduler→queue→worker`，无旁路。

3. **Pipeline Spec 是「人机统一载体」**：
   - **DB 为主**存储规范副本（CRUD、版本、权限、seq 双寻址）；
   - **YAML/JSON 导入导出**作为可评审、可分享、可纳入版本库的交付物；
   - Spec 带 `schema_version`，加载时校验，跨版本名变更给出显式失效诊断。

4. **编译模型 `Spec → Compile → Template`**：
   复用既有 `pipeline.ValidateTemplate` 作为编译器后端（不新造执行语义）；
   Converter 由输入/输出类型**自动推断**，类型不匹配返回**结构化诊断**
   （定位到具体 stage/边 + 候选 Converter 列表），供人和 AI 自愈。

5. **Capability Option Schema（白名单）**：
   每个 capability 在契约注册表声明「可被 Spec 覆盖的选项字段及类型」；
   Spec 的 `options` 只能命中白名单，PD 原生参数不得出现在 Spec 中——守住
   「PD 参数不出 adapter」的架构铁律。

6. **注册表双源**：`builtin` + `DB`；内置 Pipeline 名保留，禁止自定义覆盖；
   Pipeline 拥有 `seq` 公开序号（与 project/scan 双寻址一致）。

7. **执行引擎增强（均为小切口，语义演进而非重写）**：
   `Optional` 生效（可选 stage 失败不拖垮下游）、`on_failure: abort|continue`、
   per-stage option 覆盖（按 stage 名，而非仅按 capability）、
   `StageTemplate.Batch` 接线（消除死字段）、
   feedback 改判「净新 job」（空批次不再消耗轮次）、
   scan 落 Spec 快照（可复现 / 克隆 / 重跑）。

8. **API/MCP 人机对等**：
   REST `POST/GET/PUT/DELETE /pipelines`、`POST /pipelines/validate`、
   `POST /pipelines/:id/estimate`、`GET /converters`；
   MCP `list/get/create/update/delete/validate/run_pipeline`、`list_converters`、
   YAML import/export。写操作 admin 级；模板分 global / project 两级。

9. **前端 DAG 可视化编辑器**（引入 `@vue-flow/core` + `dagre` 自动布局）：
   节点=stage、边=converter、拖拽能力面板、按 Option Schema 渲染属性表单、
   实时编译校验、estimate 试算、运行、YAML 导入导出。

## 后果

- Strategy 仍是默认与推荐入口；Pipeline 是其上的进阶能力，ADR 0009 的「用户不必
  理解引擎」依然成立（不理解引擎的人继续用策略）。
- 编排不引入新的执行语义：Spec 编译为既有 `Template`，可被既有调度/反馈/预算机制
  完整覆盖，风险面受限。
- 代价：`pipeline` 注册表由纯静态 map 变为 provider（builtin+DB）；planner 的
  capability-keyed 策略快照需扩展一层 stage-keyed 覆盖。
- M11 流程编排（定时调度 / 资产 diff / 通知渠道 / 报告导出）本 ADR 不涉及，
  待 Pipeline 编排稳定后单独立项。

## 修订记录

- 2026-09-23：初版。确立「结构化能力组合」编排模型、DB+YAML 载体、编译校验、
  Option Schema 白名单、DAG 编辑器形态；范围限定为单次扫描的 Pipeline 编排
  （不含跨扫描流程编排）。
