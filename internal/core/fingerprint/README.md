# internal/core/fingerprint — 用户可维护的指纹规则库

> 分层与依赖红线见 [docs/module-map.md](../../../docs/module-map.md)；仓库总览见 [README.md](../../../README.md)。
> 本包零 PD 依赖：规则校验与匹配都是纯函数，不做 HTTP 请求，也不访问存储。

## Summary

`fingerprint` 定义面向 `http_probe` 响应属性的指纹规则（ARL-Next 指纹管理对齐）：`Rule` 描述
“在哪个字段（body/title/server/headers/url/cert）用什么模式匹配”，`Validate` 做入库前归一化，
`Match` 对一组属性返回命中的规则名。命中结果在 reducer 中变成 `technology` 类型资产。

它明确不负责：规则的持久化（`internal/storage.FingerprintRepo`）、CRUD/导入/快照刷新
（`internal/service.FingerprintService`）、以及 HTTP 探测本身。主链路位置：
`cmd/xlens/main.go` 把 `FingerprintService.Match` 注入 `reduce.SetTechnologyMatcher`。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| `fingerprint.go` | 字段常量 `Field*`、`Rule`、`Validate`、`Match`、内部 `attrText`。 |
| `fingerprint_test.go` | 子串/正则匹配、字段选择与空输入行为。 |

## 对外契约（Use this package）

### 字段常量

`FieldBody = "body"`、`FieldTitle = "title"`、`FieldServer = "server"`、`FieldHeaders = "headers"`、
`FieldURL = "url"`、`FieldCert = "cert"`。这些键必须与 `http_probe` 结果 attrs 的键一致。

### 规则校验：`(*Rule).Validate() error`

原地去空白 `Name`/`Pattern`，二者为空即报错；`Field` 不在上述集合时**静默回退为 `FieldBody`**（不报错）；
`Regex=true` 时用 `regexp.Compile` 预校验，非法正则返回 error。校验不检查 ID（由存储层分配）。

### 匹配：`Match(rules []Rule, attrs map[string]any) []string`

`rules` 或 `attrs` 为空时返回 `nil`（不是空切片）。对每条规则取 `attrs[rule.Field]` 的文本：
`string` 直接使用，`fmt.Stringer` 调 `String()`，`map[string]string` 序列化为 `k: v\n`，其他类型用
`fmt.Sprintf("%v")`。文本为空则跳过该规则；`Regex` 规则在**每次调用时**重新编译正则，编译失败则静默跳过；
否则做大小写不敏感子串匹配。返回的切片保留规则顺序，可能包含重名（不额外去重）。

## 状态与生命周期

本包无状态。规则快照由 `internal/service.FingerprintService` 用 `sync.RWMutex` 持有，
CRUD/`Import` 后调用 `Reload` 整体替换；`Match` 只读快照，因此可并发调用。

## 不变量

1. **入库前必须 `Validate`**：目前 `FingerprintRepo.Create/Update` 会调用；service 层未重复校验，
   不能绕过 storage 直接写库。
2. **未知 Field 回退 body 而非报错**：新增字段时必须在 `Validate` 的 switch 与 `attrText` 的取值路径同时支持，
   否则规则会悄悄匹配到 body。
3. **正则必须是合法表达式**：`Regex=true` 且编译失败的规则不允许入库。
4. **匹配大小写不敏感**：子串路径对 haystack 与 pattern 都做 `strings.ToLower`；正则路径由模式自身决定。
5. **空输入返回 nil**：调用方可用 `len(hits)==0` 判断，不要依赖非 nil 切片。

## 依赖

- 出：标准库 `fmt`、`regexp`、`strings`、`time`。
- 入：`internal/api/rules.go`、`internal/service/fingerprint.go`、`internal/storage/fingerprint_repo.go`；
  运行时经 `service.FingerprintService.Match` → `reduce.SetTechnologyMatcher` 进入 reducer。
- 红线：不得 import ProjectDiscovery；不得直接依赖 storage/service。

## 失败模式与日志

- 非法规则 → `Validate` 返回 error，API 层转为 400。
- 正则编译失败（历史坏数据）→ `Match` 静默跳过该规则，无日志；排查需检查 `fingerprint_rule` 表与 service 快照。
- 属性缺失 → 该字段文本为空，规则跳过，不视为错误。

## 测试

- `fingerprint_test.go`：覆盖子串命中、正则命中、字段不匹配、未知字段回退、空输入返回 nil。
  纯内存，无网络依赖。

## 已知限制与技术债

- 正则规则在每次 `Match` 时重新编译，规则多时是明显开销；建议在快照构建时预编译。
- `Validate` 对未知 `Field` 静默回退，容易掩盖录入错误；可考虑改为报错或告警。
- `Import` 以 `Name|Pattern` 去重，改名会重复导入；属 service 层策略，本包不参与。

## 延伸阅读

- [internal/core 层总览](../README.md)
- [cdn 规则库](../cdn/README.md)
- [internal/scanner/reduce](../../scanner/reduce/README.md)
- [模块地图](../../../docs/module-map.md)
