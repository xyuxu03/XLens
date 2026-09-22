# 部署说明

> **部署形态**：XLens 是标准 Go 单二进制应用，不依赖 Docker / Node.js / Nginx / PostgreSQL 或其他外部运行时。
> 单二进制路线（内嵌 SQLite、Vue 静态资源与 nuclei 模板内嵌、`web` 单模式入口）
> 见 [ADR 0007](../docs/adr/0007-single-binary.md) 与 [开发规划](../docs/development-plan.md) 的 P0–P6。

## 二进制部署（当前形态）

```bash
./xlens migrate --config /etc/xlens/xlens.yaml   # 或 web 启动时自动迁移
./xlens web --config /etc/xlens/xlens.yaml
```

- 监听：`listen`（默认 `127.0.0.1:8080`；对外服务改 `0.0.0.0:8080` + 反代/防火墙）
- 数据：内嵌 SQLite，默认 `<数据目录>/xlens.db`（零外部依赖）
- 鉴权：账号系统（见下）+ 可选静态 `token`（master/Agent 凭据）

### 首次设置（账号）

启动后浏览器打开控制台，登录页会自动进入**初始化注册**：首个注册账号原子成为
**system_admin**（并发安全），后续注册为 viewer。也可以直接用 CLI 建号：

```bash
xlens user add -u admin -p '<strong-password>' -r admin   # 也可 -r system_admin
xlens user add -u viewer -p '<strong-password>'           # 只读用户
```

角色：`system_admin`（用户管理，不可被禁用/降级）> `admin`（全部扫描/资产操作）> `viewer`（只读）。
注册仅用于首启引导（第一个注册即 system_admin），此后注册关闭——账号由 system_admin 在控制台创建
（或 CLI `xlens user add`）；Agent/MCP 用静态 `Authorization: Bearer <token>`。

### systemd

`/etc/systemd/system/xlens.service`：

```ini
[Unit]
Description=XLens
After=network.target

[Service]
User=xlens
ExecStart=/usr/local/bin/xlens web --config /etc/xlens/xlens.yaml
Restart=on-failure
# SYN 扫描模式（adapters.naabu.scan_mode: "s"）需原始套接字能力：
# AmbientCapabilities=CAP_NET_RAW
# CapabilityBoundingSet=CAP_NET_RAW

[Install]
WantedBy=multi-user.target
```

## SYN 扫描（可选，默认关闭）

默认 **connect 模式**（`adapters.naabu.scan_mode: "c"`），无特权要求、无 CGO，纯静态构建。
需要 SYN 扫描（更快更隐蔽）时：

```bash
make build-syn          # CGO + libpcap 构建（需 libpcap-dev）
sudo setcap cap_net_raw+ep ./xlens
# 配置 adapters.naabu.scan_mode: "s" 后运行
```

特权缺失时 naabu 自动降级 connect，不失败。

## 运维要点

- **优雅停机**：SIGTERM → HTTP 先关；在途 job 由租约队列接管，重启后经 reaper 回收续跑（ADR 0003）
- **升级**：替换二进制 → 重启（迁移自动执行）
- **DNS**：若环境存在 fake-ip（Clash TUN 等），必须配置 `adapters.dnsx.resolvers` 直连 resolver
- **日志**：`log.format: json` 可直接接采集；P1 起默认双写轮转文件
- **浏览器策略**：katana 用纯 Go standard 引擎；nuclei headless 模板默认禁用，不下载 Chrome

## 运行目录（P1 落地）

| 平台 | config | data | logs | cache |
|---|---|---|---|---|
| Linux | `~/.config/xlens` | `~/.local/share/xlens` | `~/.local/state/xlens/logs` | `~/.cache/xlens` |
| macOS | `~/Library/Application Support/XLens` | 同左 | `~/Library/Logs/XLens` | `~/Library/Caches/XLens` |
| Windows | `%APPDATA%\XLens` | `%APPDATA%\XLens\data` | `%LOCALAPPDATA%\XLens\logs` | `%LOCALAPPDATA%\XLens\cache` |

- 覆盖顺序：`--data-dir` > `XLEN_DATA_DIR` > 便携模式（二进制旁存在 `config/` 或 `xlens.yaml` 时全部收拢） > 平台标准目录
- 二进制所在目录默认零写入
