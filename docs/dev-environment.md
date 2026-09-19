# XLens 开发环境与构建说明

## 工具链

- Go 1.27.1 安装于 `~/tools/go`，`~/.bashrc` 已追加 PATH
- GOPROXY 已设为 `https://goproxy.cn,direct`（国内直连可用）

## 依赖 vendor 策略（重要）

- 所有第三方依赖已 `go mod vendor` 到仓库根目录 `vendor/`，**随仓库提交**
- Go ≥1.14 在存在 `vendor/modules.txt` 时自动使用 vendor 构建，生产/离线服务器 `go build ./...` 不需要访问 GitHub
- 修改依赖后必须重新同步：

```bash
go mod tidy && go mod vendor
```

- CI/服务器构建可用显式模式：`go build -mod=vendor ./...`

## 外网代理（仅开发机需要时）

访问 GitHub 等境外资源时走宿主机 Clash（`172.19.96.1:7897`，http/socks5 均可）：

```bash
export http_proxy=http://172.19.96.1:7897
export https_proxy=http://172.19.96.1:7897
# 或 socks5://172.19.96.1:7897
```

注意：WSL 网关 IP 变化后需更新；Go 模块下载走 goproxy.cn，不需要代理。

## 常用命令

```bash
make build    # 构建 cmd/xlens
make test     # 单元+合同测试（无网络）
make lint     # golangci-lint v2.13.2（已装于 ~/go/bin；未装则回退 go vet）
make it       # 网络冒烟测试（XL_IT_NETWORK=1）
make migrate  # go run ./cmd/xlens migrate
```

## 数据库 / 集成测试

- 集成测试需要 Postgres，通过环境变量开启：

```bash
export XLENS_TEST_DSN='postgres://xlens:xlens@localhost:5432/xlens_test?sslmode=disable'
make test
```

- 无该变量时集成测试自动 skip
- 本地起库：`docker run -d --name xlens-pg -e POSTGRES_PASSWORD=xlens -e POSTGRES_USER=xlens -e POSTGRES_DB=xlens -p 5432:5432 postgres:16`

## 运行

```bash
cp xlens.example.yaml xlens.yaml   # 按需修改 DSN/token
./xlens serve                       # 启动（自动迁移）
./xlens migrate                     # 仅迁移
```
