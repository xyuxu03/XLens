# 部署说明

## Docker Compose（推荐）

```bash
XLENS_TOKEN=<strong-token> docker compose up -d --build
```

- `postgres:16-alpine` + 健康检查 + 数据卷
- xlens 容器：非 root 用户、CGO 禁用（naabu connect 模式无需 libpcap）、自动迁移
- 镜像构建只用 vendor/（离线，不访问 GitHub）

环境变量（覆盖 xlens.yaml，`__` → 嵌套）：

| 变量 | 示例 |
|---|---|
| `XLENS_TOKEN` | 生产必须强 token |
| `XLENS_DATABASE__DSN` | `postgres://xlens:xlens@postgres:5432/xlens?sslmode=disable` |
| `XLENS_LISTEN` | `0.0.0.0:8080` |
| `XLENS_ADAPTERS__DNSX__RESOLVERS` | `["223.5.5.5","119.29.29.29"]`（避 DNS 污染） |
| `XLENS_ADAPTERS__SUBFINDER__PROVIDER_CONFIG` | `/var/lib/xlens/provider-config.yaml` |

## Web 控制台（compose 覆盖文件，可选）

前端（`web/`，Vue3 控制台）以 nginx 容器部署，**同源反代** `/api/v1` 与 `/mcp`
到 xlens 服务（SSE/MCP 流已关闭缓冲）：

```bash
docker compose -f docker-compose.yml -f docker-compose.web.yml up -d --build
# 浏览器访问 http://<host>/ ，登录令牌 = XLENS_TOKEN
```

- `web/Dockerfile`：node 构建（默认 `VITE_SERVICE_BASE_URL=""` → 前端请求同源；
  需要指向别处时传 build-arg `--build-arg VITE_SERVICE_BASE_URL=https://api.example.com`）
- `deploy/nginx.conf`：SPA history 回退 + `/assets` 长缓存 + `/api/v1`、`/mcp` 反代
- 仅 API 部署（无前端）时不用该覆盖文件，`web/` 目录不影响后端镜像

## 二进制部署

```bash
./xlens migrate --config /etc/xlens/xlens.yaml   # 或 serve 自动迁移
./xlens serve --config /etc/xlens/xlens.yaml
```

systemd 示例（`/etc/systemd/system/xlens.service`）：

```ini
[Unit]
Description=XLens
After=network.target postgresql.service

[Service]
User=xlens
ExecStart=/usr/local/bin/xlens serve --config /etc/xlens/xlens.yaml
Restart=on-failure
# SYN 扫描模式（adapters.naabu.scan_mode: "s"）：需授予原始套接字能力
# AmbientCapabilities=CAP_NET_RAW
# CapabilityBoundingSet=CAP_NET_RAW

[Install]
WantedBy=multi-user.target
```

## 运维要点

- **优雅停机**：SIGTERM → HTTP 先关；在途 job 由 PG 租约队列接管，重启后经 reaper 回收续跑（ADR 0003）
- **DNS**：若环境存在 fake-ip（Clash TUN 等），必须配置 `adapters.dnsx.resolvers` 直连 resolver，否则解析结果被污染
- **升级**：替换二进制/镜像 → 重启（goose 迁移自动执行）；vendor 同步升级命令：`go mod tidy && go mod vendor`
- **日志**：JSON 格式（`log.format: json`）可直接接入采集


## SYN 扫描特权 profile（可选，默认关闭）

默认构建与部署均为 **connect 模式**（`adapters.naabu.scan_mode: "c"`），无特权要求。
如需 SYN 扫描（更快速、更隐蔽），使用专用 profile：

```bash
docker compose -f docker-compose.yml -f docker-compose.syn.yml up -d --build
```

- `Dockerfile.syn`：libpcap + CGO 构建（`make build-syn` 本地等价）
- `docker-compose.syn.yml`：`user: root` + `cap_add: NET_RAW` + `scan_mode: "s"`
- 请求 SYN 扫描但特权缺失时，naabu 自动降级 connect（不失败）
- 本地二进制模式：`sudo setcap cap_net_raw+ep ./xlens` 后以 `scan_mode: "s"` 运行

## 浏览器策略（Chrome）

katana 使用 standard 引擎（纯 Go，无浏览器）；nuclei 的 headless/code/file 模板在 SDK 中默认
禁用，XLens 不启用也不自动下载 Chrome。如未来需要 headless，必须显式配置
`UseInstalledChrome`/`SystemChromePath` 并在容器内预装浏览器。
