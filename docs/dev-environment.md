# XLens 开发环境与构建说明

## 工具链

- Go 1.27.1 安装于 `~/tools/go`，`~/.bashrc` 已追加 PATH
- GOPROXY 已设为 `https://goproxy.cn,direct`；本机可直连外网（GitHub 等），无需代理

## 依赖 vendor 策略（重要）

- 所有第三方依赖已 `go mod vendor` 到仓库根目录 `vendor/`，**随仓库提交**
- Go ≥1.14 在存在 `vendor/modules.txt` 时自动使用 vendor 构建，生产/离线服务器 `go build ./...` 不需要访问 GitHub
- 修改依赖后必须重新同步：

```bash
go mod tidy && go mod vendor
```

- CI/服务器构建可用显式模式：`go build -mod=vendor ./...`

## 常用命令

```bash
make build    # 构建 cmd/xlens
make test     # 单元测试（无网络）
make lint     # golangci-lint v2（已装于 ~/go/bin；未装则回退 go vet）
make migrate  # go run ./cmd/xlens migrate
```

## 数据库 / 集成测试

- 集成测试需要 Postgres，通过环境变量开启：

```bash
export XLENS_TEST_DSN='postgres://xlens@127.0.0.1:5433/xlens_test?sslmode=disable'
make test
```

- 无该变量时集成测试自动 skip；M4 起新增的 Integration/E2E 测试（PG 持久队列真实路径）
  同样走该 DSN，旧 mem 单测不受影响
- 本地起库：安装 PostgreSQL 或使用下方便携方案（P2 落地内嵌 SQLite 后本节整体移除）

### 便携 Postgres（无 root 方案，当前本机使用）

系统包 `postgresql-18` 已装（`/usr/lib/postgresql/18/bin`），用户级数据目录即可：

```bash
export PATH="/usr/lib/postgresql/18/bin:$PATH"
initdb -D ~/pgdata -U xlens --auth=trust -E UTF8
pg_ctl -D ~/pgdata -l ~/pg.log -o "-p 5432 -k /tmp" start
createdb -h localhost -U xlens xlens
# 测试 DSN：postgres://xlens@localhost:5432/xlens?sslmode=disable
```

## 运行

```bash
cp xlens.example.yaml xlens.yaml   # 按需修改 DSN/token
./xlens serve                       # 启动（自动迁移 + 全运行时组装）
./xlens migrate                     # 仅迁移
```

- 本机 `xlens.yaml` 已指向本地 PG + 公共 DNS
  （`adapters.dnsx.resolvers: 223.5.5.5/119.29.29.29`，UDP 53 实测可用、返回真实 IP）
- REST 快验：`curl -H "Authorization: Bearer <token>" http://127.0.0.1:8080/api/v1/scans`
