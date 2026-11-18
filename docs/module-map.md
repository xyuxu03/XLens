# XLens 模块地图

```text
cmd/xlens / MCP / REST
        ↓
internal/service（项目、扫描、编排、规则、平台运维）
        ↓
internal/scanner（planner → scheduler → queue → worker → exec）
        ↓
internal/adapter（ProjectDiscovery 与进程内适配器）
        ↓
internal/storage（SQLite、迁移、备份/恢复）
```

## 运行时与交付

- `cmd/xlens`：Web、stdio MCP、账号、迁移、在线备份与离线恢复入口；统一后台任务取消/等待、健康检查与单实例锁。
- `internal/config`：YAML/环境变量配置和首启 O_EXCL 配置生成。
- `internal/dirs`：运行目录解析、敏感权限只读检查和数据目录 flock。
- `internal/logging`：stderr + 有界文件轮转；轮转错误显式返回。
- `internal/storage`：SQLite DSN/PRAGMA 自检、goose 迁移、调度 CAS、`VACUUM INTO` 与暂存恢复。
- `internal/service/orchestration`：定时扫描、资产变化监控、批次和根后台任务管理。
- `internal/service/platform`：系统健康、运行时配置、ICP、情报监控和平台设置。
- `internal/service/rules`：规则目录与受管模板安全写入。
- `internal/service/scan`：扫描服务及截图文件生命周期。
- `deploy`：最小 systemd 单元和备份、恢复、升级/回滚手册。
- `.github/workflows/ci.yml`：与 `make ci XL_LINT=vet` 对齐的自托管门禁。

扫描执行、网络出口、认证、API 和前端分别位于 `internal/scanner`、`internal/netx`、`internal/auth`、`internal/api`、`web`。跨层配置在 `cmd/xlens` 组装，适配器不直接读取 YAML。
