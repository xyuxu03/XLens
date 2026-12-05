# XLens benchmark

开发用基准工具：对同一批授权目标跑扫描，输出覆盖率 / 首次结果时间 / 总耗时 / 失败率，用于与 ARL-Next 做同环境对比。

> 只扫描你有授权的目标。仓库内默认目标 `testinvicti.com` 是用于扫描器测试的公开靶站；上线前请替换为你自己的授权目标清单。

## 前置

1. 启动 XLens：

   ```bash
   ./xlens --port 8080
   # 或：go run ./cmd/xlens --port 8080
   ```

2. 若开启了认证，准备 Bearer token：

   ```bash
   go run ./cmd/xlens-bench -token '<token>'
   # 无鉴权时可直接 make bench
   ```

## 运行

```bash
make bench
```

等价于：

```bash
go run ./cmd/xlens-bench \
  --base-url http://127.0.0.1:8080 \
  --targets bench/targets.txt \
  --strategy web \
  --preset normal \
  --out bench/report.md
```

输出：

- `bench/report.md`：人读对比表
- `bench/report.json`：机器读指标（供后续同环境对比）

## 常用参数

| 参数 | 默认 | 说明 |
|---|---|---|
| `--base-url` | `http://127.0.0.1:8080` | XLens REST 地址 |
| `--targets` | `bench/targets.txt` | 目标文件，一行一个 |
| `--strategy` | `web` | `subdomain / web / network / full / tls` |
| `--preset` | `normal` | `stealth / normal / aggressive / custom` |
| `--timeout` | `60m` | 单目标等待超时 |
| `--poll` | `10s` | 轮询间隔 |
| `--project-id` | 空 | 复用已有项目；空则自动创建 |
| `--out` | `bench/report.md` | `.md` 或 `.json` |
| `--baseline` | 空 | 传入上一次 `report.json`，输出总量 delta |
| `--dry-run` | false | 只解析目标，不创建扫描 |

## 与 ARL-Next 对比

1. 在**同一台机器、同一网络、同一时间窗**分别跑 XLens 和 ARL-Next。
2. 记录相同指标：解析域名、存活 Web、端口、服务、TLS、URL、endpoint、secret、漏洞、失败任务、终态率、首结果时间、总耗时、峰值内存。
3. 用 `bench/report.json` 作为 XLens 侧基线；ARL 侧按其导出结果手工填表。
4. 下一轮运行加 `--baseline bench/report.json`，报告会输出 `Baseline delta` 表。
5. 只补基准证明缺口的部分，不凭感觉加功能。

## 注意

- `xlens-bench` 是开发命令，不进入 `make release` 的单二进制。
- 默认串行执行，避免多个目标互相抢资源导致指标失真。
- 扫描速率由 `--preset` 控制；对生产目标请使用 `stealth` 或显式限速。
