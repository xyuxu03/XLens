# XLens 部署与运维（PostgreSQL 单库）

> 架构：单进程 XLens + 单实例 PostgreSQL。PostgreSQL 是唯一生产数据库；
> `data/` 只保存规则、模板、日志、`auth-secret`、备份和本地密钥；业务状态全部在 PostgreSQL。
>
> 服务运行只需要 PostgreSQL；`xlens backup` / `xlens restore` 额外需要宿主机的
> `pg_dump` / `pg_restore`（仅这两个命令需要）。可选截图能力需要 Chrome/Chromium，
> 但未安装只影响截图，不影响扫描主流程。

## 前置条件

- Linux amd64（静态纯 Go 二进制，`CGO_ENABLED=0` 构建，不依赖 cgo）。
- PostgreSQL 14+（推荐 16/18），已创建独立数据库与账号。
- 宿主机或可连通的 PostgreSQL 客户端工具 `pg_dump` / `pg_restore`
  （仅备份/恢复命令需要；运行服务本身不调用它们）。
- 一个可写的便携根目录（二进制所在目录），用于 `data/`
  （`data/config.yaml`、规则、`data/logs/`、`data/cache/`、`auth-secret`、备份和实例锁）。
  数据库并发由 PostgreSQL 负责；本地文件并发仍由 `data/.xlens.lock` 的 flock 保护。
- 可选：Chrome/Chromium（页面截图）；Nuclei 模板与规则数据（缺失时启动告警、相应能力降级）。

最小初始化示例（在 PostgreSQL 主机执行）：

```sql
CREATE ROLE xlens LOGIN PASSWORD 'replace-me';
CREATE DATABASE xlens OWNER xlens;
```

DSN 示例：

```text
postgres://xlens:replace-me@127.0.0.1:5432/xlens?sslmode=disable
```

公网/跨主机部署请启用 TLS（`sslmode=require` 或 `verify-full`），并限制
数据库只允许 XLens 主机访问。XLens 启动时会拒绝连接到只读副本
（`pg_is_in_recovery=true`）。

## 交付包结构

```text
xlens-vX.Y.Z-linux-amd64/
├── xlens                    # 唯一二进制（内嵌 Vue 控制台 + PostgreSQL 初始化 schema）
└── data/
    ├── config.example.yaml  # 配置示例（复制/改名后修改监听地址、DSN 等）
    ├── fingerprints/        # 指纹语料（webapp.json、fingerprints.json）
    ├── cdn/                 # CDN 供应商后缀规则（cdn.json）
    ├── dicts/               # 字典（brute-words、fuzz-paths、dictionaries/）
    └── nuclei/              # 完整上游 nuclei-templates + 精选模板（含 dast/）
```

不提供 `/opt`、`/var/lib` 或 systemd 安装。解压后复制
`data/config.example.yaml` 为配置文件，修改 DSN 后直接运行 `./xlens` 即可。

**二进制内嵌**：Vue 控制台、PostgreSQL 初始化 schema SQL。
**外置数据**：规则/模板在 `data/`；数据库在 PostgreSQL。

## 便携启动

```bash
tar xzf xlens-vX.Y.Z-linux-amd64.tar.gz
cd xlens-vX.Y.Z-linux-amd64
cp data/config.example.yaml data/config.yaml
# 修改 data/config.yaml 的 database.host/port/user/password/dbname
./xlens
```

不需要创建系统用户，不写 `/opt` 或 `/var/lib`。默认以二进制所在目录为根：

```text
<root>/
├── xlens
└── data/
    ├── config.yaml  # 固定读取这里，不读其他位置
    ├── logs/        # 运行日志
    ├── cache/       # nuclei 引擎缓存
    └── ...          # 规则、运行期 auth-secret/lock
```

`data/config.yaml` 中的 `database.*` 是唯一来源（连接串由 `host/port/user/password/dbname` 自动生成，也可直接写 `dsn`）；XLens 不读取环境变量。
`data/nuclei/` 直接递归加载完整模板，不需要启动时复制。

启动顺序：
1. 读取 `<data>/config.yaml`（固定位置，不读其他路径）；
2. 获取 `<data>/.xlens.lock`（防止同一数据目录启动两个进程）；
3. 连接 PostgreSQL（拒绝只读副本），幂等初始化 PostgreSQL schema（`schema.sql`）；
4. 从 `<data>/` 加载规则并灌入数据库；
5. 直接递归加载 `<data>/nuclei/` 中的完整上游模板与精选模板，不再复制到
   独立的种子目录（运行期还会生成引擎缓存 `data/cache/nuclei/`）；
6. 启动 Web 控制台 / 后台任务。

**首次登录**：打开 `http://<listen>/`，注册第一个账号（自动
`system_admin`）；之后注册接口关闭，后续账号由管理员在控制台创建。

## 健康检查

默认监听 `127.0.0.1:8080`（以 `config.yaml` / `--host/--port` 为准）：

```bash
curl -fsS http://127.0.0.1:8080/health          # liveness：进程 + HTTP loop
curl -fsS http://127.0.0.1:8080/health/ready    # readiness：调度器 + 数据库
curl -fsS http://127.0.0.1:8080/api/v1/health   # 与 /health/ready 相同
```

`/health` 只证明进程存活；`/health/ready` 与 `/api/v1/health` 会在 2s 超时内
查询真实数据库并检查调度器是否在运行。非 loopback 监听且账号系统不可用时，
服务会拒绝启动而不是进入半可用状态。

## 数据库初始化

数据库只做幂等初始化，不做版本化迁移。正常启动会自动确保 schema 存在；也可单独执行：

```bash
./xlens init --data-dir .
```

## 在线备份

```bash
./xlens backup --data-dir . \
  --output data/backups/xlens-$(date -u +%Y%m%d-%H%M%S).dump
```

`pg_dump` 以 `--format=custom --no-owner --no-privileges` 运行，参数数组
直接传给进程（不经过 shell），30 分钟超时；完成后用
`pg_restore --list` 解析校验。备份文件以 0600 创建，且不会覆盖已存在的路径
（`O_EXCL`）；失败会自动删除半份文件。

凭据安全：DSN 中的密码会被移出 argv，通过 `PGPASSWORD` 环境变量传给
`pg_dump`/`pg_restore`；不会写入临时密码文件，工具 stderr 在返回前会
同时脱敏原始/URL 编码形式的密码。

也可直接使用 PostgreSQL 工具（例如由 DBA 统一备份）：

```bash
pg_dump --format=custom --no-owner --no-privileges \
  --file=/backup/xlens.dump \
  'postgres://xlens:secret@127.0.0.1:5432/xlens?sslmode=disable'
```

## 停服恢复

```bash
# 先停止正在运行的 xlens 进程

# 自动先做一份 pre-restore 备份，再执行恢复
./xlens restore --data-dir . \
  --input data/backups/xlens-YYYYMMDD-HHMMSS.dump

./xlens
```

`restore` 需要数据目录实例锁，服务未停止会失败。`pg_restore` 使用
`--clean --if-exists --no-owner --no-privileges --single-transaction`，60
分钟超时；命令失败会输出明确 stderr。恢复前生成的
`xlens-pre-restore-*.dump` 是回滚工件；恢复失败时保留该文件，可再次
`restore`。

## 升级与回滚

升级：
1. `./xlens backup --output data/backups/...`（在线，先留好回滚点）；
2. 停止 xlens 进程；
3. 替换二进制与 `data/` 下的规则目录，保留 `config.yaml`；
4. `./xlens init --data-dir .`（可省略，启动时会自动初始化）；
5. `./xlens`；
6. 检查 `/health` 与 `/health/ready`。

回滚：
1. 停止 xlens 进程；
2. 用 `./xlens restore --input <升级前备份>` 恢复数据库（会再生成一份 pre-restore 备份）；
3. 换回旧二进制与旧规则目录；
4. `./xlens` 并检查健康接口。

数据库 schema 通过幂等初始化语句维护；若初始化失败，服务不会在“半连接”
状态启动（连接/初始化错误直接退出）。

## 文件权限

- 便携目录建议只给运行账号可写：`chmod 0750 <root>`。
- `data/config.yaml` 与 `data/auth-secret`：`0600`（含 DSN/账号 secret）。
- `data/fingerprints/`、`data/cdn/`、`data/dicts/`、`data/nuclei/`：目录 `0755`、文件 `0644`（规则不是 secret）。
- `data/backups/*.dump`、`data/.xlens.lock`：`0600`。
- 既有敏感文件权限过宽时启动只告警，不会自动 chmod；请手工收紧。

## 故障处理

- **`database is not configured`**：在 `config.yaml` 中填写
  `database.host/port/user/password/dbname`（或 `database.dsn`）；XLens 不接受 SQLite 文件路径。
- **`load worker settings:` 启动失败**：`settings` 表中的 `engine.workers`
  损坏或越界；修复/删除该行后重启（不会静默回退默认值）。
- **连接失败 / 只读副本**：检查 DSN、防火墙、`pg_is_in_recovery()`；
  只读副本会被拒绝启动。
- **初始化失败**：查看 `data/logs/xlens.log`，确认数据库账号有 DDL 权限；
  修复后重试，已有表和数据不会被覆盖。
- **备份失败**：确认 `pg_dump` 在 PATH 中、DSN 可连、目标目录可写；
  失败不会留下半份备份，也不会覆盖已有文件。
- **恢复失败**：保留 `xlens-pre-restore-*.dump`，必要时再次 `restore`。
- **权限错误**：确认 `data/config.yaml` 与 `data/auth-secret` 为 `0600`，且运行账号可写根目录。
- **规则/模板缺失**：程序照常启动但日志告警，相应能力降级。
- **截图失败**：安装 Chrome/Chromium 后重试；未安装不影响扫描。
- **端口占用**：启动非零退出，查看日志。

## 反向代理与实时控制台（SSE）

控制台的实时状态通过同源 SSE 提供：

- `GET /api/v1/scans/:id/stream`：单个任务的状态/进度/终态通知；
- `GET /api/v1/events/stream`：任务列表、首页和项目范围的变更通知；
- `GET /api/v1/scans/:id/events/window`：历史日志窗口（普通 JSON）。

默认同源部署即可使用。反向代理需要关闭 SSE 路径的缓冲、缓存和压缩，
并保持较长的读取超时（建议心跳 15 秒、代理读取超时 ≥ 75 秒）：

```nginx
location ~ ^/api/v1/(scans/[^/]+/stream|events/stream)$ {
    proxy_pass http://xlens_backend;
    proxy_http_version 1.1;
    proxy_set_header Connection "";
    proxy_buffering off;
    proxy_cache off;
    gzip off;
    proxy_read_timeout 75s;
}
```

登录态通过 `Authorization` 头传递，代理不得将其写入访问日志；不要把令牌放在
URL 或查询参数中。部署在需要浏览器携带 `Last-Event-ID` 的跨域环境时，CORS
允许的请求头需包含 `Authorization`、`Last-Event-ID` 与 `Content-Type`。

可用环境变量关闭/灰度实时能力（无需修改数据库；旧客户端仍可使用 REST 轮询）：

```bash
XLENS_CONSOLE_REALTIME=0          # 关闭全部实时流
XLENS_CONSOLE_SCAN_STREAM=0       # 仅关闭单任务详情流
XLENS_CONSOLE_SCOPE_STREAM=0      # 仅关闭列表/首页范围流
```

`GET /api/v1/capabilities` 的 `console` 字段会返回
`stream_version / event_window / compact_scans / aggregate_counts / scan_stream / scope_stream`，
控制台据此自动降级为 REST 轮询。
