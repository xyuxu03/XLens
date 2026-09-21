# ADR 0007: 单二进制部署形态——移除 Docker、SQLite 唯一引擎、web 单模式

日期: 2026-09-21
状态: 已接受

## 背景

M0–M7 完成后，XLens 的部署形态是 docker-compose（xlens + PostgreSQL + nginx 反代 Vue）。
目标产品形态与之冲突：

- 最终用户只拿到一个二进制 `xlens`，`xlens web`（浏览器）即可运行；
- 不要求安装 Docker、Node.js、Nginx、PostgreSQL、任何 PD CLI；
- 自托管定位（部署在用户自己的服务器），非多租户服务。

对 PostgreSQL 使用面做过全量审计（15 表 / 4 迁移 / 58 条 SQL / 2 事务点 / 单进程并发写），
结论：**SQLite 全量可承载，仅 3 条语句需语义重写，无架构性障碍**。

## 决策

1. **彻底移除 Docker 部署**（P0）：Dockerfile ×3、compose ×3、nginx 反代、dockerignore、
   相关文档章节全部删除。部署文档改为二进制 + systemd + SYN `setcap`。
2. **SQLite 是唯一存储引擎**（P2）：`internal/storage` **原地替换**为
   `database/sql` + `modernc.org/sqlite`（纯 Go，保证 CGO off 静态构建）；
   **不做 `database.driver` 抽象、不保留 PG 实现**——未来确有多机/团队需求再立项评估。
   - 迁移集 0001–0004 重写为 SQLite 方言单集（goose `DialectSQLite3`），既有 PG
     部署不做数据迁移（pre-release，无存量负担）；
   - 三条 PG 语义重写：① `LeaseJob` 的 `FOR UPDATE SKIP LOCKED` → `BEGIN IMMEDIATE`
     事务内选最旧 + 租约更新（单写者模型下无双租，语义等价）；②③ `UpsertAsset/UpsertEdge`
     的 JSONB `||` 合并与 tags 数组运算 → Go 侧合并（保持"右键覆盖"语义，避免
     json_patch 递归合并的漂移）；
   - `ILIKE→LIKE`、`ANY→IN`、`make_interval→绑定 Go 时间`、`$N→?` 等机械替换照审计执行；
   - 测试：存储一致性套件 mem + SQLite 常跑（无门控），PG 门控测试（`XLENS_TEST_DSN`）
     随 PG 实现一并移除。
3. **运行目录**（P1）：平台标准目录（config/data/logs/cache 按三平台矩阵），
   覆盖顺序 `--data-dir` > `XLEN_DATA_DIR` > 便携模式（二进制旁有 `config/` 或
   `xlens.yaml` 即收拢至二进制目录）> 平台默认；二进制目录默认零写入。
4. **嵌入资源**（P3）：Vue dist 经 `internal/webui` `//go:embed` + gin SPA 回退；
    nuclei 模板由 tools/respack 打包为 gzip tar 内嵌（实测约 9.5MB，13755 个模板），
    首启按版本戳释放至
   `<data>/resources/nuclei-templates/`。
5. **单模式入口**（P4）：`xlens web`（gin 对外监听；`serve` 保留为别名）。构建剖面：
   `CGO_ENABLED=0` 静态可交叉编译。SYN 扫描需 libpcap/CGO，仅 `make build-syn`
   剖面支持，默认 connect。
6. **首启初始化**（P5）：开放注册端点；**首个成功注册的账号在单事务内原子获得
   system_admin**（SQLite 单写者天然串行），后续注册为 viewer；system_admin 不可被
    禁用/降级/删除（后端硬保护）；静态 master token 保留（Agent 免交互）。
   角色：system_admin / admin / viewer。

## 后果

- 用户获得单二进制（实测约 177MB，含模板内嵌），`xlens web` 冷启动零外部依赖；
- 放弃（暂不做）：多进程 Worker、多租户、PG 集中存储、compose 运维——自托管定位明确；
- pgx/pgxpool 从直接依赖移除；nuclei 间接引入的 mattn/go-sqlite3（CGO）在静态剖面
  编译为无害 stub；
- scan_event 无清理的遗留问题在 P2 迁移中顺带补 retention。

## 修订记录

- 2026-09-21：取消原计划的 `xlens cli`（Wails 桌面）双模式，仅保留 `xlens web`。
  原因：产品定位为服务器自托管 web 部署，桌面 webview/cgo 工具链（webkit2gtk 等）
  的维护成本大于收益。
- 2026-09-21：收尾补齐——scan_event retention 实际落地（`events.retention_days`，
  默认 30 天、0 = 永久保留；启动 + 每 6 小时后台清理，迁移 0002 补 created_at 索引）；
  release 版本号注入（`git describe` → `main.version`，Makefile 统一 LDFLAGS）。
