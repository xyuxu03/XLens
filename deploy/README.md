# XLens 部署与运维

## 交付包结构

```
xlens-vX.Y.Z-linux-amd64.tar.gz
└── xlens-vX.Y.Z-linux-amd64/
    ├── xlens                    # 二进制（内嵌 Vue 控制台 + DB 迁移）
    ├── config.yaml              # 预置配置（监听地址、端口、模板路径等）
    ├── data/
    │   ├── rules/               # 指纹语料、字典、Nuclei 种子模板、暴力词表
    │   └── nuclei-templates/    # 固定版本官方 Nuclei 模板（离线可用）
    ├── xlens.service             # systemd 单元
    ├── install.sh               # 可选：安装到 /opt/xlens + 权限收紧
    └── INSTALL.md               # 本文档
```

**二进制内嵌**：Vue 控制台（`go:embed`）、SQLite 迁移 SQL。这些是程序自管理的一部分，不适合外置。

**外置数据**：指纹/字典/Nuclei 种子/词表在 `data/rules/`；官方 Nuclei 模板在 `data/nuclei-templates/`。程序启动时从 `<data>/rules/` 加载规则数据并灌入数据库；缺失时降级为空数据集（程序照常启动，内置规则为空）。

## 安装

### 方式一：install.sh（推荐，生产部署）

```bash
tar xzf xlens-vX.Y.Z-linux-amd64.tar.gz
cd xlens-vX.Y.Z-linux-amd64
sudo ./install.sh
```

`install.sh` 做的事：
1. 拷贝二进制到 `/opt/xlens/xlens`
2. 拷贝 `data/` 到 `/var/lib/xlens/`，权限收紧为 0600
3. 拷贝 `config.yaml` 到 `/var/lib/xlens/config/config.yaml`
4. 安装 systemd 单元到 `/etc/systemd/system/xlens.service`
5. `systemctl daemon-reload && systemctl enable xlens`

### 方式二：手动安装

```bash
sudo mkdir -p /opt/xlens /var/lib/xlens
sudo cp xlens /opt/xlens/xlens
sudo cp -r data /var/lib/xlens/
sudo cp config.yaml /var/lib/xlens/config/config.yaml
sudo cp xlens.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable xlens
```

## 首次启动

```bash
sudo systemctl start xlens
```

1. 程序读取 `/var/lib/xlens/config/config.yaml`，初始化 SQLite 数据库（`/var/lib/xlens/xlens.db`）。
2. 自动运行数据库迁移。
3. 从 `/var/lib/xlens/data/rules/` 加载规则数据（指纹、字典、Nuclei 种子）灌入数据库。
4. 加载 `/var/lib/xlens/data/nuclei-templates/` 下的官方 Nuclei 模板。
5. 启动 Web 控制台，监听 `config.yaml` 中 `listen` 指定的地址。

**首次登录**：打开浏览器访问 `http://<listen地址>/`，注册第一个管理员账号（自动获得 `system_admin` 角色）。首个账号注册后，注册接口自动关闭——后续账号由 `system_admin` 在控制台「设置 → 用户」创建。

> **注意**：XLens 不再使用"启动日志 master token"机制。认证完全基于账号系统（JWT）+ MCP Token（控制台签发）。

## 配置

配置文件位于 `/var/lib/xlens/config/config.yaml`（从交付包的 `config.yaml` 拷贝）。关键字段：

```yaml
listen: "127.0.0.1:8080"        # 监听地址；公网部署必须用 HTTPS 反代

# 种子数据目录：<data>/rules/（指纹、字典、Nuclei 种子）
# 缺失时程序照常启动但内置规则为空

adapters:
  nuclei:
    template_dirs: []           # 留空 = 默认 <data>/nuclei-templates/
```

**安全默认**：`listen` 默认 `127.0.0.1:8080`（仅 loopback）。改为非 loopback 地址时，如果没有可用账号认证，程序拒绝启动。

## 在线备份

```bash
/opt/xlens/xlens backup --data-dir /var/lib/xlens \
  --output /var/lib/xlens/backups/xlens-$(date -u +%Y%m%d-%H%M%S).db
```

备份使用 `VACUUM INTO` 生成一致性快照，服务保持运行。备份文件以 0600 创建并验证后才报告成功。

## 停止、恢复、升级

```bash
sudo systemctl stop xlens
/opt/xlens/xlens restore --data-dir /var/lib/xlens \
  --input /var/lib/xlens/backups/xlens-YYYYMMDD-HHMMSS.db
/opt/xlens/xlens migrate --data-dir /var/lib/xlens
sudo systemctl start xlens
```

**升级流程**：在线备份 → 停止服务 → 替换二进制 + data/ → `xlens migrate` → 启动并检查 `/health/ready`。

## 故障处理

- **端口占用/数据库 PRAGMA 自检失败**：启动返回非零，检查 `journalctl -u xlens`。
- **后台任务未在 15 秒内停止**：停机报告失败，不伪装正常停止。
- **种子目录缺失**：程序照常启动但日志告警；内置规则为空，需从控制台手动导入或同步。
- **Nuclei 模板缺失**：`vuln_scan` 能力自动禁用，日志 `nuclei has NO templates — vuln_scan is disabled`。
