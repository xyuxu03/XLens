# ADR 0003: Scanner Core 控制面/执行面解耦 + PostgreSQL 持久化 Job Queue

日期: 2026-09-20
状态: 已接受

## 背景

Scanner Platform 的定位是"可控、可批量、可持续运行"：
进程内内存队列（per-capability chan + 内存 task/job map）在进程重启后无法恢复在途任务；
逐资产触发的反馈任务还会导致 job 数量膨胀。
需要一个持久化队列，并让控制面与执行面可以独立演进/部署。

## 决策

1. **控制面与执行面解耦**：Control Plane（REST/MCP/Service/Scheduler）与
   Worker Plane（WorkerPool/Rate/Adapter）以接口分离；MVP 同进程运行，
   未来可拆为独立 Worker 进程而不改契约。
2. **PostgreSQL 兼作持久化 Job Queue**：`job` 表承载队列语义——
   `FOR UPDATE SKIP LOCKED` 领取、`lease_owner/lease_expires_at` 租约、
   `heartbeat_at` 续租、reaper 回收过期租约（attempt++，超限置 dead）。
   不引入 Redis/Kafka 等额外基础设施；若 PG 未来成为瓶颈再评估外移。
3. **Job 粒度显式受控**：Job = 批量强类型输入（batch_size），
   `min_batch`/`max_jobs_per_stage` 防止无限细化；
   port_scan 的 Job 单位是整个 CIDR shard（≤65536 地址）。
4. **Worker 领取消极轮询改为 LISTEN/NOTIFY + 长轮询**，reaper 低频（15–30s）+
   部分索引，避免 PG 热轮询成为调度瓶颈。

## 后果

- 重启可恢复、worker 崩溃可恢复、partial result、pause/resume 具备存储基础。
- 单二进制 + PG 的运维形态不变；横向扩展路径（多 Worker）被预留但不提前实现。
- `job/scan/scan_stage` 等表随实现落地；mem 实现保留供单测。
