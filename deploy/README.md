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
# 如需 SYN 扫描（后续版本）：AmbientCapabilities=CAP_NET_RAW

[Install]
WantedBy=multi-user.target
```

## 运维要点

- **优雅停机**：SIGTERM → HTTP 先关 → engine drain（最长 10s）→ 中断任务标记 `interrupted by restart`（partial_ok，资产保留）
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
