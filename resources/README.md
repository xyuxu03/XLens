# resources — 随包交付的源资产

这里存放**需要随发布包交付、但不在 Go 源码中生成**的仓库原件。它们不会被
`go:embed` 打进二进制，也不是运行时目录：运行时状态与用户修改都在
`<root>/data/` 下（该目录不提交到 Git）。

发布时由 `Makefile` 的装配目标把这里的源资产复制到发布包的 `data/`：

```text
resources/config.example.yaml  ──>  data/config.example.yaml
resources/rules/fingerprints/  ──>  data/fingerprints/
resources/rules/cdn/           ──>  data/cdn/
resources/rules/dicts/         ──>  data/dicts/
resources/rules/nuclei/        ──>  data/nuclei/
```

运行时程序固定读取 `<data>/config.yaml`；首次启动若不存在，会在 `data/` 下
生成注释模板。操作员直接编辑运行时 `data/` 下的内容，不要修改本目录来改
一台已部署实例。

## 目录

| 路径 | 内容 |
|---|---|
| `config.example.yaml` | 配置模板（数据库、监听、适配器等） |
| `rules/` | 规则与词表资源，见 [rules/README.md](rules/README.md) |

## 与运行时目录的区别

- `resources/`：仓库源码资产，版本管理，面向开发与打包。
- `data/`：部署后的运行目录，含 `config.yaml`、规则副本、缓存、日志、
  锁文件和业务运行产物，不提交。
- `internal/`：Go 代码；只保留因 `go:embed` 必须内嵌的数据库初始化
  `internal/storage/schema.sql` 与前端 `internal/webui/dist`。
