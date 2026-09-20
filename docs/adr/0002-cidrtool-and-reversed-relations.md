# ADR 0002: mapcidr 经 CIDRTool 接口接入；FindingRelation 支持反向边

日期: 2026-09-20
状态: 已接受

## 背景

CIDR 数学（展开/合并/区间转 CIDR/差集/分片）依赖 PD mapcidr 库，但 depguard 要求
core 与 capability 保持零 PD 依赖，两者必须解耦。
同时存在"finding 本身是 IP、却需要声明指向 Subdomain 的边"这类场景，
边方向与"finding→target"模型相反。

## 决策

1. **CIDR 数学不进 core**：`internal/capability` 定义 `CIDRTool` 接口（Expand/CoalesceIPs/
   RangeToCIDRs/Subtract/Split/AddressCount），实现位于 `internal/adapter/mapcidr`，
   上层（planner 等）经接口注入使用。depguard 规则：
   `internal/capability/**` 禁止 PD（契约包纯净）。

2. **FindingRelation.Reversed**：`asset.FindingRelation` 携带 `Reversed bool`；
   Graph 摄取时若 Reversed 则边为 target→finding（如 IP finding 声明
   `resolves_to (Reversed) Subdomain` 生成 Subdomain→IP 边）。
   uses_tech/has_vuln/protected_by 等"finding 是边的目标端"的场景复用该机制。

3. **mapcidr 上游语义修正（adapter 内消化，不 fork）**：
   - `GetCIDRFromIPRange` 对 4 字节 net.IP 存在内部 bug → 改用字符串版 `IpRangeToCIDR`
   - `RemoveCIDRs` 要求 allow 严格大于 remove（相等报错）→ adapter 预过滤：
     剔除与 remove 相等或被 remove 完全覆盖的 allow；剔除未被任何 allow 完全包含的 remove

4. **DNS 解析器**：若运行环境存在 fake-ip（Clash TUN 等 198.18.0.0/15），
   解析结果会被污染，必须通过 `adapters.dnsx.resolvers` 配置直连 resolver。

## 后果

- core/capability 100% 无 PD 依赖（depguard 强制）
- 边的语义由声明方决定，不需要给每种关系拆两个方向枚举
- mapcidr 的怪癖被封装在 adapter 单测内，升级 PD 版本时只需回归 adapter 测试
