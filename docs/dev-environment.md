# XLens 开发环境与构建说明

## 工具链

- Go 1.27.1 安装于 `~/tools/go`，`~/.bashrc` 已追加 PATH
- GOPROXY 已设为 `https://goproxy.cn,direct`；npm registry 走 npmmirror 镜像，均可直连
- GitHub：API/网页可直连；但 `git fetch/push` 到 github.com 直连会挂起，需走 Clash 代理：
  `git -c http.proxy=http://172.19.96.1:7897 -c https.proxy=http://172.19.96.1:7897 <push|fetch> origin`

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

- 存储为内嵌 SQLite（ADR 0007），测试自动用临时文件库，**无任何外部依赖、无门控**
- 旧行为（`XLENS_TEST_DSN` 门控的 PG 集成测试）已随 PG 实现移除

## 运行

```bash
cp xlens.example.yaml xlens.yaml   # 按需修改 database.path/token
./xlens web                         # 启动（自动迁移 + 全运行时组装；serve 为别名）
./xlens migrate                     # 仅迁移
```

- 首启无账号时，浏览器打开控制台注册即成为 system_admin（P5；登录页自动进入初始化向导）
- 本机 `xlens.yaml` 已配置公共 DNS
  （`adapters.dnsx.resolvers: 223.5.5.5/119.29.29.29`，UDP 53 实测可用、返回真实 IP）
- REST 快验：`curl -H "Authorization: Bearer <token>" http://127.0.0.1:8080/api/v1/scans`
