# internal/webui — 嵌入式 Vue 控制台与同源 SPA 服务

> 分层与依赖红线见 [docs/module-map.md](../../docs/module-map.md)；仓库总览见 [README.md](../../README.md)。
> 本包只服务静态资源，不 import 任何业务包，也不提供 API。

## Summary

本包用 `//go:embed all:dist` 把构建好的 Vue 控制台打进二进制，并在 gin 引擎上提供同源服务：命中真实文件时
按文件返回，未命中时回退到 `index.html`，使前端路由与后端 `/api/v1`、`/mcp` 共享同一个端口。它提供
`Placeholder` 判断是否内嵌了真实前端、`ServeIndex` 为与协议端点同路径的 HTML 导航返回 SPA 壳，以及
`Mount` 注册 `NoRoute`。本包**不负责**前端构建、鉴权、API 实现或 MCP 协议；构建由 `make release-web`
完成，鉴权与协议由 api/mcp 与 `cmd/xlens` 负责。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| webui.go | `distFS` 嵌入、`Placeholder`、`ServeIndex`、`Mount` 的静态文件与 SPA 回退逻辑 |
| dist/ | 前端构建产物（`index.html`、`assets/`、`favicon.svg`、`.placeholder`），由发布流水线覆盖 |

## 对外契约（Use this package）

- `Placeholder() bool`：读取内嵌的 `dist/index.html`；文件不存在或内容包含 `not-built` 时返回 true。
  `cmd/xlens` 用它决定是否记录“web console not embedded”提示。
- `ServeIndex(c *gin.Context)`：直接返回内嵌 `index.html`（`Cache-Control: no-cache`）；嵌入缺失时返回
  501 纯文本 `frontend not embedded; run make release`。供 `cmd/xlens` 在 `/mcp` 等路径上区分浏览器导航。
- `Mount(r *gin.Engine)`：注册唯一的 `NoRoute`。处理顺序为：
  1. 路径以 `/api/`、`/mcp`、`/health` 开头 → JSON `{"error":"not found"}` 404，保留后端错误形状；
  2. `dist` 中存在同名普通文件 → 交给 `http.FileServer`；`/assets/` 前缀加一年 immutable 缓存；
  3. 其余路径 → 返回 `index.html`，支持前端路由（SPA 回退）；
  4. 若 `index.html` 不存在 → 501 文本提示。

## 状态与生命周期

运行期状态只有编译期嵌入的只读 `embed.FS` 与 `Mount` 内建立的 `fs.Sub`/`FileServer`；没有文件监听、缓存
写入或后台 goroutine。`Mount` 在进程启动时调用一次，生命周期与 HTTP server 相同。磁盘上的 `dist` 在
`make release-web` 时被 `rm -rf` 后整体替换，运行中的二进制不会热更新。

## 不变量

1. `dist` 是构建产物，不应手改；唯一的仓库维护文件是 `.placeholder`（内容 `not-built`）。
2. SPA 回退不得吞掉 `/api/`、`/mcp`、`/health`，否则后端 404 会变成 HTML 200。
3. 同源部署要求前端构建时 `VITE_SERVICE_BASE_URL` 为空（Makefile 的 `release-web` 已如此设置）。
4. `/assets/` 下的文件名带内容哈希，才允许 immutable 缓存；新增非哈希资源不得放在该前缀下。

## 依赖

- 出：仅标准库 `embed`、`io/fs`、`net/http`、`path`、`strings` 与 `github.com/gin-gonic/gin`。
- 入：`cmd/xlens` 调用 `Placeholder`、`Mount`、`ServeIndex`。
- 红线：本包不 import internal 业务包；未发现违例。

## 失败模式与日志

- 未内嵌前端（只有 `.placeholder`、没有 `index.html`）时：`Mount` 的 SPA 回退返回 501 纯文本，
  `ServeIndex` 同样返回 501；`cmd/xlens` 启动时记录一条 `web console not embedded` 日志。
- 请求 `/api/...` 的未知路径得到 JSON 404，而不是前端页面。
- 本包自身不写日志；排查看 `cmd/xlens` 的启动日志与 HTTP 访问日志。

## 测试

- 无直接测试。建议补 `httptest` 覆盖：静态文件命中、`/assets/` 缓存头、SPA 回退、`/api/` 404、
  缺失 `index.html` 时的 501。

## 已知限制与技术债

- `Placeholder()` 只看 `index.html` 是否存在/是否含 `not-built`，并不读取 `.placeholder`；Makefile 中
  `build` 目标的注释称“backend-only 会服务 placeholder 页”，但该目标不会生成占位 `index.html`，
  只是保留仓库里已有的 `dist`。现状与注释不完全一致。
- 仓库当前 `dist/` 已包含真实构建产物与 `.placeholder`，因此 `Placeholder()` 返回 false；这依赖发布
  流水线刷新产物，容易与源码版本漂移。
- `dist/` 中随构建拷贝了 `mockServiceWorker.js`（MSW 仅在 `VITE_ENABLE_MOCK=Y` 时启用），生产包体里是
  无用文件。

## 延伸阅读

- [internal/api](../api/README.md)：`/api/v1` 路由与鉴权。
- [internal/mcp](../mcp/README.md)：与 SPA 共享路径的 MCP 端点。
- [Makefile](../../Makefile)：`build`/`release`/`release-web` 目标。
