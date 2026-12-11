# internal/dirs — 单二进制自包含的运行目录解析

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 负责路径解析、建目录、数据目录单实例锁和敏感权限只读检查；不读取配置内容，也不打开数据库/日志内容。

## Summary

本包把 `config / data / logs / cache` 解析成 `Layout`。XLens 是单二进制、可整体搬迁的工具：默认所有可变状态都在可执行文件所在目录的 `data/` 下，形成 `<root>/data/{config.yaml,fingerprints,cdn,dicts,nuclei,logs,cache}`；只有可执行目录不可写时才回退到平台标准位置（XDG / `%AppData%` / `~/Library`）。它不解析 YAML、不处理命令行 flag；`cmd/xlens` 的 `boot` 把 `--data-dir` 根目录传入 `explicitRoot`。本包不在扫描主链路上。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| dirs.go | `Layout`、`Resolve` 解析顺序、平台回退、`Ensure` 建目录 |
| lock.go / lock_unix.go / lock_windows.go | 数据目录 `.xlens.lock` 的跨平台非阻塞独占锁与释放 |
| permissions.go | 检查既有敏感文件是否宽于 0600；绝不自动 chmod |
| dirs_test.go | 显式根、便携标记、Linux XDG、可写性探测、锁互斥与权限只读检查测试 |

## 对外契约（Use this package）

| 入口 | 行为与语义 |
|---|---|
| `Resolve(explicitRoot string) (*Layout, error)` | 根为空：取可执行目录，`IsPortableRoot` 或可写则用它；否则 `platformLayout`。根非空：`filepath.Abs` 后 `LayoutUnder(abs, false)` |
| `LayoutUnder(root string, portable bool) *Layout` | 构造 `<root>/data/{config.yaml,logs,cache}`，不触碰文件系统 |
| `(*Layout).Ensure() error` | 对非空目录 `MkdirAll(..., 0o750)`，首个失败即返回 |
| `(*Layout).ConfigPath() string` | `filepath.Join(Config, "config.yaml")` |
| `ExecDir()` / `IsPortableRoot(dir)` | 可执行文件所在目录；目录下有 `data/config.yaml`（旧 `config/config.yaml`、`config.yaml`、`xlens.yaml` 兼容）即为便携根 |
| `AcquireInstanceLock(dir)` | 创建并以 OS flock/LockFileEx 非阻塞独占数据目录；冲突返回 `ErrInstanceLocked`，进程崩溃也不会留下 stale PID 锁 |
| `CheckPrivatePermissions(paths...)` | 返回宽于 0600 的既有普通文件；忽略缺失文件且不修改权限 |
| `ErrNoHome` | 导出的哨兵错误（见“已知限制”） |

`Layout.Root` 在显式根/可执行目录分支非空，平台回退分支为空；`Portable` 标记是否项目目录式布局；错误主要来自 `filepath.Abs` 与平台目录查询（`os.UserConfigDir`/`os.UserHomeDir`/`os.UserCacheDir`）。

## 状态与生命周期

`Resolve` 创建并立即删除写探测临时文件（`.xlens-write-probe-*`）；`Ensure` 创建目录。控制面额外持有 `InstanceLock` 直到后台任务和 DB 全部关闭；锁文件保留不影响 OS 锁释放。权限检查无长期状态。

## 不变量

1. 默认布局必须“跟着二进制走”：可执行目录可写时 `Resolve("")` 返回 `Portable=true` 且 `Root == exeDir`，改成用户主目录会破坏单文件可搬迁承诺。
2. `AppName="xlens"` 用于 Linux/XDG 平台目录，`AppNameMac="XLens"` 用于 Windows/macOS 平台目录，修改会让老安装找不到配置。
3. 所有子目录必须位于同一 `Root` 的 `data/` 下（`LayoutUnder`），`Ensure` 依赖这一点整体创建；`IsPortableRoot` 的标记是 `data/config.yaml`（兼容旧 `config/config.yaml`、`config.yaml`、`xlens.yaml`），删除任一判断会改变老部署解析结果。

## 依赖

- 出：标准库，Windows 锁使用 `golang.org/x/sys/windows`；入：`cmd/xlens`（`boot` 调用 `Resolve`/`Ensure`/`ConfigPath`，runtime/restore 持有实例锁）；红线：不依赖任何 internal 包，不接触 storage/config。

## 失败模式与日志

可执行目录不可写且平台目录取不到 → `Resolve` 返回错误，`cmd/xlens` 打印 `dirs error:` 与 `--data-dir` 提示并退出码 1；`Ensure` 失败同样致命。本包不写日志，写探测失败被静默视为不可写。

## 测试

- `dirs_test.go`：`TestExplicitRootLayout`、`TestIsPortableRoot`、`TestPortableLayoutUnderMarker`、`TestPlatformLayoutLinuxXDG`、`TestResolveDefaultsToExecutableDir`、`TestDirWritable`、`TestConfigPath`；本地文件系统操作，无网络。

## 已知限制与技术债

- `ErrNoHome` 已导出但没有任何返回路径使用：`platformLayout` 返回原始 `os` 错误，`xdg` 取 home 失败时回退 `os.TempDir()/xlens`；注释与现状不符（现状 + 疑似问题，未改代码）。
- 写探测只验证能创建临时文件，不校验可执行位、磁盘配额或后续写入权限。

## 延伸阅读

- [cmd/xlens/README.md](../../cmd/xlens/README.md)：`boot` 的目录与配置定位顺序；[internal/config/README.md](../config/README.md)：数据库等配置键与默认值。
- [docs/module-map.md](../../docs/module-map.md)：基础设施分层。
