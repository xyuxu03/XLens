# ADR 0005: Observation 扫描历史模型 + Policy 四拆 + 层级限速

日期: 2026-09-20
状态: 已接受

## 背景

资产时间线若只有 `first_seen/last_seen`，无法表达"443 在 T1 open、T2 closed"这类
扫描历史，重扫 diff / 资产变化检测无从实现。
扫描配置若把速度控制与能力参数混在一起，会演化成巨型配置。
平铺限速不能防止单目标被打爆；pause 只停领新 job 会让"已 Paused"的任务继续发包。

## 决策

1. **Observation（append-only）**：`(scan, stage, capability, subject_ref, state, attrs, observed_at)`
   记录每次扫描观察；资产表存 latest，时间线存 Observation。
   粒度：每 (scan, stage, subject) 至多一条；幂等键
   `(scan,stage,subject,state,time_bucket)`；按项目配置 retention。
2. **ScanPolicy 四拆**：
   `ExecutionPolicy`（concurrency/qps/pps/timeout/retry/batch/delay，per capability）、
   `CapabilityOptions`（per capability 强类型 option schema，由能力注册表拥有）、
   `TargetPolicy`（scope_enforcement strict|detect、max_targets、expansion budget、include/exclude）、
   `PipelineOptions`（反馈轮数/预算/pause 默认模式）。
3. **层级令牌桶限速**：`global → scan → target-group(/24 或根域) → host`，
   逐层取 token；**跨 Scan 共享**（重叠 scan 不能各自限速）。
   host/group 桶用分片 map + TTL/LRU 淘汰控制内存。
4. **Pause 语义两种**：`pause_drain`（停领新 job，running 跑完）与
   `pause_graceful`（额外 cancel running ctx，被中断 job 重新入队、attempt++、
   保留 partial）；Scan 增加 `pausing` 过渡态。PD 工具取消为 best-effort + grace deadline。

## 后果

- 重扫 diff、端口/服务变化、资产出现/消失、置信度衰减成为一等能力。
- Policy 的对外 API 契约在四拆后冻结，避免后期 breaking change。
- 限速具备单目标保护；实现复杂度集中在 rate 包的桶淘汰策略。
