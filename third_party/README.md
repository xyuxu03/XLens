# third_party — 编译期第三方依赖补丁/替身

本目录只放必须通过根 `go.mod` 的 `replace` 接入的 Go 模块替身或本地补丁，
不放随包数据、模板、配置或普通 Go 业务代码；后者分别由 `resources/` 与
`internal/` 管理。

## 当前内容

- `mssqlsingleton/`：`denisenkom/go-mssqldb` 的空包替身。`brutus` 与
  `nuclei` 各自携带一个 mssql 驱动，此 shim 保证 `database/sql` 只注册一次，
  避免重复注册在进程启动时 panic。根 `go.mod` 的 `replace` 指向这里。

普通 Go 依赖由 `go.mod` / `go.sum` 管理，不需要 vendor 进本目录。
