# XLens 最小部署与恢复

## 部署

1. 构建发布二进制：`make release`。
2. 将 `xlens` 安装到 `/opt/xlens/xlens`，确保运行用户可执行；浏览器截图另需 Chromium/Chrome。
3. 安装 `deploy/xlens.service` 到 `/etc/systemd/system/xlens.service`，执行 `systemctl daemon-reload`。
4. 首次执行 `systemctl start xlens` 会在 `/var/lib/xlens/config/xlens.yaml` 创建 0600 配置。查看启动日志中的 master token，随后妥善保存并限制日志访问。
5. 默认只监听 `127.0.0.1:8080`。公网访问应使用 HTTPS 反向代理；如果直接绑定非 loopback，必须配置静态 token 或确保账号认证可用，否则进程拒绝启动。
6. `systemctl enable xlens`。就绪探针使用 `/health/ready`（或 `/api/v1/health`），`/health` 仅表示进程存活。

单元文件使用 `DynamicUser=yes` 和 `/var/lib/xlens`，不依赖固定 UID。升级前确认配置、数据库、WAL 和 `auth-secret` 不暴露给 group/other；XLens 启动会告警，但不会擅自 chmod 既有文件。

## 在线备份

```bash
# 服务保持运行；VACUUM INTO 生成一致性快照，源库与备份都执行 quick_check。
/opt/xlens/xlens backup --data-dir /var/lib/xlens \
  --output /var/lib/xlens/backups/xlens-$(date -u +%Y%m%d-%H%M%S).db
```

备份文件必须不存在；命令以 0600 创建并验证后才报告成功。备份目录应纳入独立加密/访问控制和异地复制策略。截图、规则与配置不在 SQLite 中，需要同时备份 `/var/lib/xlens/{config,screenshots,nuclei-templates,dictionaries}`（不存在的目录可跳过）。

## 停止、恢复、升级

```bash
systemctl stop xlens
/opt/xlens/xlens restore --data-dir /var/lib/xlens \
  --input /var/lib/xlens/backups/xlens-YYYYMMDD-HHMMSS.db
/opt/xlens/xlens migrate --data-dir /var/lib/xlens
systemctl start xlens
```

恢复要求服务停止，并通过数据目录 flock 防止与控制面并发。命令先校验输入，再在同文件系统暂存、复制并二次 `quick_check`，最后原子替换数据库；旧库保留为数据目录中的 `.xlens-pre-restore-*.db`。旧的 WAL/SHM 不会套用到恢复快照。恢复后同时还原同一时点的配置和文件资产，再执行迁移与就绪检查。

升级流程：在线备份 → 停止服务 → 替换二进制 → `xlens migrate --data-dir /var/lib/xlens` → 启动并检查 `/health/ready`。应用回滚时，先停止服务，再恢复与旧二进制兼容的备份；不要仅回滚二进制而保留未知的新 schema。

## 故障处理

- **端口占用/数据库 PRAGMA 自检失败**：启动返回非零，资源按统一路径清理；检查 `journalctl -u xlens`。
- **后台任务未在 15 秒内停止**：停机报告失败，不把未决任务伪装成正常停止。
- **恢复校验失败**：暂存文件删除，原库保持不变或自动回滚；保留命令输出中的旧库路径用于人工恢复。
