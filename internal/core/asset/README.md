# internal/core/asset — 资产、发现与关系图的领域模型

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包零 PD 依赖、零 `internal/*` 依赖：只做数据模型与纯函数，不 import storage、不发起网络请求、不做权限判定。

## Summary

`asset` 是 XLens 资产领域的唯一模型来源：定义 16 种资产类型（`Type`）与 13 种关系（`Relation`），
提供各类型的规范化（`Normalize` 及一组 `Normalize*` 函数）、稳定 ID 生成（`ID`/`EdgeID`）、
作用域判定（`Scope`）、secret 展示掩码（`MaskedAsset`/`MaskedAssets`）、图摄入（`Graph.Ingest`）
以及持久化/查询契约（`Store`、`ProjectStore`、`QueryStore`、`AssetQuery`）。

它明确不负责：SQLite 读写（见 `internal/storage`）、扫描执行（见 `internal/scanner/*`）、
PD 适配（见 `internal/adapter/*`）、以及“谁可以看到 secret”的角色判断（由 `internal/api`/`internal/service`
决定是否调用掩码函数）。

在执行主链路中，`internal/scanner/reduce` 把能力输出转成 `asset.Finding`，`internal/scanner/merger`
做规范化、范围/出站策略校验后调用 `Graph.Ingest`，写入 `asset` 与 `edge` 表，并另外追加 observation。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| `asset.go` | `Asset`、`Project`、`Ref`、`Edge` 四个可序列化结构及 JSON tag。 |
| `type.go` | `Type`/`Relation` 常量与 `Valid()` 校验。 |
| `finding.go` | reducer 的输出载体 `Finding`/`FindingRelation`（无 JSON tag）。 |
| `graph.go` | `Graph` 与 `Ingest`：upsert 资产、自动 upsert 关系目标、写边（支持 `Reversed`）。 |
| `hash.go` | `ID`（project+type+value）与 `EdgeID`（project+src+dst+relation）的 SHA-256 十六进制。 |
| `mask.go` | `MaskSecretValue`、`MaskedAsset`、`MaskedAssets`：viewer 视角的 secret 脱敏。 |
| `normalize.go` | `Normalize` 及 `NormalizeFQDN/IP/CIDR/Port/Service/URL/Origin/ASN`、`ExtractIP`、哨兵 `ErrInvalidValue`。 |
| `scope.go` | `Scope`/`NewScope` 与 `AllowsDomain`/`AllowsIP`/`Allows`。 |
| `store.go` | `Store`、`ProjectStore`、`QueryStore` 接口，`AssetQuery`，属性过滤白名单 `AttrFilterAllowed`。 |

## 对外契约（Use this package）

### 规范化：`Normalize(typ Type, raw string) (string, error)`

所有进入图的值必须先经过它；返回的规范形式就是 `Asset.Value`，也是 ID 的输入。失败统一
`errors.Is(err, ErrInvalidValue)`（`normalize.go` 的 `ErrInvalidValue`）。各类型规则：

| Type | 规范形式 |
|---|---|
| `domain` / `subdomain` | 小写、IDNA ASCII、去尾点；必须是 FQDN，不接受 IP 字面量与纯数字 TLD。 |
| `ip` | `netip` 解析并 `Unmap()`（v4-mapped v6 折叠为 v4）。 |
| `cidr` | `Masked()` 后的前缀。 |
| `port` | `ip/port/proto`，proto 仅 `tcp`/`udp`，缺省 tcp。 |
| `service` | `ip/port/protocol`，protocol 为小写标识符（http/https/ssh/mysql…，≤16 字符）。 |
| `url` | 绝对 URL；host 做 IDNA/IP 规范化；空 path 补 `/`；http:80、https:443 省略端口。 |
| `technology` / `cdn` / `waf` | 小写、去空白，非空即可。 |
| `certificate` | 64 位小写十六进制（SHA-256）。 |
| `asn` | `AS<十进制>`（输入可带 `AS` 前缀，数值必须 >0）。 |
| `vulnerability` | `template@target`，两段均小写且非空。 |
| `endpoint` | `METHOD URL`（方法大写，URL 走 `NormalizeURL`）。 |
| `webapp` | 仅 origin（`scheme://host[:port]`，无 path/query/fragment；无 scheme 默认 http）。 |
| `secret` | 去空白，长度 1..512 字节，不做格式判断。 |

### 图摄入：`(*Graph).Ingest(ctx, projectID, scanID string, f Finding) (*Asset, error)`

`NewGraph(store Store, log *slog.Logger)` 中 `log` 为 nil 时回退 `slog.Default()`。`Ingest` 先规范化
`f.Value`，失败直接返回错误且不写入任何数据；随后 upsert 主体资产，再逐个处理 `f.Relations`：
目标值规范化失败只记 `Warn` 并跳过该条关系；目标资产不存在时以最小字段（仅 ID/ProjectID/Type/Value/
SourceScanID/时间）自动创建；`FindingRelation.Reversed=true` 时交换边的 src/dst 并重算 `EdgeID`。
`UpsertAsset` 与 `UpsertEdge` 的错误都会向上返回/记录，因此调用方（merger）必须处理。

### ID：`ID(projectID string, typ Type, value string) string` / `EdgeID(...)`

对 `projectID\0type\0value`（边为 `projectID\0srcID\0dstID\0relation`）做 SHA-256，返回 64 位小写十六进制。
同项目、同类型、同规范值必然得到相同 ID；跨项目不会冲突。

### 作用域：`(*Scope).Allows(typ Type, value string) bool`

`NewScope(domains, cidrs []string)` 会规范化输入，任一非法值返回错误。域名按后缀匹配
（`v == d` 或 `v` 以 `"."+d` 结尾），IP 用 CIDR 包含判断；`url`/`endpoint` 取 host 后分派。
注意：未列入 switch 的类型（`technology`、`certificate`、`asn`、`cdn`、`waf`、`vulnerability`、
`webapp`、`secret`）一律返回 `true`，即作用域只管“可定位的主机/IP 面”。

### 脱敏：`MaskedAsset(*Asset) *Asset` / `MaskedAssets([]*Asset) []*Asset`

仅对 `TypeSecret` 生效：值按 rune 处理，少于 8 个 rune 返回 `******`，否则保留前 4 与后 2 个 rune，
中间填充 `secretMaskFill`；`attrs["context"]` 被删除（上下文里内嵌原始 secret）。返回副本，绝不修改入参；
非 secret 资产原样返回（可能返回同一指针）。`MaskedAssets` 总是返回新切片，但元素可能仍是共享指针。

### 持久化与查询契约

`Store` 只有 `UpsertAsset`/`UpsertEdge`，是 `Graph` 的最小依赖。`ProjectStore` 与 `QueryStore` 由
`internal/storage`（SQLite）与 `internal/storage/mem` 实现。`AssetQuery` 的 `Limit`/`Offset` 是
`json:"-"`，不参与请求 JSON；`Attrs` 的键必须先过 `AttrFilterAllowed`（白名单见 `attrFilterKeys`，
覆盖 title/server/cve/kind/from 等 ARL 风格字段），避免把用户输入拼进 SQLite JSON path。

## 状态与生命周期

本包无包级可变状态。`Graph` 只持有 `Store` 与 `*slog.Logger`，可被并发复用；`Scope` 构造后只读；
`Asset`/`Edge`/`Project` 是值语义结构。所有时间由调用方（Graph 用 `time.Now()`）填充，本包不维护时钟。

## 不变量

1. **值必须先规范化**：`Asset.Value` 与 `Edge` 的端点 ID 都基于 `Normalize` 的输出。绕过 `Normalize`
   直接用原始值会破坏 `asset(project_id, type, value)` 唯一索引之外的“同一资产同一行”语义。
2. **摄入路径只 upsert**：`asset`/`edge` 表在 `UpsertAsset`/`UpsertEdge` 中只做插入或合并
   （attrs 右覆盖、tags 并集、`first_seen` 保留、`last_seen` 刷新）。现状补充：`QueryStore.DeleteAssets`
   与项目删除级联会物理删除，因此“图只追加不删”只在扫描摄入路径成立，显式治理删除是例外。
3. **关系目标可隐式创建**：`Ingest` 会为目标建最小资产行；因此任何关系都可能新增节点，调用方不能假设
   `asset` 表只含“被观察到的实体”。目标规范化失败会静默丢边（只记日志）。
4. **掩码规则固定**：`<8` rune 全掩码，否则前 4/后 2，且必须删除 `context`。改变规则会让 viewer
   看到 secret 片段，属于安全问题。
5. **作用域默认放行不可定位类型**：新增 `Type` 时若忘记在 `Scope.Allows` 中处理，它会被默认放行；
   新增可定位类型（域/IP/URL）必须补 switch 分支。
6. **类型与关系必须自洽**：`Type.Valid()`/`Relation.Valid()` 的集合必须与常量列表保持同步；
   storage 以字符串存储，未知值不会在 DB 层被拒绝。
7. **Project.Group 不是列**：`Project.Group` 由 `Config["group"]` 派生（见 `internal/storage/project_repo.go`），
   JSON 里的 `group` 字段只是读模型；写入必须走 config。

## 依赖

- 出：仅第三方 `golang.org/x/net/idna`。本包不 import 任何 `internal/...` 包。
- 入：几乎全部业务层。`internal/scanner/{reduce,merger,exec,model,target,pipeline}` 使用模型/规范化；
  `internal/service/*` 用于查询、报告、情报、策略；`internal/api/*` 用于 REST 编解码与掩码；
  `internal/storage/*` 与 `internal/storage/mem` 实现 `Store`/`ProjectStore`/`QueryStore`。
- 红线：`.golangci.yml` 的 `core-no-projectdiscovery` 禁止 `internal/core/**` import
  `github.com/projectdiscovery`；本包另遵守“core 不依赖 storage/adapter”的约定。

## 失败模式与日志

- 非法资产值 → `Normalize` 返回 `ErrInvalidValue`，`Ingest` 整体失败，merger 会记录并跳过该 finding。
- 非法关系目标 → `Graph.ingestRelation` 记 `Warn`（键：`relation`、`type`、`value`、`err`）后跳过，
  主体资产仍会写入。
- 写库失败 → `UpsertAsset` 返回错误；目标资产/边的失败只记 `Warn`（键 `asset_id`/`edge_id`、`err`），
  不中断其余关系。排查以 merger 的 scan event 与这些 `Warn` 为准。

## 测试

- `normalize_test.go`：各类型规范化与拒绝路径，纯函数。
- `scope_test.go`：域名后缀、CIDR、URL/endpoint 分派与非法输入。
- `mask_test.go`：短/长 secret、attrs 清理、输入不被修改。
- `graph_test.go`：使用 `internal/storage/mem` 验证资产/边 upsert、关系目标自动创建、`Reversed`。
  不依赖真实网络。

## 已知限制与技术债

- “图只追加不删”与 `DeleteAssets`/项目级联删除并存，口径需要在文档或治理功能中明确（现状见不变量 2）。
- `Scope.Allows` 对未知/不可定位类型默认 `true`，新增类型时容易漏判。
- `AssetQuery.Attrs` 的过滤键是硬编码白名单，新增属性字段需要同步改 `attrFilterKeys`。
- `Finding`/`FindingRelation`/`Ref` 无 JSON tag，不能直接作为 API 响应；对外请用 `Asset`/`Edge`。

## 延伸阅读

- [internal/core 层总览](../README.md)
- [internal/capability 能力契约](../../capability/README.md)
- [internal/scanner/merger 唯一入库路径](../../scanner/merger/README.md)
- [模块地图](../../../docs/module-map.md)
