# internal/dirs — 单二进制自包含的运行目录解析

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 只做路径解析与建目录，不读取配置内容，也不打开数据库/日志文件。

## Summary

本包把 `config / data / logs / cache` 解析成 `Layout`。XLens 是单二进制、可整体搬迁的工具：默认四个目录都在可执行文件所在目录下，形成 `<root>/{config,data,logs,cache}`；只有可执行目录不可写时才回退到平台标准位置（XDG / `%AppData%` / `~/Library`）。它不解析 YAML、不处理命令行 flag；`cmd/xlens` 的 `boot` 汇总 flag、环境变量与配置里的 `data_dir` 后传入 `explicitRoot`。本包不在扫描主链路上。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| dirs.go | `Layout`、`Resolve` 解析顺序、平台回退、`Ensure` 建目录 |
| dirs_test.go | 显式根、便携标记、Linux XDG、可写性探测与 `ConfigPath` 测试 |

## 对外契约（Use this package）

| 入口 | 行为与语义 |
|---|---|
| `Resolve(explicitRoot string) (*Layout, error)` | 根为空：取可执行目录，`IsPortableRoot` 或可写则用它；否则 `platformLayout`。根非空：`filepath.Abs` 后 `LayoutUnder(abs, false)` |
| `LayoutUnder(root string, portable bool) *Layout` | 构造 `<root>/{config,data,logs,cache}`，不触碰文件系统 |
| `(*Layout).Ensure() error` | 对非空目录 `MkdirAll(..., 0o750)`，首个失败即返回 |
| `(*Layout).ConfigPath() string` | `filepath.Join(Config, "xlens.yaml")` |
| `ExecDir()` / `IsPortableRoot(dir)` | 可执行文件所在目录；目录下有 `config/` 或 `xlens.yaml` 即为便携根 |
| `ErrNoHome` | 导出的哨兵错误（见“已知限制”） |

`Layout.Root` 在显式根/可执行目录分支非空，平台回退分支为空；`Portable` 标记是否项目目录式布局；错误主要来自 `filepath.Abs` 与平台目录查询（`os.UserConfigDir`/`os.UserHomeDir`/`os.UserCacheDir`）。

## 状态与生命周期

无长期状态。`Resolve` 创建并立即删除写探测临时文件（`.xlens-write-probe-*`）；`Ensure` 是唯一持久化目录的入口，由 `cmd/xlens` 在加载配置后调用。

## 不变量

1. 默认布局必须“跟着二进制走”：可执行目录可写时 `Resolve("")` 返回 `Portable=true` 且 `Root == exeDir`，改成用户主目录会破坏单文件可搬迁承诺。
2. `AppName="xlens"` 用于 Linux/XDG 与 `xlens.yaml`，`AppNameMac="XLens"` 用于 Windows/macOS 平台目录，修改会让老安装找不到配置。
3. 四个子目录必须直接位于同一 `Root` 下（`LayoutUnder`），`Ensure` 依赖这一点整体创建；`IsPortableRoot` 的标记是 `config/` 或 `xlens.yaml`，删除任一判断会改变老部署解析结果。

## 依赖

- 出：仅标准库；入：`cmd/xlens`（`boot` 调用 `Resolve`/`Ensure`/`ConfigPath`）；红线：不依赖任何 internal 包，不接触 storage/config。

## 失败模式与日志

可执行目录不可写且平台目录取不到 → `Resolve` 返回错误，`cmd/xlens` 打印 `dirs error:` 与 `--data-dir` 提示并退出码 1；`Ensure` 失败同样致命。本包不写日志，写探测失败被静默视为不可写。

## 测试

- `dirs_test.go`：`TestExplicitRootLayout`、`TestIsPortableRoot`、`TestPortableLayoutUnderMarker`、`TestPlatformLayoutLinuxXDG`、`TestResolveDefaultsToExecutableDir`、`TestDirWritable`、`TestConfigPath`；本地文件系统操作，无网络。

## 已知限制与技术债

- `ErrNoHome` 已导出但没有任何返回路径使用：`platformLayout` 返回原始 `os` 错误，`xdg` 取 home 失败时回退 `os.TempDir()/xlens`；注释与现状不符（现状 + 疑似问题，未改代码）。
- 包注释写 `XLEN_DATA_DIR`，而配置环境变量统一用 `XLENS_` 前缀；两者不一致，疑似历史遗留。写探测只验证能创建临时文件，不校验可执行位、磁盘配额或后续写入权限。

## 延伸阅读

- [cmd/xlens/README.md](../../cmd/xlens/README.md)：`boot` 的目录与配置定位顺序；[internal/config/README.md](../config/README.md)：`data_dir` 配置键与默认值。
- [docs/module-map.md](../../docs/module-map.md)：基础设施分层。
