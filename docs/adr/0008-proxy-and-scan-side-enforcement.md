# ADR 0008: 出站代理与扫侧强制（egress/scope/capability 选项随 job 快照下发）

日期: 2026-09-22
状态: 已接受

## 背景

真网审计（ksyun.com 全链路）暴露三类平台级缺陷：

1. **Policy capability 选项是死路径**：executor 在启动时用全局配置预构建
   （`buildExecutors`），per-scan 只带 execution+proxy；`override.capability.http.tech_detect`
   写进了 scan 快照却永远到不了引擎 → technologies 页签恒空，同类波及
   ports/top_ports、crawl depth、vuln tags、TLS mode、subdomain sources。
2. **Egress 只在写侧生效**：`10.0.0.0/8 + confirm` → 256 个 port_scan job 成功入队
   （对内网发包）；TLS SAN 反哺可把 scope 外域名喂进 resolve。
3. **通配符 SAN 毒化**：`*.ks3-cn-beijing.ksyun.com` 以 idna 非法字符进 resolve job，
   确定性失败且 scan 仍标 completed。

同时产品需要**统一出站代理**（隐藏真实 IP）：平台单点配置代理 URL，项目级开关，
扫描流量经代理出站。

## 决策

### 1. 统一 Proxy/Dialer 抽象（internal/netx）

- 单一 `proxy.url`（http:// | https:// | socks5://）平台级配置，启动校验；
- `netx.Transport/Dialer/Validate/Scheme`：HTTP 走 net/http，SOCKS5 走
  `golang.org/x/net/proxy`；适配器引擎用各自 Proxy 选项，netx 是平台侧
  唯一解析/校验点与自研 HTTP 客户端的传输工厂。

### 2. 引擎矩阵（实测 vendor 字段）

| 引擎 | 注入点 | 支持 |
|---|---|---|
| httpx | `runner.Options.Proxy`（Probe 内构造） | http/socks5 |
| katana | `types.Options.Proxy` | http/socks5 |
| nuclei | SDK `WithProxy`（引擎池 key 含 proxy） | http/socks5 |
| subfinder | `runner.Options.Proxy`（池 key 含 proxy） | 仅 http |
| naabu | `Options.Proxy(+ProxyAuth)` | 仅 socks5、仅 connect 模式 |
| dnsx / tlsx | 无口子 | 直连（DNS 泄露真实 IP，见后果） |

### 3. 快照通道：execution(+proxy) + capability + enforcement 三合一

job 的 `policy_snapshot` 从"仅 execution"扩展为：

```json
{
  "concurrency": .., "qps": .., "timeout": .., "proxy_url": "..",
  "capability": { "tech_detect": true, .. },
  "enforcement": { "scope_domains": [], "scope_cidrs": [], "egress": {..} }
}
```

- `ScanPolicy.ProxyURL` / `ScanPolicy.Enforcement` 由 planner 在 Resolve 之后盖入
  （用户 override 不可触达）；service 从 `project.egress_policy.use_proxy` +
  平台 `proxy.url` 合成 ProxyURL，从项目 scope + egress map 合成 Enforcement；
- `stagePolicySnapshot` 携带三者；scheduler 物化时盖到每个 job（迁移 0003 给
  job 表加 policy 列）；executor 在 Execute 时 overlay：
  - capability 选项覆盖 base query（非零字段胜出；布尔只可开不可关——
    显式关闭需改 base/配置，记为已知限制）；
  - proxy 注入引擎；
  - guard 过滤目标。

### 4. 扫侧强制（exec.guard）

- IP 字面量 → egress（**显式 deny 优先于 allow**，与写侧 merger 的
  allow 优先不同——包边界安全第一）；默认（无载荷）= DefaultEgress（禁内网/禁元数据）；
- 域名 → 项目 scope（空 scope 不限）；通配符名一律拒绝；
- 全目标被拒 → job 无操作完成（不入狱失败、不发包）；测试需扫内网/本地
  fixture 时显式 `egress.deny_private=false`（或 Enforcement 全空）。

### 5. 通配符 SAN

`tls_records_to_resolve_names` 转换器剥 `*.` 前缀取父域名；guard 侧兜底拒绝
含 `*` 的目标。

### 6. 附带修复（P1）

- `/mcp` 接受静态 master token **或** console JWT（"同一 Bearer"，auth.MCPAuthorized）；
- 生命周期错误 `model.ErrInvalidState` → HTTP 409（原 500）；
- override 严格解析（`policy.UnmarshalStrict`，DisallowUnknownFields）→ 422；
- `scan_completed` 事件携带 findings/failed/done/total 统计；
- profiles 缺 subject 参数 → 422；
- 预设默认开启 tech_detect（被动指纹，无额外请求），technologies 页签默认有数据。

## 后果

- 所有 capability 选项（含预设默认）随 job 生效；override typo 直接 422；
- 内网/元数据目标在包边界被拦（扫内网需显式 `deny_private=false`）；
- DNS（dnsx）与 TLS 握手（tlsx）仍直连：DNS 服务器可见扫描机 IP——缓解：
  公共 resolvers；DoH-over-proxy 另立项；
- bool 类 capability 选项只能"开"不能"关"（overlay 语义），显式关闭走配置；
- 老快照（无 enforcement 载荷）按安全默认执行，不会放行内网。

## 修订记录

- 2026-09-22：初版。
