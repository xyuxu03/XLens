# ARL-Next 深度调研报告

> 调研对象：`/home/xyuxu/workspace/参考项目/扫描工具/ARL-Next-main`（v1.4.5，2026-11-05）
> 调研目的：为 XLens 的架构演进、调度体系、前端体验与 MCP 能力建设提供可验证的参考
> 调研方式：源码逐文件阅读 + 子系统交叉核对；文中引用均为 `文件:行号` 的真实代码证据
> 说明：本报告只做客观拆解与对标建议，不评价项目商业价值，也不构成对第三方代码的修改

---

## 0. 结论先行

ARL-Next 是在经典 ARL（资产侦察灯塔）基础上做工程化重构的资产测绘平台。它最值得 XLens 借鉴的不是某个扫描器，而是**四套工程机制**：

1. **薄 Worker + 厚编排**：Celery 只负责“取任务、调函数”，真正的阶段编排、容错、心跳、统计都收敛在 `tasks/*.py` + `services/commonTask.py`。每个扫描阶段都在 `safe_phase` 里执行，**单阶段失败不终止整任务**，失败信息落库继续后续阶段。
2. **预建工单 + Worker 收养**：任务先以 `waiting` 落库再入队，Worker 启动后“收养”这条记录。好处是排队期可见、可停止、可删除、可审计；代价是需要严格处理“预建后派发失败”的回滚。
3. **多层资源隔离而非单点限流**：轻/重/GitHub 三队列 → 每类 Worker 独立进程池 → `--max-memory-per-child` 进程级熔断 → `oom_score_adj` 内核级牺牲顺序 → 宿主机 Swap/内核参数。XLens 目前是单进程内调度，这一套思路可直接映射为“队列分级 + 并发配额 + 单任务资源预算”。
4. **状态机与竞态的显式收口**：停止任务时 Web 端先 `revoke` 成功再写 `STOP`；Worker 的 SIGTERM 处理器**故意不写 STOP**，依赖 `acks_late` 重投递后由 `run_task` 看到 `STOP` 再跳过；失败处理器用 MongoDB 条件更新做 CAS，避免覆盖用户手动停止。这是一套经过真实故障打磨的“分布式状态一致性”范式。

**对 XLens 的一句话判断**：XLens 的 Go 单二进制 + SQLite + `planner→scheduler→queue→worker→exec→reduce→merger` 已经具备更干净的分层；ARL-Next 的价值主要在**长周期资产监控（scope/scheduler/周期任务）**、**任务可观测性（阶段/心跳/日志流）**、**MCP 治理（Key/Scope/配额/审计）**、**资产库与任务结果双命名空间**这四块，可作为 XLens 下一阶段的功能补齐清单。

---

## 1. 项目概览

| 维度 | 事实 | 证据 |
|---|---|---|
| 版本 | v1.4.5（2026-11-05） | `version.txt` |
| 后端 | Python 3.13 + Flask + flask-restx + Celery + MongoDB 7 | `backend/requirements.txt`、`backend/app/main.py:1-22` |
| 前端 | Vue 3.5 + Vite 5 + Ant Design Vue 4 + ECharts + vue-i18n | `frontend/package.json:1-45` |
| 队列 | RabbitMQ 3（amqp） | `backend/config.yaml.example:9` |
| 执行引擎 | Nmap 7.95、massdns v1.1.0、nuclei 3.11、Puppeteer 截图服务 | `Dockerfile.prod:28-70` |
| 代码规模 | 后端 app 约 4.6 万行 Python；前端 15 个业务视图 + Layout，约 84 个 Vue/JS 文件 | `find backend/app -name '*.py' | xargs wc -l` |
| 部署 | Docker Compose：前端 Nginx、Web、Worker、MCP、Puppeteer、MongoDB、RabbitMQ、OSINT、Autoheal 共 9 个服务 | `docker-compose.prod.yml:10-213` |
| 协议 | REST `/api` + OpenAPI `/api/doc` + 原生 MCP（SSE + Stdio） | `backend/app/main.py:20-21`、`docs/API_GUIDE.md:290-332` |

### 1.1 目录职责

```
backend/
  app/
    main.py            Flask 入口，注册 50+ namespace
    celerytask.py      Celery app + 17 个 action 分发 + 失败/信号处理
    scheduler.py       自研常驻调度守护（周期任务/监控/GitHub/威胁情报/僵尸收敛）
    config.py          静态配置 + MongoDB 动态配置（ConfigMeta 元类）
    routes/            50+ REST namespace（task/task_schedule/scheduler/asset_*/mcp/nuclei/...）
    tasks/             domain/ip/poc/scheduler/github/github_threat_monitor 编排层
    services/          40+ 能力实现（massdns/portScan/fetchSite/nuclei/npoc/wih/...）
    helpers/           任务下发、范围校验、策略、cron、资产组
    modules/           数据对象与枚举（DomainInfo/IPInfo/TaskStatus/CeleryAction）
    utils/             连接、日志、时间、CDN、证书、推送、性能配置
  ARL-NPoC/            Python PoC 框架（xing）与插件
  osint_service/       独立 OSINT 微服务（ICP/企业信息）
frontend/src/          Vue 3 控制台（17 个视图 + 组件 + i18n）
mcp-server/            独立 MCP server 脚本与文档
tools/                 备份、GeoIP、MCP 验证、内存观测等运维脚本
```

---

## 2. 总体架构与部署拓扑

### 2.1 数据流

```
浏览器 ──HTTPS(5173)──> Nginx ──/api/*──> Gunicorn Web(5000) ──> MongoDB
                                   │                │
AI Agent ──SSE /mcp/sse──> arl-mcp(5005)            ├──HTTP(16181)──> OSINT 微服务
                                   │                │
                                   └──> RabbitMQ ───┴──> Celery Workers
                                        arltask / arltask_heavy / arltask_light / arlgithub
                                                              │
                                                              ├──> Puppeteer(3000) 截图
                                                              └──> Nmap/massdns/nuclei/PoC 子进程
```

关键点：

- **Nginx 是唯一入口**：TLS 终止、静态资源、`/api` 反代、`/mcp/sse` 长连接、`/update_stream` 升级日志都在这层处理（`frontend/default.conf.prod`）。
- **Web 与 Worker 彻底分离**：Web 容器只跑 Gunicorn（4 worker × 4 threads，`--preload`、`--max-requests 1000`），不消费队列（`backend/start_web_prod.sh:31`）；Worker 容器不暴露 HTTP（`docker-compose.prod.yml:37-68`）。
- **OSINT 不走 Celery**：企业/ICP 查询由 Web 通过 HTTP 直调独立容器，避免长耗时外部 API 阻塞扫描队列（README 架构说明；`NO_PROXY` 中列出 `osint-service`）。
- **MCP 独立容器**：`arl-mcp` 与 Web 同镜像不同启动脚本，原生 asyncio SSE 服务（`backend/start_mcp_prod.sh`）。
- **Autoheal**：带 `autoheal=true` 标签的 worker 由独立容器探活重启（`docker-compose.prod.yml:131-132, 200-213`）。

### 2.2 进程与资源编排

| 容器 | 内存预留 | oom_score_adj | 说明 |
|---|---:|---:|---|
| arl-web | 256m | 0 | Gunicorn API |
| arl-worker | 512m | 500 | 三类 Celery worker + beat + 调度守护 |
| arl-puppeteer | 256m | 300 | 无头截图 |
| arl-mcp | 64m | 默认 | SSE 长连接 |
| mongodb | 512m | -500 | `--wiredTigerCacheSizeGB 1` |
| rabbitmq | 128m | -500 | `consumer_timeout 2592000000` |
| arl-frontend | 64m | 默认 | Nginx |
| osint-service | 64m | 默认 | ICP/企业情报 |
| autoheal | 32m | 默认 | 容器自愈 |

设计意图：**不设 `mem_limit`，只用 `mem_reservation` + OOM 优先级**，让内核在整机内存紧张时按“puppeteer → github worker → 扫描 worker → web → 基础设施”的顺序牺牲，而不是让单个容器被硬限制卡死。这是 README 中“解除不合理内存硬限制”的具体落点（`docker-compose.prod.yml` 注释与 `start_worker_prod.sh:56-71`）。

---

## 3. 后端分层与请求生命周期

### 3.1 Flask 入口与 API 组织

- `backend/app/main.py` 创建 `Flask` + `flask_restx.Api(prefix="/api", doc="/doc")`，统一 `ApiKeyAuth`（Header `Token`），注册 **50+ namespace**（`main.py:23-77`）。
- 另有一个独立 Blueprint `github_threat`（`main.py:79-80`），说明该项目允许“restx + 原生 blueprint”混用。
- 启动时执行 `arl_update()`（`main.py:82`），做数据库索引与 schema 的增量迁移。

### 3.2 配置体系：静态 + 动态

`backend/app/config.py` 是该项目比较有代表性的设计：

- **静态配置**：`config.yaml`（运行时）> `backend/config.yaml` > `config.yaml.example` 的回退链，容器启动脚本用 `sed` 把 `127.0.0.1` 改写为容器网络别名（`start_web_prod.sh:21-23`）。
- **动态配置**：`ConfigMeta.__getattr__` 拦截 `DYNAMIC_PROPERTIES`（FOFA Key、推送、查询插件、并发等 30+ 项），运行时从 MongoDB `system_config.general_config` 读取（`config.py:92-124`）。
- **跨进程缓存失效**：30 秒 TTL + `_config_cache_version` 递增版本号；写入方 `bump_system_config_version()`，各 Gunicorn worker 下次读取发现版本变化即回源（`config.py:9-90`）。这是“多进程本地缓存一致性”的一个低成本解法。

### 3.3 请求生命周期（以创建扫描任务为例）

```
routes/task.py POST /
  → helpers/task.py build_task_data()     参数校验/类型归一/黑名单/范围校验
  → helpers/task.py submit_task_task()    目标拆分（域名逐个、IP 合并）
  → helpers/task.py submit_task()
      1) insert task(status=waiting)      先落库，保证可见
      2) apply_async(queue=light/heavy)   入队
      3) update celery_id                 回写消息 ID
      4) except: delete_one(_id, waiting) 精确回滚
  → celerytask.arl_task → run_task()      Worker 侧分发 17 种 action
  → tasks/domain.py DomainTask.run()      阶段编排
```

**“先落库、再入队、失败精确回滚”** 是贯穿全项目的任务创建模式（`helpers/task.py:166-248`）。监控任务则进一步采用“预建 waiting 工单 + Worker 收养”：调度器先插入 `task`，Worker 拿到 `task_id` 后 `update` 为 running，而不是重新 `insert`（`scheduler.py:327-347`、`tasks/scheduler.py:142-149`）。

---

## 4. 扫描流水线

### 4.1 域名任务（`DomainTask`）

入口：`backend/app/tasks/domain.py:1266-1311`。阶段顺序如下，每个阶段都由 `safe_phase` 包裹：

| # | 阶段 | 方法 | 做什么 | 关键实现 |
|---|---|---|---|---|
| 1 | `domain_brute` | `domain_brute()` | 2 万字字典 + massdns 爆破；双随机探测泛解析；CNAME 跟随；动态 IP/自指 CDN 过滤；同记录收敛阈值 200 | `domain.py:623-657`、`utils.is_dynamic_ip_edge_domain` |
| 2 | `dns_query_plugin` | `dns_query_plugin()` | 14 个内置查询插件（alienvault/anubis/certspotter/chaos/crtsh/fofa/hackertarget/hunter_qax/quake_360/rapiddns/securitytrails/virustotal/wayback/zoomeye，可按配置启用） | `services/dns_query.py:129-167`、`services/dns_query_plugin/` |
| 3 | `arl_search` | `arl_search()` | 用系统历史库碰撞同根域名 | `utils.arl_domain` |
| 4 | `alt_dns` | `alt_dns()` | 基于已发现子域词频 + 字典做组合变种；泛解析 >300 时跳过 | `domain.py:351-445`、`730-764` |
| 5 | `recursive_domain_brute` | `recursive_domain_brute()` | 对 `api/dev/test/gateway/…` 等高价值三级域做 Top300 递归，最多 10 个 | `domain.py:979-1031` |
| 6 | `search_engines` | `search_engines()` | 搜索引擎结果提取域名与 URL | `domain.py:1159-1215` |
| 7 | `port_scan` | `port_scan()` | Nmap 端口/服务/OS 探测；CDN IP 可跳过；结果按 `task_id+ip` upsert | `domain.py:766-775`、`services/portScan.py` |
| 8 | `ssl_cert` | `ssl_cert()` | 证书抓取；**从 SAN/CN 反哺子域名**，继续入库 | `domain.py:852-885`、`services/fetchCert.py` |
| 9 | `find_site` | `find_site()` | 由 IP:Port 构造 URL 并探活；https 优先去重 | `domain.py:777-784`、`services.checkHTTP/probeHTTP` |
| 10 | `WebSiteFetch.run()` | 站点子流水线 | 见 4.3 | `services/commonTask.py:1131-1157` |
| 11 | `process_wih_domains` | 同名 | WIH 从页面/JS 提取的新域名 → 解析 → 探活 → 再跑站点子流水线（循环直到无新增） | `domain.py:1217-1264` |
| 12 | `find_vhost` | `find_vhost_vuln()` | Host 碰撞（私域 + 公网 IP） | `services/findVhost.py` |
| 13 | `npoc_service_detection` | 同名 | Python 协议识别插件（跳过 80/443/843） | `services/npoc.py` |
| 14 | `poc_run` | `risk_cruising()` | Python PoC（漏洞/弱口令/协议识别） | `ARL-NPoC` |
| 15 | `weak_brute` | `brute_config()` | 弱口令插件 | `run_risk_cruising` |
| 16 | `file_leak` | `file_leak()` | 目录/文件泄露（Top2000 字典） | `services/fileLeak.py` |
| 17 | `nuclei_scan` | `nuclei_scan()` | **故意放最后**，防止高并发把目标打挂/触发封禁 | `commonTask.py:1057-1066` |
| 18 | `common_run` | 统计+同步+推送 | `stat_finger`、`cip`、`task.statistic`、资产组同步、消息推送 | `commonTask.py:196-200` |

值得注意的工程细节：

- **泛解析判定**：双随机子域解析，两次 IP 集合相同才认定为泛解析（`domain.py:590-609`），比单次探测更抗 CDN 随机节点误判。
- **CNAME 跟随但受限于根域**：只把仍在 `base_domain` 下的 CNAME 目标纳入候选（`domain.py:79-84`）。
- **同记录收敛**：同一记录值出现超过 `DOMAIN_MAX_MAP_COUNT=200` 次即丢弃，专治 CDN/统一网关导致的“几十万子域指向同一 IP”（`domain.py:476, 635-657`）。
- **TLS SAN 反哺**：证书抓取不是终点，而是下一轮子域发现的输入（`domain.py:873-885`）。这与 XLens README 中“TLS SAN 反哺”思路一致。
- **阶段容错**：`safe_phase` 捕获异常后只写 `error_msg` 和 `{phase}_error`，**任务继续**（`commonTask.py:84-103`）。这是“资产测绘要尽量拿结果”的取舍，与漏洞扫描的 fail-fast 语义不同。

### 4.2 IP 任务（`IPTask`）

入口：`backend/app/tasks/ip.py:266-335`。顺序更短：

```
port_scan → service_detection → ssl_cert → find_site(IP→URL 探活)
→ WebSiteFetch.run() → npoc_service_detection → poc_run → file_leak
→ weak_brute → nuclei_scan → task_stats/sync_asset
```

与域名任务的差异：

- 不做域名爆破/AltDNS/查询插件；`ip_type` 区分 PUBLIC/PRIVATE，公网 IP 才查 GeoIP ASN/City（`ip.py:96-110`）。
- 自动计算 `c_segment`（/24），为 C 段统计与展示做准备（`ip.py:111`）。
- 证书 `md5` 指纹单独提取（`ip.py:196`）。
- `WebSiteFetch` 不传 `scope_domain`，因此 WIH 发现的域名不做同根限制（`ip.py:293-295`）。

### 4.3 站点子流水线（`WebSiteFetch`）

入口：`services/commonTask.py:1131-1157`。这是“一个站点上跑什么”的标准答案：

```
fetch_site            HTTP 探活 + 标题/状态/响应头 + 指纹 + 证书
  ├─ filter_catch_all_by_control_probe()  双随机 Host 对照，识别泛解析/默认后端
  └─ filter_catch_all_vhost()              传统聚类兜底（SimHash）
site_identify         Wappalyzer/WebAnalyze 指纹补充
save_site_info        upsert + 监控 diff + 反哺 service 资产
site_capture          Puppeteer 截图（强制）
site_spider           静态爬虫 → page_fetch → url 资产
run_web_info_hunter   WIH 敏感信息/域名/JS 接口提取
```

并发模型：`BaseThread` 用 `Semaphore(concurrency)` + 每目标一个线程 + `contextvars.copy_context()` 传递上下文（`services/baseThread.py:11-77`）。这是 Python 侧“有界并发 + 简单限流”的典型实现，不是 asyncio。

**泛解析/默认后端识别**是站点层最值得借鉴的部分：

- 第一道：对同一 IP 随机生成 Host 发请求，与目标 Host 的响应做状态码/标题/正文长度/SimHash 对比，相似即判定 catch-all（`commonTask.py:601-800`）。
- 第二道：对无法建立基准的站点做聚类兜底（`commonTask.py:903-984`）。
- 命中 catch-all 的站点进入 `catch_all_sites`，**不参与 PoC/文件泄露**（`commonTask.py:1019-1030`），避免把默认页当漏洞打。

### 4.4 风险巡航与监测任务

- **风险巡航（risk_cruising）**：不重新做资产发现，直接对已有站点/服务跑 PoC/弱口令/Nuclei（`tasks/poc.py`）。
- **域名/IP 监控（monitor）**：复用 `DomainTask`/`IPTask`，但 `task_tag="monitor"`，跳过部分入库、走 `sync_asset(update_flag=True)` 做增量更新与差异推送（`tasks/scheduler.py`）。
- **资产站点更新 / WIH 更新**：独立轻任务，仅刷新已有资产组的站点信息或 WIH 记录（`services/asset_site_monitor.py`、`asset_wih_monitor.py`）。

---

## 5. 调度与任务生命周期

> 本节基于对 `celerytask.py`、`scheduler.py`、`start_worker_prod.sh`、`helpers/task*.py`、`tasks/scheduler.py` 的逐行核对。

### 5.1 Celery 拓扑

```python
# backend/app/celerytask.py:12-23
celery = Celery('task', broker=Config.CELERY_BROKER_URL)
celery.conf.update(
    task_acks_late=True,
    worker_max_tasks_per_child=50,
    broker_connection_retry_on_startup=True,
    task_soft_time_limit=2592000,   # 30 天
    task_time_limit=2592300,
    worker_prefetch_multiplier=1,
    broker_transport_options={...},
)
```

- **Broker**：RabbitMQ；**不配置 result_backend**，任务状态以 MongoDB `task`/`github_task` 为唯一事实源。
- **队列**：`arltask`（默认）、`arltask_heavy`（重扫描）、`arltask_light`（FOFA/站点更新/WIH/同步）、`arlgithub`（GitHub 情报）（`modules/__init__.py:339-343`）。
- **Worker 启动**（`start_worker_prod.sh:76-98`）：

| Worker | 队列 | 默认并发 | `max-tasks-per-child` | `max-memory-per-child` | oom adj |
|---|---|---:|---:|---:|---:|
| light | `arltask_light` | 1（可配） | 50 | 300 MB | 500 |
| heavy | `arltask,arltask_heavy` | 1（可配） | 5 | 500 MB | 500 |
| github | `arlgithub` | 1（可配） | 100 | 300 MB | 700 |

- **Celery beat 空转**：`start_worker_prod.sh:100` 启动了 beat，但全仓没有 `beat_schedule` 定义；所有周期逻辑都在自研 `python3 -m app.scheduler` 中（`start_worker_prod.sh:103`）。这是一个容易误判的点：看到 beat 不代表用 beat。
- **RabbitMQ consumer_timeout** 设为 2592000000 ms（30 天），与 Celery 软/硬超时对齐，避免长任务被 broker 误判失联（`docker-compose.prod.yml:184`）。

### 5.2 任务模型与状态机

**状态枚举**（`modules/__init__.py:229-282`）：

```
TaskStatus:         waiting / running / done / error / stop
TaskScheduleStatus: done / scheduled / stop / error
TaskTag:            task / monitor / risk_cruising
TaskType:           ip / domain / risk_cruising / asset_site_update / fofa / asset_site_add / asset_wih_update
SchedulerStatus:    running / stop
AssetScopeType:     domain / ip
```

**关键设计**：运行期间 `status` 不是固定的 `"running"`，而是被**阶段名覆盖**：`domain_brute`、`port_scan`、`fetch_site`、`poc_run`、`nuclei_scan`……（`services/baseUpdateTask.py:10-15`）。因此统计接口必须区分 `include_stage_statuses`：

- `False` 时，阶段名只计入 `total`，不计入任何桶，导致 `total ≠ 各状态之和`；
- `True` 时，所有非终态、非 waiting 的值归入 `running`，总量才闭合（`utils/task_statistics.py:4-26`）。

**状态流转**：

```
waiting ──Worker 收养──> <阶段名> ──> done
   │                        ├──> error（异常/失败信号/看门狗）
   │                        └──> stop（人工停止）
   └──> stop（无 celery_id 的僵尸任务，直接标记）
```

**17 种 CeleryAction**（`modules/__init__.py:346-370`）通过 `run_task` 的 `action_map` 分发（`celerytask.py:280-355`）。新增任务类型 = 新增一个 action + 一个处理函数，模式很直接。

### 5.3 自研调度守护（`app.scheduler`）——真正的调度核心

`run_forever()` 每 **58 秒**执行一轮，依次驱动五类调度（`scheduler.py:677-719`）：

```python
while True:
    threat_intelligence_scheduler()   # CVE/工具/黑客动态
    asset_monitor_scheduler()         # 资产组域名/IP 监控
    github_task_scheduler()           # GitHub 代码泄露监控
    task_schedule.task_scheduler()    # 用户计划任务（一次性/周期）
    icp_auto_group_scheduler()        # 企业测绘完成后的自动建组
    ...
    time.sleep(58)                     # 注释：不能超过 60s，否则 GitHub 任务跑不起来
```

#### 5.3.1 资产监控：overlap 保护 + 作用域自愈

`asset_monitor_scheduler()`（`scheduler.py:254-388`）每次查询 `status=running and next_run_time <= now`，对每条做四道守卫：

1. **scope 存在性**：`InvalidId` 或 scope 不存在 → 删除孤儿 scheduler；数据库瞬时错误 → 本轮跳过，不误删。
2. **目标仍在 scope 内**：IP 组合目标拆分后逐一校验；全部被移出则删 scheduler。
3. **重入保护**：同一 scheduler 已有未终态任务 → 只推进 `next_run_time`，不派发（`scheduler.py:304-316`）。
4. **派发失败回滚**：先插 `waiting` 任务，`apply_async` 失败则删掉该任务再抛（`scheduler.py:362-368`）。

**无追赶（no catch-up）**：`next_time = now + interval`，以当前时间为基准，停机期间错过的轮次直接丢弃，避免恢复瞬间补跑洪峰（`scheduler.py:370-379`）。

#### 5.3.2 计划任务：先落库、后提交

`task_scheduler()`（`helpers/task_schedule.py:14-41`）处理两种：

- `recurrent_scan`：`CronTab(cron).next() < 60` 且距上次运行 > 180 秒才触发；最小间隔强制 6 小时（`utils/cron.py:5-31`）。
- `future_scan`：`0 < start_time <= now` 触发。

`run_recurrent_scan()` 的顺序很关键（`helpers/task_schedule.py:81-95`）：

```python
item["next_run_date"] = get_next_run_date(item["cron"])
item["run_number"] += 1
item["last_run_time"] = int(time.time())
conn('task_schedule').find_one_and_replace(query, item)
# 先推进 next/last_run，再提交任务
submit_task_schedule(item)
```

即使提交失败，也不会在下一轮 58 秒循环里重复触发。`future_scan` 同理，先把状态置 `done` 再提交，天然只执行一次。

#### 5.3.3 时区

所有 `CronTab` 调用均显式 `default_utc=False`，依赖容器 `TZ=Asia/Shanghai`；`next_run_time` 存 epoch、`next_run_date` 存可读字符串，前端可直接展示与排序。

### 5.4 生命周期：创建、执行、停止、失败、清理

#### 创建与入队

`helpers/task.py:166-248` 的三步不可交换：

```python
insert task(status=waiting)             # 1. 先落库
celery_id = apply_async(queue=...)      # 2. 入队
update {celery_id}                      # 3. 回写
except: delete_one({_id, status:waiting})  # 4. 精确回滚
```

#### 执行

- `run_task` 先做**终态检查**：若任务已是 `stop/error/done`，除 4 个“完成后仍可执行”的 action（同步资产、站点更新、WIH 更新、新增站点）外一律跳过（`celerytask.py:320-338`）。
- 重投递重跑前，对 `domain_task/ip_task/risk_cruising/fofa_task` 执行 `clean_task_data(task_id)`，清掉上次半途数据（`celerytask.py:340-341`）。
- 每 60 秒心跳写 `last_updated`（`TaskHeartbeat`，`commonTask.py:23-78`）。

#### 停止（最精妙的一段）

Web 端（`routes/task.py:326-365`）：

```python
if status in [done, stop, error]: return TaskIsDone
if not celery_id:
    set status=stop; return Success        # 僵尸任务柔性退出
control.revoke(celery_id, signal='SIGTERM', terminate=True)
except: return Error(...)                  # revoke 失败不写 STOP
set status=stop
```

Worker 端（`celerytask.py:266-277`）：

```python
def sigterm_handler(signum, frame):
    # 故意不写 STOP：中断后任务保持 RUNNING，
    # 让 RabbitMQ 重投递时能重新执行/恢复
    utils.exit_gracefully(signum, frame)
```

配合 `acks_late=True`：

1. Web 先 `revoke` 成功，再写 `STOP`；
2. Worker 被杀时消息未 ack，RabbitMQ 重投递；
3. 新 Worker 在 `run_task` 看到 `STOP` 直接 return，停止真正生效；
4. 若用户是“重启”而非“停止”，重投递时状态仍为 RUNNING，则先 `clean_task_data` 再重跑。

这套设计解决了“信号先到、状态后到”的竞态，是分布式任务停止的可靠范式。

#### 失败与 OOM

`@task_failure` 处理器（`celerytask.py:80-205`）：

- 识别 `WorkerLostError` / `signal 9` / `SIGKILL` / `exitcode 137` 为 OOM 强杀；
- 先查 `DONE/STOP` 跳过，再用 `status $nin [DONE, STOP]` 做条件更新（CAS），避免覆盖用户手动停止；
- 写 `syslog`（OOM 为 `CRITICAL`，含排查指引）；
- 临时文件清理放到 daemon 线程，避免 Celery 主进程同步 I/O 阻塞 RabbitMQ 心跳。

看门狗 `cleanup_zombie_tasks()`（`scheduler.py:523-632`）每 10 分钟巡检：

- 用了 `celery.control.inspect(timeout=5).active()` 双重确认；
- 1800 秒心跳窗口内活跃的任务不收敛；
- 确认为僵尸后置 `ERROR` + 写 syslog，监控任务额外把 scheduler 的 `next_run_time` 推到 60 秒后；
- **严禁物理删除任务记录**，保留审计。

#### 清理职责分离

| 函数 | 清理内容 | 调用时机 |
|---|---|---|
| `clean_task_data` | 13 张结果表 + 截图目录 | 重投递重跑前 |
| `clean_task_tmp_files` | 仅截图目录 + 临时文件，不动 MongoDB | 失败后、僵尸收敛 |
| `cleanup_zombie_tasks` | 状态收敛 + 审计日志 | 启动、每 10 分钟 |
| `cleanup_orphan_tmp_files` | 7 天以上孤儿临时文件 | 启动、每小时 |

### 5.5 统计与可观测性

- **任务统计**：`task.statistic = {domain_cnt, ip_cnt, site_cnt, ...}`，13 张表计数（`utils/arl.py:81-98`）。
- **阶段耗时**：`BaseUpdateTask.update_services` 每次 `$push service {name, elapsed}`，前端据此画阶段条。
- **syslog 集合**：`contextvars` 注入业务 `task_id`，自定义 `MongoSyslogHandler` 批量写 Mongo（队列 2000 条、50 条/批、写满丢弃保护主线程），见 `utils/__init__.py:132-261`。
- **统计口径对齐**：`active = running + waiting`、`abnormal = error + stop`，卡片数字与列表筛选共用后端判定（`routes/task.py:150-158`）。
- **统计自愈**：列表接口发现 `statistic` 缺失或过期时实时重算并写回（`routes/task.py:179-193`）。

### 5.6 并发治理与资源隔离

`utils/performance_config.py` 把四类并发收敛到 `system_config.performance`：

```python
celery_heavy_concurrency  (1, 128)
celery_light_concurrency  (1, 256)
osint_concurrency         (1, 128)
github_concurrency        (1, 64)
```

它是**Worker 进程数**，不是单任务内发包并发；后者由 `DOMAIN_BRUTE_CONCURRENT`、`ALT_DNS_CONCURRENT` 等控制。改配置需重启 worker 容器，非热更新（`start_worker_prod.sh:28-53`）。

三层隔离：

1. **队列隔离**：轻/重/GitHub 物理分池，慢任务不挤占快任务。
2. **进程级内存熔断**：`--max-memory-per-child` + `--max-tasks-per-child`，任务结束后回收子进程。
3. **内核 OOM 优先级**：github worker adj=700（优先牺牲），扫描 worker adj=500，web=0，puppeteer=300，Mongo/RabbitMQ=-500；宿主机再配 2GB Swap、`vm.swappiness=10`、`vm.overcommit_memory=1`（`start-prod.sh:254-313`）。

---

## 6. 数据模型与资产治理

### 6.1 双命名空间：任务成果 vs 资产库

ARL-Next 在 API 与存储上都严格区分两套数据（`docs/API_GUIDE.md:131-145`）：

| 资产类型 | 任务成果（按 `task_id`） | 资产库（按 `scope_id`） |
|---|---|---|
| 子域名 | `/api/domain/` → `domain` | `/api/asset_domain/` → `asset_domain` |
| IP | `/api/ip/` → `ip` | `/api/asset_ip/` → `asset_ip` |
| Web 站点 | `/api/site/` → `site` | `/api/asset_site/` → `asset_site` |
| URL | `/api/url/` → `url` | `/api/asset_url/` → `asset_url` |
| 证书 | `/api/cert/` → `cert` | `/api/asset_cert/` → `asset_cert` |
| 服务 | `/api/service/` → `service` | `/api/asset_service/` → `asset_service` |
| 文件泄露 | `/api/fileleak/` → `fileleak` | `/api/asset_fileleak/` → `asset_fileleak` |
| 漏洞 | `/api/vuln/` → `vuln` | `/api/asset_vuln/` → `asset_vuln` |
| NPoC 服务 | `/api/npoc_service/` → `npoc_service` | `/api/asset_npoc_service/` |
| Nuclei | `/api/nuclei_result/` → `nuclei_result` | `/api/asset_nuclei_result/` |
| WIH | `/api/wih/` → `wih` | `/api/asset_wih/` → `asset_wih` |
| C 段 | `/api/cip/` → `cip` | `/api/asset_cip/` → `asset_cip` |
| 指纹统计 | `/api/stat_finger/` → `stat_finger` | `/api/asset_stat_finger/` |

这种“同构双表”的好处：

- 任务删除不会误删已归档资产；资产组删除可级联清理自己的 `asset_*`；
- 任务查询与资产查询索引不同，避免 `task_id + scope_id` 大杂烩；
- 同步动作是显式的、可重试的、可观测的（`sync_status` / `synced_scope_id` / `sync_error`）。

代价是：同一份数据可能存两份，写入放大；同步逻辑必须处理“更新 vs 新增 vs 不变”。

### 6.2 集合清单（按职责）

**控制面**

| 集合 | 作用 |
|---|---|
| `task` | 扫描/监控/风险巡航任务主表（状态、celery_id、options、statistic、sync_*） |
| `task_schedule` | 用户计划任务（future/recurrent、cron、start_time、next_run_date） |
| `scheduler` | 资产组持续监控（domain/scope/interval/next_run_time/monitor_options） |
| `asset_scope` | 资产组/资产范围（`scope_array`、`domain_array`、`ip_array`、`group_id`、`scope_type`） |
| `asset_group` | 集团/多级组织（资产组归属） |
| `icp_task` / `icp_asset` | 企业全景测绘任务与资产（ICP/APP/小程序/公众号/微博/快应用/投资） |
| `policy` / `poc` | 扫描策略与 PoC 插件元数据 |
| `fingerprint` / `fingerprint_deleted` | Web 指纹库 |
| `nuclei_template` / `nuclei_blacklist` / `nuclei_sync_log` | Nuclei 模板、误报黑名单、同步日志 |
| `user` / `auth_attempts` | 用户、登录限速计数 |
| `system_config` | 动态配置（general_config/performance/security_policy/威胁雷达配置…） |
| `dict_upload_task` | 大字典异步导入任务（TTL 清理） |
| `result_set` / `download_ticket` | 结果集、短时下载票据 |
| `mcp_key` / `mcp_log` / `mcp_config` / `mcp_rate_limit` | MCP 密钥、审计、开关、配额 |
| `github_task` / `github_scheduler` / `github_hash` / `github_result` / `github_monitor_result` / `github_cve_history` / `github_tools_target` / `github_hackers_target` / `github_hackers_history` | GitHub 泄露与威胁情报 |

**结果面**：`domain`、`ip`、`site`、`url`、`cert`、`service`、`fileleak`、`vuln`、`npoc_service`、`nuclei_result`、`wih`、`cip`、`stat_finger`、`syslog`。

**资产面**：上述结果面均有对应 `asset_*` 镜像。

### 6.3 关联键与索引

- 结果表：`task_id` 为一级过滤键；`safe_insert_asset(table, keys, data)` 在写入时按业务键做唯一化（例如 `domain: ['task_id','domain']`、`cert: ['task_id','ip','port']`、`site: ['task_id','site']`、`vuln: ['task_id','vuln_url','plugin_name']`）。
- 资产表：`scope_id` 为一级过滤键；业务键与结果表一致，但前缀换成 `scope_id`。
- 任务与资产组的关系：`task.options.scope_id`（监控归属）、`task.options.related_scope_id`（普通任务关联组）、`task.synced_scope_id`（同步成功后回写）、`task.sync_status`（`waiting/running/error/default`）。
- 资产组：`scope_array` 保存用户输入的域名/IP/CIDR，`domain_array`/`ip_array` 为派生分类，`group_id` 指向 `asset_group`（`routes/assetScope.py:180-240`）。

### 6.4 同步引擎（`SyncAsset`）

入口：`services/syncAsset.py`。核心是按类别定义“去重键”，把任务成果 upsert 到 `asset_*`：

| 类别 | 资产表去重键（`scope_id` + …） |
|---|---|
| site / domain / ip | 同名字段 |
| url / fileleak | `url` |
| cert | `ip` + `cert.fingerprint.sha256` |
| service | `service_name` |
| wih | `site` + `fnv_hash` |
| vuln | `target` + `vul_name` |
| npoc_service | `host` + `port` |
| nuclei_result | `target` + `template_id` |
| cip | `cidr_ip` |
| stat_finger | `name` |

实现要点（`syncAsset.py:65-305`）：

- 按 `task_id` 游标分批读取，`_process_sync_chunk` 逐条 `find_one` + `update_one/insert_one`，统计 `new_asset_counter` / `update_asset_counter`。
- **资产溯源防降级**（`syncAsset.py:190` 注释）：已存在资产不被低质量来源覆盖，保留首次/更高可信来源。
- 同步完成后回写 `task.synced_scope_id`、`sync_status`，并把 scope 内目标状态从 `scanning` 改为 `probed`（`syncAsset.py:307-317`）。
- `task_scope_sync.py` 是轻量封装：校验任务目标仍在 scope 内 → 置 `running` → 调 `sync_asset` → 置 `default`；失败写 `sync_error`，不自动重试（`services/task_scope_sync.py:8-37`）。

### 6.5 监控差异（`monitor_diff`）

监控任务的核心价值不是“再扫一遍”，而是“告诉我变了什么”。实现（`utils/monitor_diff.py`）：

1. `tag_monitor_diff(category, item)` 在写入结果表前调用；
2. **判据是“有 `task_id` 且无 `scope_id`”**：只对任务结果文档打标，避免把已归档的资产库文档再次标记（`utils/monitor_diff.py:50-82`）；
3. 通过 `_get_baseline_query` 找到资产库中的基线记录（按类别使用不同业务键）；
4. 无基线 → `change_status="new"`；有基线且字段不同 → `change_status="update"` + `update_diff={field:{before,after}}`；相同 → `unchanged`；
5. `save_site_info` 会过滤掉 `unchanged`，只保留新增/变更（`services/commonTask.py:479-489`）；
6. 任务结束时 `log_monitor_diff_summary` 汇总，并触发 webhook 推送（`services/commonTask.py:173-174`）。

这套“写入前打标 + 基线比对”的做法，比“事后全量 diff”更省内存，也能让前端直接展示“新增/变更”徽标。

### 6.6 去重与降噪（资产质量的关键）

ARL-Next 在这一块投入很大，值得逐项借鉴：

| 机制 | 位置 | 作用 |
|---|---|---|
| CDN 综合判定 | `utils/cdn.py:218-251` | 五级判定：CNAME → IP/ASN → SSL 证书 → 响应头 → 同 IP 复用 ≥4；任一命中即判 CDN |
| 跳过 CDN IP | `tasks/domain.py:158-247` | 可选不扫 CDN IP；仍为 CDN 生成 80/443 假端口记录，保证站点可见 |
| 泛解析双随机探测 | `tasks/domain.py:590-609` | 两个随机子域解析结果一致才认定 wildcard |
| 同记录收敛 | `tasks/domain.py:635-657` | 同一记录超过 200 次即丢弃，治 CDN/统一网关 |
| 动态 IP / 自指 CDN 过滤 | `utils/domain.py:122-184` | 过滤 P2P-CDN/动态边缘节点 |
| 黑域名/禁止域 | `utils/domain.py:10-91` | 黑域名、禁止域、公共后缀（com.cn/gov.cn/edu.cn）校验 |
| 站点 catch-all 识别 | `services/commonTask.py:558-984` | 双探针随机 Host 对照 + SimHash 聚类，识别默认后端/泛解析站点 |
| catch-all 排除 PoC | `services/commonTask.py:1019-1030` | 默认页不参与 PoC/目录爆破，降低误报 |
| 自动打标 autoTag | `services/autoTag.py:13-157` | 按指纹、标题、40x、响应体大小、跳转规则打“入口/无效”标签 |
| fileLeak 双 404 基线 | `services/fileLeak.py:273-441` | 两次随机路径确认 404，再叠加 magic 签名校验，降低 SPA/泛解析误报 |
| WIH 记录去重 | `wih` 表 `site + fnv_hash` | 内容级 64 位 FNV 去重 |
| 证书去重 | `cert.fingerprint.sha256` | 同一证书多 IP 不重复 |
| 指纹统计去重 | `stat_finger.name` | 按指纹名聚合 |

### 6.7 统计与聚合

- `task.statistic`：13 张结果表的 `count_documents({task_id})`，键名 `{table}_cnt`（`utils/arl.py:81-98`）。
- `stat_finger`：按指纹名聚合的站点数/占比（`utils.arl.gen_stat_finger_map`）。
- `cip`：按 /24 聚合的 IP 数、域名数、IP/域名列表（`services/commonTask.py:127-145`）。
- 全局维度计数：`GET /api/asset_overview/count` 一次返回 13 个维度的全库总量，避免前端发 13 个请求（`docs/API_GUIDE.md:224-246`）。

### 6.8 索引、唯一键与启动迁移

**唯一索引**（`utils/arlupdate.py:124-144`）是双命名空间能成立的基础：

| 集合 | 唯一键 |
|---|---|
| `domain` | `(task_id, domain)` |
| `ip` | `(task_id, ip)` |
| `site` | `(task_id, site)` |
| `url` | `(task_id, url)` |
| `cert` | `(task_id, ip, port)` |
| `service` | `(task_id, service_name)` |
| `fileleak` | `(task_id, site, url)` |
| `vuln` | `(task_id, vuln_url, plugin_name)` |
| `npoc_service` | `(task_id, target)` |
| `nuclei_result` | `(task_id, template_id, host)` |
| `wih` | `(task_id, site, fnv_hash)` |
| `stat_finger` | `(task_id, name)` |
| `cip` | `(task_id, cidr_ip)` |
| `asset_wih` | `(scope_id, site, fnv_hash)` |

**写入原语**：`safe_insert_asset(table, keys, item)` / `safe_insert_asset_many` 以业务键 upsert，并在连接代理层静默吞掉 `DuplicateKeyError`（11000/11001/12582），避免并发写入把任务打崩（`utils/__init__.py:536-600`、`utils/conn.py:179-219`）。

**启动即迁移**：`app/main.py:82` 在每次启动执行 `arl_update()`（`utils/arlupdate.py`），顺序是“建普通/复合索引 → 去重后建唯一索引 → 一系列幂等迁移”。迁移包括：

- `migrate_asset_scope_domain_status`、`cleanup_asset_scope_dead_fields`；
- `migrate_asset_site_pending_test_tag`、`heal_historical_invalid_sites`；
- `ensure_builtin_dicts`、`fingerprint_info_update`；
- `cleanup_zombie_tasks`、`migrate_asset_cip_merge`；
- `migrate_geo_ip_data`、`heal_polluted_site_fingers`；
- `backfill_icp_task_synced_scopes`、`migrate_performance_config_schema`。

这相当于一个“内嵌在启动流程里的轻量 migration 系统”，单项失败不阻断启动（CHANGELOG 明确“单步容错隔离”）。

### 6.9 同步合并规则（`SyncAsset` 的细节）

新记录插入 `asset_*` 时打 `"待测试"` 标签；已存在则用 `ReplaceOne` 合并，规则包括：

- **不降级保护**：低质量来源不覆盖高质量来源（`syncAsset.py:190-196`）；
- **IP 的 domain 合并**：同一 IP 的多域名取并集（`:198-201`）；
- **C 段合并**：`ip_list/domain_list` 合并后重算计数（`:202-222`）；
- **服务信息合并**：`service_info[]` 去重合并（`:223-229`）；
- **站点标签合并**：标签取并集，历史“无效”站点在出现新特征时可“复活”（`:230-275`）；
- **单 scope 资产上限**：`max_record_asset_count=10`，防止一次同步把超大任务全量灌入资产组（`syncAsset.py:47`）；
- **同步后修复**：`enrich_and_heal_site_assets` 补齐 fileleak/vuln/cert 索引、路径→指纹映射、`Vuln:{app}` 标签、Kubernetes 证书标签等（`:323-541`）。

### 6.10 小结

ARL-Next 的数据层是“**任务结果 + 资产库双写 + 显式同步 + 差异打标**”。它不追求范式优雅，而是优先保证：

- 任务可独立删除、资产可长期保留；
- 同步可重试、可观测、可解释；
- 资产质量靠多层降噪而非事后人工清洗。

对 XLens 而言，XLens 已有 `scan → asset` 的归并（`reduce/merger`）与资产图谱，但没有“同一目标多轮扫描的资产基线 + 变更 diff”这一层。这是最值得补的能力。

---

## 7. 前端实现

### 7.1 技术栈与工程化

`frontend/package.json`：

- Vue 3.5 + Vite 5 + Ant Design Vue 4.2 + vue-router + vue-i18n 11 + ECharts 6；
- axios（统一封装）、sortablejs（侧边栏拖拽排序）、codemirror（PoC/脚本编辑）；
- 无 Pinia、无 TypeScript：状态主要靠 `localStorage` + composable + 组件内 ref。

`vite.config.js` 的关键配置：

- `unplugin-auto-import` + `unplugin-vue-components` + `AntDesignVueResolver`：组件与 API 自动导入，减少样板；
- `vite-plugin-compression`：构建期生成 `.gz`，配合 Nginx `gzip_static on`；
- `esbuild.drop: ['console','debugger']`：生产移除调试语句；
- dev 代理：`/api → 127.0.0.1:5000`、`/update_stream → 127.0.0.1:8888`；
- 手动分包：`echarts`、`codemirror`、`ant-design-icons`、`ant-design-vue`、`vue-vendor`、`vendor`。

生产环境不由 Vite 托管，而是 `vite build` 产物交给 Nginx（`frontend/default.conf.prod`）：`try_files` 回退 `index.html`、`/assets/*` 一年不可变缓存、`index.html` 禁用缓存。

### 7.2 路由与布局

`frontend/src/router/index.js`：

```
/login                              → Login.vue（已登录则跳 /）
/                                   → Layout.vue（未登录跳 /login）
  /dashboard                        → Dashboard.vue
  /taskList                         → TaskList.vue
  /taskList/taskDetail              → TaskDetail.vue
  /asset-search                     → AssetSearch.vue
  /group                            → AssetScope.vue（资产组）
  /groupAssetsManagement/groupAssetsDetail → GroupAssetsDetail.vue
  /policy                           → Policy.vue
  /policyDetail                     → PolicyDetail.vue
  /fingerprint                      → Fingerprint.vue
  /pocList                          → PocList.vue
  /planningTasks                    → PlanningTasks.vue（计划 + 监控双轨）
  /GitHubTasks/GitHubTasksList      → GithubManage.vue
  /systemSettings                   → SystemSettings.vue
  /mcpCenter                        → McpCenter.vue
  /assetsMonitor                    → redirect /planningTasks?tab=monitor
```

- 路由守卫只做“有无 token”判断，权限模型较粗（没有角色路由）。
- `Layout.vue` 是固定深色侧边栏 + 顶栏：菜单支持**拖拽排序并按用户名持久化**（`arl_sidebar_menu_order_<user>`，`Layout.vue:389-435`），支持折叠、主题色切换、暗色模式、三语切换、Basic Auth 开关、修改密码、退出。
- 页面标题与菜单文案全部走 i18n，菜单顺序也进入本地存储，属于“低成本高体验”的个人化设计。

### 7.3 页面清单与职责

| 视图 | 行数 | 核心职责 |
|---|---:|---|
| `AssetScope.vue` | 4445 | 资产组：域名/IP/CIDR 录入、卡片式模式选择、企业测绘自动建组、组内资产下钻、集团归属 |
| `SystemSettings.vue` | 3335 | 系统设置：搜索直达 Tab、并发治理、通知、字典、CDN 规则、备份恢复、系统更新 |
| `TaskList.vue` | 3306 | 任务列表：状态卡、组合筛选、批量停止/删除/重启、关联资产组、同步状态 |
| `GroupAssetsDetail.vue` | 3283 | 资产组详情：多维度资产 Tab、筛选、导出、批量删除 |
| `Dashboard.vue` | 2760 | 大盘：资产/漏洞趋势、系统资源、队列、日志流、指纹 TOP5、侦察流水线 |
| `TaskDetail.vue` | 1959 | 任务详情：阶段条、13 维资产 Tab、syslog 终端、服务引擎切换、结果集、导出 |
| `McpCenter.vue` | 1871 | MCP 治理：Key 签发/吊销、Scope、工具开关、配额、调用审计、客户端配置导出 |
| `AssetSearch.vue` | 1699 | 全网资产检索：12 个维度 Tab、紧凑筛选栏、状态码多选 |
| `GithubManage.vue` | 1663 | GitHub 监控：任务、计划、结果抽屉、威胁雷达 |
| `Layout.vue` | 1349 | 导航/主题/语言/个人化 |
| `PolicyDetail.vue` | 1296 | 策略编辑：海量 PoC 分页分片渲染、Nuclei 配置 |
| `PlanningTasks.vue` | 813 | 计划任务 + 资产监控双轨工作台 |
| `PocList.vue` | 776 | PoC/Nuclei 模板管理 |
| `Policy.vue` | 442 | 策略列表 |
| `Fingerprint.vue` | 384 | 指纹库 |
| `Login.vue` | 145 | 登录 |

### 7.4 API 层（`utils/request.js`）

- 统一 axios 实例，`timeout=60s`；
- 请求拦截：URL 不以 `/api` 或 `http` 开头时自动补 `/api`；自动带 `Token` 头；
- 响应拦截：直接返回 `response.data`（业务信封 `{code,message,data}`），组件不再关心 axios 结构；
- 401 处理做**单飞（single-flight）**：`isRedirecting` 锁 + 清 token + 1 秒后跳登录；并发 401 全部挂起，避免重复弹窗；
- 登录接口的 401 放行给页面，不触发全局踢人；429 登录限速单独放行；
- `blob` 请求错误交给组件解析，避免双重提示。

这是中小型 Vue 控制台很实用的一套约定：**全局只处理“会话失效/网络错误”，业务错误由页面处理**。

### 7.5 任务详情页（`TaskDetail.vue`）

这是全站交互最复杂的页面，值得单独拆解：

- **Tab 与计数**：站点/域名/IP/证书/服务/文件泄露/URL/漏洞/NPoC/服务识别/C 段/Nuclei/指纹/WIH/syslog 等；每个 Tab 显示 `task.statistic` 中的计数。
- **双轮询**：
  - syslog：每 **5 秒**拉取 `GET /syslog/?task_id=…&size=5000`，终端样式自动滚底，支持“暂停滚动”（`TaskDetail.vue:1495-1545`）；
  - 任务状态：每 **5 秒**拉取 `GET /task/?_id=…`，刷新 Tab 计数；任务进入 `done/error/stop` 后**自动停止轮询并失效旧 Tab 缓存**，再拉一次最终数据（`TaskDetail.vue:1550-1600`）。
- **Tab 状态缓存**：`useTabStateCache` 按 Tab 缓存分页/筛选/滚动，切 Tab 不重置；任务完成时 `invalidateAllMemoryCaches()`。
- **服务引擎切换**：Nmap 服务与 Python NPoC 服务在同一个“服务”Tab 内切换数据源。
- **结果集**：可把当前筛选结果保存为 `result_set`，供风险巡航复用。
- **导出**：按 Tab 导出 CSV/文本，下载走带 Token 的 blob 或短时票据。

优点：轮询实现简单、无 WebSocket 依赖、对反向代理友好；缺点是 5000 条日志全量拉取，长期运行任务会放大流量，ARL-Next 用“任务结束即停轮询”做了收敛。

### 7.6 资产搜索与资产组

- `AssetSearch.vue`：12 维 Tab（不含 Nuclei），顶部紧凑筛选栏可折叠，支持 HTTP 状态码多选（`status__in` / `status_code__in`）、关键字、来源、任务/资产组范围。
- `GroupAssetsDetail.vue`：资产组维度的同类视图，额外支持“添加目标”“删除目标”“同步任务结果”“导出”。
- `ChainDrawer.vue`：资产画像抽屉，从域名 → IP → 端口 → 站点 → 证书 → 指纹 → 漏洞逐层下钻；`RawDataDrawer.vue` 展示原始 JSON。
- `AssetScopeSelect.vue`：可搜索、可分页的资产组选择器，任务新建与同步复用。
- `HttpStatusFilter.vue`：状态码多选组件，与后端 `__in` 语义对齐。
- `AuthenticatedImage.vue`：截图接口需要 Token，组件用 axios 取 Blob 再 `URL.createObjectURL`，卸载时 `revokeObjectURL`。

### 7.7 计划与调度工作台

`PlanningTasks.vue` 把两条割裂的线合并：

- 计划任务（一次性 future / 周期 recurrent）；
- 资产持续监控（scheduler）。

支持 Tab 与 URL 参数联动（`?tab=monitor`）、KeepAlive 恢复、单项/批量停止/恢复/删除、立即执行、下钻资产组。历史 `/assetsMonitor` 路由做 301 式重定向，旧页面物理删除。这是“功能整合 + 路由兼容”的正面案例。

### 7.8 国际化、主题与体验细节

- **三语**：zh-CN / en-US / ru-RU，`vue-i18n` composition 模式，语言持久化到 `arl_locale`，同步 `document.lang`；语言包按领域拆分（`assets.*`、`tasks.*`、`pages.*`、`wihApi.*`）。
- **状态词唯一事实源**：`constants/taskStatus.js` 把“任务状态”和“阶段/插件名”分成两张表，`formatTaskStatus` 把阶段名渲染为“进行中 · 端口扫描”，避免把 `port_scan` 当状态展示。这是很值得学的一个小设计。
- **主题**：CSS 变量 + Ant Design 主题 token；暗色模式、主色切换；`theme.js` 统一读写。
- **分页记忆**：`useGlobalPageSize` 把 pageSize 存 localStorage，全局一致。
- **表头吸附**：`useSticky` 统一 sticky 表头/操作栏。
- **菜单个性化**：拖拽排序 + 按用户持久化 + 一键重置。

### 7.9 前端评价

**做得好的**：

1. 状态词/阶段词分表，文案与数据语义解耦；
2. 401 单飞、任务完成即停轮询并失效缓存，细节到位；
3. 资产搜索/资产组/任务详情三处复用同一套资产 Tab 与筛选组件；
4. 菜单拖拽、分页记忆、表头吸附、三语切换等“体感”功能完整；
5. 手动分包 + gzip + 静态缓存，生产加载性能可控。

**明显短板**：

1. **巨型单文件组件**：`AssetScope.vue` 4445 行、`SystemSettings.vue` 3335 行、`TaskList.vue` 3306 行，维护成本高；
2. **无 TypeScript、无 Pinia**：接口字段与状态靠约定，重构风险高；
3. **轮询而非事件流**：syslog 每 5 秒全量拉 5000 条，长任务流量浪费；
4. **权限模型粗**：只有登录态，没有角色/按钮级权限；
5. **测试薄弱**：前端仅少量 `node --test`（如认证文件、策略性能），无组件/E2E 体系。

对 XLens（Vue 3 + naive-ui + TS + SoybeanAdmin 风格）而言，**不建议照搬其单文件组织方式**，但应借鉴其“状态词单一事实源、任务完成即停轮询、资产 Tab 三处复用、菜单/分页个人化”这些低成本的体验设计。

---

## 8. 专项能力

### 8.1 MCP：双形态接入 + 治理中心

ARL-Next 有两套 MCP 实现，定位不同：

| 形态 | 文件 | 传输 | 工具数 | 适用 |
|---|---|---|---:|---|
| 独立 stdio server | `backend/mcp-server/server.py`（同内容副本在 `frontend/public/mcp/server.py`） | stdio | 2 个画像工具 | 本地 Claude Desktop / Cursor 直接拉起 |
| 内嵌 SSE server | `backend/app/mcp_server.py` | SSE `GET /mcp/sse` + `POST /mcp/message` | 6 个工具 | 远程接入，统一走鉴权/配额/审计 |

**6 个 SSE 工具**（`app/mcp_server.py:65-194`）：

| 工具 | 入参 | 语义 | 读写 |
|---|---|---|---|
| `get_asset_profile` | `target`（域名/IP/URL）、`task_id` | 单资产画像：解析、端口、服务、指纹、证书、漏洞、泄露 | 只读 |
| `get_enterprise_profile` | `target`、`category`（all/web/app/mapp/wechat/weibo/kapp/invest）、`page`、`size`、`task_id` | 企业生态画像与组织架构 | 只读 |
| `search_assets` | `query`、`asset_type`（site/domain/ip/vuln）、`limit` | 资产库检索 | 只读 |
| `get_task_status` | `task_id` | 任务状态与统计 | 只读 |
| `create_scan_task` | `name`、`target`、`policy_id` | 受控下发扫描 | 写 |
| `stop_scan_task` | `task_id` | 受控停止扫描 | 写 |

**治理机制**：

- **协议与容量**：MCP 2024-11-05；`MAX_SESSIONS=256`、`MAX_PENDING_RPC=64`、`MAX_SESSION_RPC=16`、`MAX_MESSAGE_BYTES=16MB`（`mcp_server.py:47-54`）。
- **鉴权**：MCP 专用 Key（`arl_mcp_...`），`authenticate_mcp_token`；每条上行消息重新校验握手凭据，吊销/过期/轮换后旧 `sessionId` 立即失效（`docs/API_GUIDE.md:324-326`）。
- **工具级权限**：只读/写工具集合隔离（`mcp_security.py` 的 `READ_TOOLS` / `WRITE_TOOLS`）；写工具还要求 Key 具备 `task:dispatch` 且管理台开关打开。
- **配额**：每 Key 每分钟固定限额（`consume_mcp_quota`，默认 120/min，可配 10–1000），超限 429 + `Retry-After`；被拒绝的调用也计数。
- **审计**：`record_mcp_audit` 写 `mcp_log`（会话、工具、参数、结果摘要、耗时、错误），前端可按 today/24h/7d 与 success/error/denied 筛选并导出 CSV。
- **安全**：CSV 公式注入转义、请求体 16MB、断连后已接收执行仍计入容量、回复有超时清理。

**REST 管理面**（`routes/mcp.py`）：`/asset_profile`、`/enterprise_profile`、`/export_server`、`/task_detail_export`、`/overview`、`/keys`（签发/禁用/删除）、`/logs`、`/logs/export`、`/config`（工具开关与频控）。工具面与管理面分离，前端不直接持有 MCP 协议能力。

**前端 McpCenter**（`McpCenter.vue:30-579`）四个 Tab：客户端配置、API Key、审计日志、工具策略。可生成：

```json
{"mcpServers":{"arl-next":{"url":"https://host:5173/mcp/sse",
  "headers":{"Authorization":"Bearer arl_mcp_xxx"}}}}
```

以及本地 stdio 的 `python3 -c '...runpy...'` 配置。新建 Key 的明文只在当前页展示一次。

**评价**：ARL-Next 的 MCP 强在“产品化治理中心”（Key/Scope/开关/配额/审计/配置导出），弱在 Key 模型本身：无工具级白名单、无过期时间、无角色区分，审计无 actor 维度。XLens 的 `internal/mcp` + `internal/auth/mcp_token.go` 在令牌模型上更成熟（哈希存储、AllowedTools、过期、拒绝 viewer、actor 审计），**应保持自身模型，只借鉴 ARL 的治理中心交互与“双形态配置导出”**。

### 8.2 OSINT / 企业情报

**独立微服务**（`backend/osint_service/`）：

- 基于 aiohttp 的独立容器，由 Web 通过 HTTP 直调，避免阻塞 Celery 扫描队列（README 架构说明；`NO_PROXY` 包含 `osint-service`）。
- 关键组件：
  - `proxy_pool.py`：代理池，定时校验、失效剔除、按需取用；
  - `ipv6_pool.py`：IPv6 地址池，用于规避基于 IPv4 的频控；
  - `task_manager.py`：`DynamicSemaphore` 动态并发 + 任务取消；
  - `clients/tyc_async.py`：天眼查异步客户端；
  - `icpApi.py`：服务入口与生命周期。

**企业情报链路**：

- 天眼查（TYC）：工商全称/简称/GID 检索、股东与投资关系；
- 工信部 ICP：`icp_sync_service.py` 以 10 组兼容适配对接不同备案源，统一字段归一化，并同步备案徽章（`icp_sync_service.py:8-189`）；
- 企业画像 7 类：网站备案、APP、微信小程序、公众号、企业微博、快应用、对外投资；
- 任务完成后可 `auto_group` 自动建组，由后端调度器消费，不依赖前端轮询（`scheduler.py:442-520`）。

**其它情报源**：

- FOFA：query base64 编码、运行时读取 Key、mock 模式（`services/fofaClient.py:44-88`）；
- GitHub 搜索：结果 hash 去重、固定 2.5 秒限速、重试（`services/githubSearch.py:18,146-176`）；
- 搜索引擎聚合（`services/searchEngines.py`）；
- CVE / 安全工具 / 黑客动态三类威胁雷达，CAS 锁防重入、1800 秒锁超时（`tasks/github_threat_monitor.py:296-371`）。

**监控与差异**：

- 站点监控使用 SimHash 距离阈值 >3、正文长度差异、防抖（`services/asset_site_monitor.py:64-177`）；
- WIH 监控复用同一 diff 层；
- `monitor_diff` 覆盖 13 类变更；
- 结果通过 webhook/飞书/钉钉/企微/Server酱/Telegram/邮件推送。

**评价**：OSINT 拆微服务的收益是“外部 API 慢/频控不拖垮扫描”，代价是多一个容器、一套代理/IPv6 池和一套独立并发治理。XLens 是单二进制，**不建议照搬微服务**；若要企业情报，优先做“可插拔外部数据源适配器 + 独立 worker 队列”，而不是独立服务。

### 8.3 漏洞扫描：NPoC（Python 插件）与 Nuclei

#### NPoC / xing 框架

- **插件即文件**：`xing/plugins/` 下 109 个 `.py`，文件名即插件名；`loader.py` 用 `importlib` 加载，跳过 `_` 前缀与 `__pycache__`（`xing/utils/loader.py:6-56`）。
- **插件类型**：`POC` / `SNIFFER` / `BRUTE` / `LISTENER` / `SHELL`（`xing/core/const.py:3-8`）。
- **协议覆盖**：HTTP/HTTPS 之外含 ajp、dubbo、iiop、jdwp、ldap、memcached、mongodb、mysql、mssql、psql、zookeeper、rsync、oracle、redis、rmi、ssh、ftp、imap、t3、smtp、rdp、pop3、zmtp、socks、nfs 等（`const.py:11-42`）。
- **基类**：`BasePlugin.do_map = {POC: do_verify, SNIFFER: do_sniffer, BRUTE: do_brute}`；`verify/sniffer/login/check_app` 为抽象方法；`load_dict` 支持 `%user%` 生成密码；`should_skip` 按端口/协议门控（`xing/core/BasePlugin.py:11-196`）。
- **执行器**：插件数 > 目标数时按插件并发，否则按目标并发；结果格式 `"{target}----{ret}"`；Web 爆破原始密码不落库（`xing/core/PluginRunner.py:17-143`）。
- **字典**：按服务拆分 `username_*` / `password_*`，如 mysql、redis、ssh、tomcat、nacos、harbor、jenkins 等。
- **上传安全**：`routes/poc.py:49-127` 在写库前做 AST 静态校验，禁止危险调用。这一点值得 XLens 在“用户自定义模板/插件”场景直接借鉴。
- **策略绑定**：`policy` 决定哪些资产范围执行哪些 PoC/模板；`tasks/poc.py` 按资产调度；结果归一化进 `vuln`。

#### Nuclei

- **引擎能力探测**：启动时检测 `-jsonl` / `-json`，结果 `lru_cache`，并按可执行文件 inode/mtime 失效（`services/nuclei_scan.py:16-71`）。
- **自定义模板物化**：从 `nuclei_template` 集合按 `all_enabled/selected/tags` 三种模式写出临时目录（`nuclei_scan.py:74-115`）。
- **误报黑名单**：把 `nuclei_blacklist` 与策略额外排除项生成 `-eid` 排除文件（`nuclei_scan.py:117-...`）。
- **模板治理**：在线/离线同步、YAML 校验、社区索引、版本记录（`services/nuclei_template_service.py:31-376`）；镜像构建期预置官方模板（`Dockerfile.prod:55-70`）。
- **结果归一化**：解析 JSON 输出为统一漏洞记录，保留目标端口，避免不同服务结果合并；失败时清理临时文件（CHANGELOG v1.4.2）。
- **任务内顺序**：Nuclei 永远放在最后，避免高并发把目标打挂或触发 IP 封禁（`tasks/domain.py:1300-1304`）。

**评价**：NPoC 的“文件即插件 + 类型分派 + 字典约定”扩展性极好，但它是 Python 进程内执行，资源隔离与安全边界弱；XLens 若引入，建议做成**独立受控 runner（容器/子进程）+ 签名/白名单 + AST/静态校验**，不要嵌入主进程。Nuclei 的“模板黑名单 + 自定义模板物化 + 策略绑定资产范围”可以直接映射到 XLens 的 `vulnerability_scan` 能力。

### 8.4 WebInfoHunter（WIH）：敏感信息与接口挖掘

**规则模型**（`app/dicts/wih_rules.yml`，161 行）：

```yaml
rules:
  - id: api_endpoint
    enabled: false
    probe: false          # 开启后对同源 GET/HEAD 做有限主动探测
  - id: Aliyun_AK_ID
    enabled: true
    pattern: \bLTAI[A-Za-z\d]{12,30}\b
exclude_rules:
  - id: ...
```

- 内置规则：domain、ip、path、domain_url、ip_url、email、id_card、phone、JWT、各云 AK、secret、Bearer/Basic/Auth Token、私钥、GitLab/GitHub Token、微信/企微/钉钉/飞书 webhook、password 等；
- 每条规则支持 `enabled`、`pattern`、`probe`、`severity`；
- `exclude_rules` 支持字段 AND 语义与 `regex:` 前缀。

**引擎与猎手**：

- `rule_engine.py`：内置正则 + 自定义正则预编译 + 排除规则匹配 + 零依赖 YAML 回退解析；
- `hunter.py`：单站流式抓取，`MAX_JS_SIZE=5MB`、`MAX_CHUNKS_PER_SITE=200`、连续 5 次错误停止、32KB 分块、30 秒 Slowloris 上限；
- `api_extractor.py`：轻量 JS 词法分析，提取 `fetch` / `axios` / `window.fetch` 静态字符串参数，补全相对路径，不执行动态表达式；
- `api_probe.py`：同源 GET/HEAD 有限探测，每站 20 个、最多 3 次重定向、正文 16KB、每站 60 秒、每请求 10 秒预算，错误类型脱敏；
- `fnv1a.py`：与 Go `fnv.New64a` 对齐的 64 位哈希，去重键 `(site, fnv_hash)`；
- `verifier.py`：本地解析 JWT、被动校验阿里云/腾讯云 AK 格式，**不外发**；
- 风险分级：HIGH/MEDIUM/LOW，`api_endpoint` 为 LOW；
- 导出：`api_endpoint` 附带来源与脚本行号。

**评价**：WIH 是 ARL-Next 相对原版 ARL 的核心增量之一，工程上最值得学的是**硬配额 + 流式处理 + 同源限制 + 本地校验 + 内容级去重**。XLens 目前没有等价的“敏感信息/接口挖掘”能力，若要补，建议直接采用“YAML 规则 + 有界抓取 + 本地校验”的模型，作为独立 capability 接入现有 `capability_run`，而不是塞进 httpx 适配器。

### 8.5 指纹识别

- **表达式引擎**（`services/expr.py`）：支持 `=` 包含、`==` 等于、`!=` 不包含、`~=`/`~` 正则、`&&`、`||`、`!`；正则 `lru_cache(150000)`。
- **安全护栏**：`DANGEROUS_STOPWORDS`、`GENERIC_HEADER_EXACT`、`is_bad_clause_content`，防止一条坏规则导致全量误报；全坏规则直接拒绝（`expr.py:175-329`）。
- **缓存**：TTL 60 秒 + 可选 Aho-Corasick 字面量短路 + 启动从 `webapp.json` 播种（`fingerprint_cache.py:16-166`）。
- **管理**：新增/删除/导入/导出/重置；删除走墓碑表 `fingerprint_deleted` + 强制刷缓存，避免物理删除后旧缓存复活（`routes/fingerprint.py:94-141`）。
- **Host 碰撞**：`findVhost.py` 比较状态码、Content-Type、正文长度、标题相似度、`quick_ratio > 0.9`，并发 8，http/https 去重。
- **动态分析**：Puppeteer 侧车服务，Wappalyzer `apps.json`，并发信号量 2，200 次请求后轮换浏览器，35 秒兜底销毁（`tools/puppeteer_server.js:13-80`）。

**评价**：表达式安全护栏与“墓碑删除”是两处容易被忽略但很实用的工程细节。XLens 有 `fingerprint_rule` 迁移与规则页，建议补上“危险规则拒绝 + 缓存版本失效”。

### 8.6 权限与安全治理

**认证与会话**（`utils/user.py`、`utils/credentials.py`）：

- 仅接受 Header `Token`，不接受 URL/Cookie 传参，避免凭据进入网关/代理日志；
- 会话 24 小时，`secrets.token_urlsafe(32)`；
- 登录限流双维度：每 IP 60 次/分钟、每账号 10 次/5 分钟（账号做 SHA256），Mongo 原子计数；超限 429 + `Retry-After`；
- 密码：新密码 12–1024 字符，scrypt；旧 MD5 在成功登录时自动升级；API Key 用 `hmac.compare_digest` 恒时比较。

**安全策略**（`utils/security_policy.py`）：

- 黑 IP（支持区间/CIDR 重叠判断）与禁止域名（后缀匹配）；
- 60 秒本地缓存 + 跨进程版本号失效；
- 配置变更写 `system_config.security_policy` 并递增版本。

**数据面防护**（`docs/API_GUIDE.md:46-63`）：

| 风险 | 措施 |
|---|---|
| 备份解压路径穿越 | 固定构件清单 + SHA256 + 拒绝链接/特殊文件/重复成员 + 暂存校验后再恢复 |
| favicon SSRF | URL 校验、拒绝用户凭据、DNS 全部地址校验、固定 IP 连接、禁重定向、2MB 上限 |
| 第三方凭据 TLS | 默认验证证书，扫描目标显式用隔离连接池兼容自签，凭据不跟随重定向 |
| 截图匿名读取 | 统一鉴权 + 私有不可缓存 |
| 下载 URL 泄露 Token | Header 下载 + 60 秒单次票据，绑定文件与会话 |
| 黑名单范围绕过 | 完整 IP 区间/CIDR 交集检查，解析失败即拒绝 |
| CSV 公式注入 | 数据与表头公式前缀转义 |
| 更新日志匿名读取 | 独立短时只读令牌 + 控制令牌用途限制 |
| MCP 导出代码拼接 | 校验 Origin，凭据作为字符串字面量序列化 |

**审计短板**：ARL-Next 没有通用 REST 审计表，审计仅覆盖 MCP（`mcp_log`）。用户管理、删除、配置变更等没有统一留痕。XLens 的 `internal/core/audit`（actor + action 枚举 + REST/MCP 同源归因）在这点上明显更完整。

**测试**：后端 68 个测试文件，含 `run_security_regressions.py`（备份越界、favicon SSRF、TLS、黑名单、CSV 注入、登录基线等）；`tools/verify_mcp_pentest.py` 与 `verify_mcp_matrix.py` 覆盖 MCP 安全与回归；前端有 `node --test` 少量单测，但未挂 npm script。

---

## 9. 工程与运维

### 9.1 构建与交付

`Dockerfile.prod` 是分阶段构建的正面样例：

| 阶段 | 基础镜像 | 产物 |
|---|---|---|
| `builder-c` | `debian:bookworm` | 编译 massdns v1.1.0、Nmap 7.95（裁剪 zenmap/ndiff/nping/ncat）、下载 nuclei 3.11、预置官方模板 |
| `builder-py` | `python:3.13-bookworm` | 用 `uv` 建虚拟环境，安装后端依赖与 `ARL-NPoC` 可编辑包 |
| `builder-mongo` | `mongo:7.0` | 提取 `mongodump` / `mongorestore` |
| final | `python:3.13-slim-bookworm` | 只保留运行库与上述二进制，源码拷贝到 `/code` |

前端独立镜像：`node:20-alpine` + `pnpm@9` 构建，`nginx:1.26-bookworm` 托管 `dist`。选择 pnpm 9 是因为 pnpm 10 依赖 `node:sqlite`，Node 20 不兼容（`frontend/Dockerfile.prod` 注释）。

CI 只有一个工作流 `aliyun-docker.yml`：多架构构建并推送到阿里云 ACR（前端、Web/Worker、Puppeteer、OSINT 等镜像），带部署关键文件预检。**没有看到自动化测试门禁**——测试主要靠本地/发布前脚本执行。这是 ARL-Next 工程质量的一个真实短板。

### 9.2 部署与自愈

`start-prod.sh`（约 1000 行）承担“裸机到可用”的全部编排：

- 自动安装/补齐 Docker 与 Compose 插件；
- Swap 检查：<1GB 时创建 2GB `/swapfile` 并写 `/etc/fstab`（`start-prod.sh:254-278`）；
- 内核参数：`vm.swappiness=10`、`vm.vfs_cache_pressure=50`、`vm.overcommit_memory=1`（`:296-313`）；
- 服务启动后轮询后端就绪（每 2 秒 `curl 127.0.0.1:5000`，超时不阻断）；
- 端口转发自愈：最多 5 次真实 TLS 握手探测 `https://127.0.0.1:5173/`，失败时结合容器状态区分“内核/Seccomp 问题”并打印指引（`:758-790`）；
- 容器自愈：`autoheal` 监听 `autoheal=true` 标签，worker 异常自动重启；
- worker 健康检查：`celery inspect ping`，60 秒间隔、20 秒超时、5 次重试、60 秒启动宽限（`docker-compose.prod.yml:133-138`）。

### 9.3 备份与恢复

这是 ARL-Next 工程化最完整的一块（`services/backup_service.py`、`backup_archive.py`、`backup_workers.py`、`routes/backup.py`）：

- **范围**：49 个核心 MongoDB 集合 + 站点截图 + 自定义字典 + PoC 插件，可选是否包含截图（CHANGELOG v1.4.3）。
- **归档**：固定构件清单 + `manifest.json` + SHA256 完整性校验；外层归档与内层构件均只允许各自目录（`backup_archive.py:24-141`）。
- **恢复**：
  1. 校验归档、暂存到沙箱、逐项校验目标路径；
  2. 获取跨进程独占操作锁（`BackupOperationLock`）；
  3. 暂停扫描队列消费，检查运行/排队任务，存在未完成任务时必须 `force=true`；
  4. 撤销运行、预取、定时、排队任务，等待 worker 确认停止；
  5. `mongorestore --drop` 覆盖恢复；
  6. 重建索引、失效配置缓存、恢复消费；
  7. 恢复失败则保持队列暂停并告警。
- **进度**：`BackupProgressTracker` 跨 worker 进程同步进度，前端看板轮询。
- **下载安全**：`POST /api/backup/download_ticket` 申请 60 秒单次票据，`GET /download/<file>?ticket=` 消费；票据绑定文件与会话，登出/刷新令牌/Key 轮换后失效。
- **CLI**：`tools/arl_backup.py` 支持宿主机与容器两种环境。

**评价**：备份恢复的“先校验、再暂停、后覆盖、失败不回滚但保持维护态”是生产级思路；尤其“归档路径白名单 + 暂存沙箱”值得任何做导入/恢复的系统借鉴。XLens 目前是 SQLite 单文件，备份天然简单，但**“恢复前一致性检查 + 维护锁 + 失败保持可诊断状态”**这套流程仍值得借鉴。

### 9.4 在线升级

`updater/updater.py` 是运行在**宿主机**的独立服务（默认 8888），不在容器内：

- 控制令牌（5 分钟）+ 只读日志令牌（1 小时），摘要落盘（0600），容器重启不丢；
- `POST /update/trigger` 触发拉取镜像与 `docker compose up -d`；
- `GET /update/log` 以 SSE 流式返回升级日志；
- `POST /update/toggle_auth` 动态开关 Nginx Basic Auth（用于部署期封闭公网）；
- Nginx 将 `/update_stream/` 反代到 `host.docker.internal:8888/update/`。

**评价**：把“能操作 docker.sock 的升级逻辑”放到宿主机而非业务容器，是安全边界上的正确选择；代价是部署脚本与 updater 状态机较复杂。

### 9.5 可观测性

- **任务级日志**：Mongo `syslog` 集合，`contextvars` 注入 `task_id`，自定义 Handler 批量写、队列满丢弃保护主线程；
- **阶段耗时**：`task.service[]` 记录每个阶段的 `{name, elapsed}`；
- **心跳**：`last_updated` / `update_date` 每 60 秒；
- **大盘**：资产/漏洞趋势、系统资源、队列、日志流、指纹 TOP5、侦察流水线；
- **容器健康**：Celery `inspect ping` + Autoheal；
- **诊断卡片**：OOM/僵尸任务会在 syslog 写入带排查步骤的 CRITICAL 日志。

短板：日志是“任务级”而非“结构化 trace”，没有 OpenTelemetry/请求 ID 贯穿 Web→队列→Worker；长任务日志全量拉取对前端不友好。

### 9.6 测试与质量

- 后端 68 个测试文件，覆盖安全回归、备份恢复、MCP、OOM、字典 TTL、任务统计、策略批量校验、WIH 等；
- `backend/test/run_security_regressions.py` 使用 mongomock/临时文件/本机 HTTP/TLS 服务，不触发真实扫描；
- `tools/verify_mcp_pentest.py`、`verify_mcp_matrix.py`、`verify_mcp_e2e.py` 做 MCP 协议与安全验证；
- 前端仅少量 `node --test`，且未接入 npm scripts；
- **CI 不跑测试**，测试价值依赖维护者自觉执行。

**评价**：测试“面”很广（安全/协议/恢复都有），但“自动化门禁”缺失；这与其快速迭代、单团队维护的模式有关。XLens 已有 `make lint test build` 与 CI 自托管 runner，应保持“测试门禁”这一优势，不要为了速度放弃。

### 9.7 工程评价小结

**强项**：

1. 部署/自愈/备份/升级形成完整闭环，适合“交付给客户自己部署”的产品形态；
2. 资源隔离与 OOM 治理经过真实故障打磨，注释里能看到大量根因分析；
3. 多阶段构建 + 国内镜像 + 预置模板，弱网环境可用性高；
4. 安全基线覆盖登录、上传、下载、备份、SSRF、CSV、TLS、更新令牌。

**弱项**：

1. Python + Celery + RabbitMQ + Mongo 的运维复杂度高，单机资源占用大；
2. CI 无测试门禁，前端无 lint/typecheck；
3. 巨型文件、动态元类配置、线程模型，长期维护成本高；
4. 缺少结构化 tracing 与统一 REST 审计。

---

## 10. 对 XLens 的借鉴与落地建议

> 前提：XLens 是 Go 单二进制 + 嵌入式 SQLite + Vue 3 的架构，执行路径为 `planner → scheduler → queue → worker → exec → reduce → merger`，已有持久化 Job 队列（lease/reaper/dedup）、固定 Recipe、策略优先级、MCP 双入口、审计、通知、计划任务。**目标不是把 XLens 改成 ARL-Next，而是用最低改造成本补齐四类能力。**

### 10.1 能力映射

| 能力域 | ARL-Next | XLens 现状 | 差距判断 | 建议 |
|---|---|---|---|---|
| 执行模型 | Celery + RabbitMQ + Mongo + 9 容器 | Go 单进程 + SQLite + 持久 Job 队列（lease 60s、maxAttempts 3、reaper 20s） | XLens 更简单、可运维性更好 | 保持，不引入 MQ |
| 流水线编排 | Python 阶段函数 + 线程池 | planner/recipe 固定阶段 + worker + reduce/merger | XLens 分层更干净 | 借鉴其“阶段容错 + 阶段耗时 + 心跳” |
| 任务可观测 | `status=阶段名` + `service[]` 耗时 + `syslog` + 60s 心跳 | scan/stage/job 状态 + `events?since` 增量 | 缺阶段耗时、心跳、结构化日志流 | **P0 补齐** |
| 停止/恢复 | `revoke(SIGTERM)` + `acks_late` 重投递 + STOP CAS | cancel/cancelling/cancelled + cancel wedge 测试 | 已有基础，语义需再收口 | **P0 核对幂等与重入** |
| 资源隔离 | 轻/重/GitHub 三队列 + 进程内存上限 + OOM 优先级 | 单进程内 job 并发/限速 | 缺“任务分级 + 单任务预算 + 背压” | **P0/P1 补齐** |
| 计划任务 | 自研 58s 调度环 + cron + 无追赶 | `schedules` 迁移 + 前端计划页 | 已有 | 补“错过后不补跑 + 重入保护” |
| 持续监控/资产基线 | `scheduler` + `monitor_diff`（new/update/unchanged） | 无等价能力 | **最大缺口** | **P0 新增** |
| 资产库模型 | 任务结果表 + `asset_*` 双写 + 显式同步 | `scans` + `assets` 归并 | 不需要双表 | 加“来源 scan + 首次/最近发现 + 变更表” |
| OSINT/企业情报 | 独立微服务 + ICP/TYC + 7 类画像 | 无 | 非核心，改造成本高 | P2 做“可插拔数据源适配器” |
| WIH 敏感信息/接口挖掘 | YAML 规则 + 流式抓取 + 同源探针 | 无 | 能力缺口 | P1 作为独立 capability |
| PoC | Python xing 插件 109 个 + AST 上传校验 | nuclei 为主 | 不建议内嵌 Python | P2 受控 runner + 静态校验 |
| Nuclei | 模板同步/黑名单/自定义物化/策略绑定 | nuclei adapter + 规则页 | 模板治理可补 | P1 模板白名单/黑名单 |
| 指纹 | 表达式引擎 + 安全护栏 + AC 缓存 + 墓碑删除 | fingerprint 规则/适配器 | 可补安全护栏 | P1 危险规则拒绝 |
| MCP | 6 工具 + SSE/stdio + 治理中心 | core 6 工具 + 高级工具 + Token 策略 + actor 审计 | **XLens 领先** | 只借鉴 UX 与配置导出 |
| 前端 | JS + AntDV，15 视图，巨型单文件 | TS + naive-ui + pinia + RBAC + usePolling | **XLens 领先** | 借鉴 tabConfig/缓存/状态词 |
| 运维 | 备份/恢复/升级/自愈/9 容器 | 单二进制部署 | 备份流程可借鉴 | P2 维护锁 + manifest |
| 安全 | 登录限流/scrypt/SSRF/CSV/票据 | 审计/Token 策略/角色 | 互相补充 | 复用其数据面防护清单 |

### 10.2 P0-1：资产基线与持续监控（最优先）

**问题**：XLens 目前是“一次性扫描 + 资产归并”，缺少“同一目标多轮扫描，告诉我新增/变更/消失”的产品能力。这恰好是 ARL-Next 最成熟、也最能体现平台价值的部分。

**建议设计（单库、不双写）**：

新增三张表：

```sql
-- 监控对象
CREATE TABLE watches (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL,
  target TEXT NOT NULL,              -- 域名/IP/CIDR/URL
  recipe TEXT NOT NULL,             -- quick/standard/deep 或固定 recipe
  policy_id TEXT,
  interval_seconds INTEGER NOT NULL,
  status TEXT NOT NULL,             -- running/stopped/error
  next_run_at INTEGER,
  last_run_at INTEGER,
  last_scan_id TEXT,
  overlap_policy TEXT DEFAULT 'skip', -- skip/queue
  created_at INTEGER, updated_at INTEGER
);

-- 每次 watch 运行的快照（按资产身份键）
CREATE TABLE watch_assets (
  watch_id TEXT NOT NULL,
  asset_type TEXT NOT NULL,         -- domain/ip/site/url/cert/service/vuln/endpoint...
  asset_key TEXT NOT NULL,          -- 规范化业务键
  last_seen_scan_id TEXT,
  first_seen_scan_id TEXT,
  last_seen_at INTEGER,
  missing_count INTEGER DEFAULT 0,
  data_json TEXT,
  PRIMARY KEY (watch_id, asset_type, asset_key)
);

-- 变更流水（只追加）
CREATE TABLE asset_changes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  watch_id TEXT NOT NULL,
  scan_id TEXT NOT NULL,
  asset_type TEXT NOT NULL,
  asset_key TEXT NOT NULL,
  change_type TEXT NOT NULL,        -- new/update/removed/reappeared
  diff_json TEXT,
  created_at INTEGER
);
```

**运行逻辑**：

1. `watch` 到点后创建一个普通 scan（复用现有 planner/queue/worker），`last_scan_id` 指向它；
2. 扫描完成（reduce/merger 之后）触发 `watch_diff`：按 `asset_type + asset_key` 与 `watch_assets` 比对；
3. 新出现 → `new`；字段变化 → `update` + `diff_json`；本轮未见 → `missing_count+1`，连续 N 轮（建议 2–3）才记 `removed`，避免单次失败误报；
4. 更新 `watch_assets`（先 upsert，再按本轮 seen 集合处理 missing）；
5. 发射 scan 事件 + 写 `asset_changes` + 走现有 `internal/notify` 通知；
6. `next_run_at = now + interval`（**无追赶**，与 ARL-Next 一致）；
7. 重入保护：该 watch 仍有 active scan 时，本轮跳过并只推进 `next_run_at`；
8. 孤儿自愈：project/target 被删除时，watch 自动停用并记录原因。

**API / MCP**：

- REST：`/api/v1/watches` CRUD、`/watches/:id/run`、`/watches/:id/runs`、`/asset-changes?watch_id=&since=`；
- MCP core：新增 `watch_start`、`watch_status`、`watch_results`，或把 `recon_start(mode=watch)` 作为参数；
- 前端：在 `views/schedules` 增加“持续监控”Tab，展示下次运行、最近变更、变更趋势。

**验收**：

- 同一目标连续两次扫描，第二次 `new` 为 0；
- 修改站点标题后，恰好产生一条 `site.update`，diff 含 before/after；
- 目标下线两轮后才产生 `removed`；
- watch 运行中再次到点不产生并发扫描；
- 删除 project 后 watch 自动停止且有审计记录。

### 10.3 P0-2：任务可观测性 v2

**问题**：XLens 有 scan/stage/job 状态与 `events?since`，但缺少 ARL-Next 那种“阶段耗时 + 心跳 + 日志流”的运维视图。

**建议**：

1. **阶段耗时**：新增 `stage_runs(scan_id, stage, attempt, started_at, ended_at, status, metrics_json)`；在 scheduler/worker 的阶段边界写入。前端展示阶段条与耗时。
2. **心跳**：job/scan 增加 `last_heartbeat_at`；worker 每 30–60 秒更新；reaper 仅在“lease 过期且心跳超时”时判定失联，避免误杀长任务。
3. **结构化日志**：新增 `scan_logs(scan_id, ts, level, phase, message, fields_json)`，追加写；提供 `GET /scans/:id/logs?after_id=` 游标接口；前端用增量拉取替代“每次 5000 条全量”。
4. **可选 SSE**：`GET /scans/:id/stream` 推送事件/日志；若不想引入长连接，保持游标轮询即可。
5. **前端轮询收口**：用现有 `usePolling(stopWhen: terminal)` 替换裸 `setInterval`，页面隐藏时暂停，终态自动停。

**验收**：长任务页面只拉增量；任务终态后 1 次内停止轮询；阶段耗时与实际执行误差 <1s；worker 被杀后 2 个心跳周期内被识别。

### 10.4 P0-3：资源预算与分级队列

**问题**：XLens 单进程内所有 capability 共用一个队列/并发池，深度扫描可能饿死快速侦察；外部二进制（naabu/nuclei/httpx）缺少统一预算。

**建议**（不需要引入 MQ）：

1. **Job class**：`light`（查询/画像/单点）、`heavy`（子域爆破/端口/爬虫）、`vuln`（nuclei/主动验证）。`jobs` 表加 `class` 字段，worker 按 class 分配独立并发额度。
2. **配额**：全局与每 scan 两级信号量；每 scan 设 `max_jobs`、`max_rps`、`max_runtime`；超出时排队或拒绝（明确错误码）。
3. **背压**：队列深度/租约数进入 metrics；达到阈值时 `recon_start` 返回“容量不足”而不是无限堆积。
4. **子进程治理**：外部工具统一超时、进程组 kill、输出上限、并发上限；记录每个二进制的耗时/失败率。
5. **内存/资源护栏**：单 scan 的 job 数、并发、响应体大小有硬上限；避免把“大 CIDR + 大字典”直接放大到全量。

**验收**：heavy 满载时 light 任务 P95 等待时间不超过阈值；单 scan 不能无限占用队列；取消后子进程被回收。

### 10.5 P0-4：停止/恢复语义收口

XLens 已有 `pausing/paused/cancelling/cancelled` 与 cancel wedge 测试，建议再核对四点：

1. **CAS 终态转移**：`UPDATE scans SET status=? WHERE id=? AND status IN (...)`，避免“用户停止”和“worker 完成”互相覆盖；
2. **取消幂等**：重复 cancel 不报错；取消时同时标记 queued jobs 为 cancelled，运行中的 job 发取消信号；
3. **重投递策略**：只有“非取消”的失败才重试；取消导致的失败不得重试；
4. **子进程回收**：取消必须 kill 整个进程组（naabu/nuclei/katana），不能只退出父进程。

**验收**：在任一阶段取消都能在超时内进入 cancelled；无残留 queued job；重启后不重复执行已取消的 job。

### 10.6 P1：四项能力补齐

1. **WIH 敏感信息/接口挖掘**（新 capability）
   - YAML 规则（enabled/pattern/probe/severity/exclude）；
   - 有界流式抓取（5MB/站、200 chunk、32KB 分块、30s Slowloris 上限）；
   - 同源 GET/HEAD 探针（20/站、3 重定向、16KB 正文、60s/站）；
   - 本地 JWT/AK 格式校验，不外发；
   - `(site, fnv_hash)` 去重，风险分级，接入 `capability_run` 与资产搜索。

2. **Nuclei 模板治理**
   - 模板白名单/黑名单（误报 ID 排除）；
   - 自定义模板入库前 YAML/AST 校验（参考 ARL `routes/poc.py:49-127`）；
   - 模板版本与策略绑定；
   - 结果保留 target+port+template_id，避免不同服务合并。

3. **MCP 治理中心 UX（不是改协议）**
   - 一次性明文 Key + 配置导出（SSE/stdio 两种）；
   - 工具开关矩阵与配额可视化；
   - 审计按 actor（user/agent/mcp:name）筛选；
   - 保持 XLens 现有 Token 模型（哈希、AllowedTools、过期、撤销）不变。

4. **前端体验**
   - 把 `asset-explorer` 的 `catalog.ts` 扩展成 ARL 式 `tabConfig`（端点/导出/删除/搜索字段同表驱动）；
   - 引入“pageSize 不一致即 miss、短页即 miss”的校验式缓存；
   - 状态词/阶段词分表（XLens 已有枚举，补展示层单一事实源）；
   - 侧边栏顺序按用户持久化（可选）。

### 10.7 P2：选择性借鉴

- **企业 OSINT**：不要拆微服务；做成 `internal/recon/source` 的可插拔适配器（ICP/TYC/FOFA/GitHub），独立队列与限速，失败不影响主扫描。
- **Python PoC**：不要嵌入 Go 主进程；做“受控 runner（容器/子进程）+ 白名单 + AST/静态校验 + 资源限额”，按需启用。
- **备份/恢复**：单文件 SQLite 备份简单，但应补“维护锁 + manifest/SHA256 + 恢复前一致性检查 + 失败保持可诊断”。
- **数据面防护**：把 ARL 的 SSRF/CSV/zip 路径穿越/下载票据清单纳入 XLens 的安全测试用例。
- **指纹安全护栏**：危险 stopwords、全坏规则拒绝、墓碑删除 + 缓存版本失效。

### 10.8 不建议照搬

| 不建议 | 原因 |
|---|---|
| Celery + RabbitMQ + Mongo + 9 容器 | XLens 单二进制的部署优势不应放弃 |
| `task`/`asset_*` 双表双写 | SQLite 下写入放大与一致性成本高；用“单资产表 + 来源/变更表”更合适 |
| Python 线程池 + GIL 模型 | Go goroutine + 信号量更适合高并发 |
| Flask-restx + `ConfigMeta` 动态元类 | 隐式属性访问难以静态分析；XLens 配置结构体更清晰 |
| 4000+ 行单文件 Vue | 维护成本高；XLens 的 TS/组合式拆分更好 |
| 5 秒全量拉 5000 条日志 | 用游标增量/SSE 替代 |
| 仅判 token 有无的权限模型 | XLens 已有 RBAC/routeRoles，应保持 |
| CI 不跑测试 | XLens 的 `make lint test build` 门禁应保持 |

### 10.9 建议路线图

| 阶段 | 周期 | 交付 | 验收指标 |
|---|---|---|---|
| P0 | 2–3 周 | watch 表 + 差异引擎 + API/MCP + 前端监控 Tab；阶段耗时/心跳/增量日志；job class 与配额 | 重复扫描 0 误报新增；变更 diff 准确；无并发重叠；heavy 不饿死 light |
| P1 | 4–6 周 | WIH capability；Nuclei 模板治理；MCP 治理中心 UX；前端 tabConfig/缓存/状态词 | 规则可配可禁；模板误报可排除；Key 一次性展示；页面回退不重拉 |
| P2 | 6–10 周 | OSINT 适配器；受控 PoC runner；备份维护锁；安全用例补齐 | 外部源失败不影响主流程；PoC 沙箱隔离；恢复可审计 |

### 10.10 结论

ARL-Next 值得 XLens 学的不是“Python + Celery + Mongo 这套栈”，而是它在真实故障中打磨出的**四个机制**：

1. **阶段容错 + 心跳 + 日志**，让长任务“可观察、可解释、可收敛”；
2. **持续监控 + 资产基线 + 变更 diff**，把“扫描工具”变成“资产情报平台”；
3. **多层资源隔离 + OOM 牺牲顺序**，让单机也能稳定跑多类任务；
4. **停止/失败/重投递的竞态收口**，让分布式状态机在异常下仍然一致。

XLens 的 Go 单二进制、持久 Job 队列、TS 前端、MCP Token 模型已经优于 ARL-Next 的对应部分。下一步的正确做法是：**保持自身架构优势，只补“监控/可观测/资源预算/停止语义”四块短板，并把 WIH、模板治理、MCP 治理中心作为差异化能力逐步接入。**

---

## 附录 A：关键文件索引

| 主题 | 文件 |
|---|---|
| Celery 拓扑/分发/失败处理 | `backend/app/celerytask.py` |
| 自研调度守护 | `backend/app/scheduler.py` |
| 域名流水线 | `backend/app/tasks/domain.py` |
| IP 流水线 | `backend/app/tasks/ip.py` |
| 站点子流水线/心跳/统计 | `backend/app/services/commonTask.py` |
| 任务下发/回滚 | `backend/app/helpers/task.py` |
| 计划任务 | `backend/app/helpers/task_schedule.py`、`backend/app/routes/task_schedule.py` |
| 监控 API | `backend/app/routes/scheduler.py` |
| 枚举/状态机 | `backend/app/modules/__init__.py` |
| 并发配置 | `backend/app/utils/performance_config.py` |
| 动态配置 | `backend/app/config.py` |
| Worker 启动/资源隔离 | `backend/start_worker_prod.sh` |
| 部署拓扑 | `docker-compose.prod.yml`、`frontend/default.conf.prod` |
