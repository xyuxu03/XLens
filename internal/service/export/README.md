# internal/service/export — 通用资产查询结果导出（同步、流式、有界）

> 纯 Go、CGO_ENABLED=0 可静态构建；一次请求一次响应：**无异步任务表、无第二队列、无临时落盘文件**。
> 资产只经 `Source` 接口（生产实现即现有 `intel.QueryService`）分页拉取，绝不绕过 service 直接访问 storage。

## Summary

把"当前资产查询"导出为 CSV / JSON / XLSX：

```
GET /api/v1/assets/export?project_id=…&scan_id=…&type=url,webapp&attr_title=…&status_code=200
                          &tag=&search=&source=&severity=&include_suppressed=1
                          &format=csv|json|xlsx&fields=id,type,value&attr_fields=severity,status_code
                          &limit=10000[&include_secrets=true]
```

传输层职责在 `internal/api/export.go`（参数解析、project/scan 公共序号解析、include_secrets 权限门、
审计、HTTP 头与流式写）；本包持有导出侧校验（format/fields/attr 白名单/limit）与三个 writer。

## 有界性（hard caps）

| 维度 | 默认 | 硬上限 |
|---|---|---|
| 行数 limit | 10 000 | 50 000（越界 422） |
| 单页拉取 | 1 000 | 与 storage 分页一致 |
| 单元格 | — | 32 000 字节 + `…[truncated]` |
| XLSX 行数 | — | 20 000（workbook 序列化驻内存，预算更紧） |

- 任何时刻内存里只有约一页资产 + 输出缓冲；CSV/JSON 是逐页流式（bufio + chunked）。
- XLSX 用 excelize `StreamWriter` 逐页喂行、每页 `Flush()`；整本序列化成功前不写响应头，
  所以 XLSX 的错误几乎全部发生在任何字节上线之前（干净的状态码）。
- `ctx` 取消在页间被尊重；中途失败（store 错误/写失败）返回 `ErrStreamAborted`，正文保持截断
  语义：**不写收尾括号、不写 footer**，不伪装完整成功，调用方记 error 日志与 aborted 审计。

## 字段与脱敏策略（deny by default）

- 基础字段白名单：`id, project_id, type, value, source, tags, first_seen, last_seen`
  （`fields` 参数选列、定序；未知值 422）。
- 属性列白名单 `attr_fields`：沿用 `/assets` 过滤器的公开 attr 白名单
  （标题/服务商/指纹/证书主体等 25 键）+ `severity, status_code, scheme, port, content_type,
  redirect_to, auth_required`。**request/response/body/context/headers 从不在白名单内** ——
  原始扫描材料不可导出。
- Secret 资产默认走 `asset.MaskedAssets`（与 viewer 读接口同一脱敏语义），无论 admin/viewer；
  仅 system_admin 显式 `include_secrets=true` 才保留原文（API 层强制 + 高风险审计
  `assets_exported_plaintext_secrets`，审计记录 format/fields/attr_fields/limit/rows/project/
  scan/secrets/state，绝不记录任何导出内容）。
- CSV：标准 `encoding/csv` + UTF-8 BOM（与现有 ICP 导出一致）；防 Excel 公式注入
  （首有效字符 `= + - @` 前置 `'`，含空格/控制字符掩护的变体）。
- JSON：流式数组，字段名稳定，空结果精确 `[]`；数字/布尔保留原生类型。
- XLSX：公式注入与 CSV 同策略；单元格长度 ≤32 000。

## 文件清单

| 文件 | 职责一句 |
|---|---|
| export.go | 契约：`Format/Options/Source/Stats`、白名单与 limit 校验（`ParseFormat/ParseFields/ParseAttrFields/ValidateLimit`）、`NeutralizeCell`、`Preflight`（首字节前发现 store 错误） |
| writers.go | 分页 `walk`（页内脱敏、预算、ctx、`ErrStreamAborted`）+ CSV/JSON writer |
| xlsx.go | excelize `StreamWriter` writer 与 `Write` 分发 |
| export_test.go | CSV 注入/BOM/多页/上限、JSON 空/结构/脱敏/原生类型、XLSX 可读/行上限/掩码、ctx 取消、中途失败不伪装成功、巨值截断、白名单拒绝 |

测试全部内存/httptest（`fakeSource` 按页契约伪造 store），无真实网络、无超大数据。

## 依赖

仅 `github.com/xuri/excelize/v2 v2.10.1`（纯 Go、无 CGO）+ 其三个小依赖（efp/nfp、
mscfb、msoleps，进 indirect）。接入方式为 pin `go get` + 手工把主依赖改记为直接依赖，
未执行 `go mod tidy`（并行 agent 正在调整 go.mod）。
