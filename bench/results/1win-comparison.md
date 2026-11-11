# 1win.com：XLens vs ARL-Next 实测对比

> 测试日期：2026-11-11
> 目标：`1win.com`
> 环境：同一台宿主机；ARL-Next Docker（后端 172.18.0.4:5000），XLens 单二进制（127.0.0.1:18080）
> XLens 原始数据：`bench/results/1win-xlens-full.json`

---

## 1. 结论

**核心网络资产完全对齐：IP 1/1、开放端口 10/10 集合完全一致。**

双方各有胜负：

- **XLens 更强**：URL 727 vs 158、Endpoint 774 vs 无对应、证书 1 vs 0、ASN/CIDR 落库。
- **ARL-Next 更强**：子域 4 vs XLens 6（但 XLens 多出的是第三方/噪声），服务标签 8 vs 6，指纹 58 vs 4。
- **耗时**：XLens 971s，ARL 878s，XLens 慢约 10.6%，但多做了 569 条 URL 与 774 个端点。

总体判断：**网络层已经打平，Web 内容层 XLens 明显更深；需要补的是“指纹库覆盖”和“高端口服务命名”。**

---

## 2. 测试配置

| 项 | XLens | ARL-Next |
|---|---|---|
| 策略 | `full` + `normal` | 域名任务 + `domain_brute_type=big` |
| 子域 | subfinder + 19.7k 内置爆破 + alterx | big 字典 + altDNS |
| 被动源 | subfinder 免费源 | dns_query_plugin + arl_search |
| 端口 | common ~75 | top100 + nmap service_detection |
| 服务识别 | fingerprintx | nmap `-sV` |
| Web/TLS | httpx + tlsx | checkHTTP + fetchCert |
| 爬虫/JS | katana + api_extract | site_spider + WebInfoHunter |
| 漏洞 | nuclei 无模板，未产生结果 | 未启用 |
| 目录/文件 | fuzz 已跑 | file_leak 未启用 |

---

## 3. 结果对比

| 维度 | XLens | ARL-Next | 差异 |
|---|---:|---:|---|
| 任务状态 | completed | done | 双方终态 |
| 总耗时 | 971.1s | 878s | XLens 慢 10.6% |
| 首结果 | 10.1s | 未单独统计 | — |
| 子域/域名 | 6 | 4 | XLens +2（含 1 条第三方噪声） |
| IP | 1 | 1 | 集合一致 |
| 开放端口 | 10 | 10 | 集合完全一致 |
| 站点/WebApp | 12 | 15 | 口径不同，见 3.2 |
| URL | 727 | 158 | XLens 多 569 |
| Endpoint/API | 774 | 无对应 | XLens 独有 |
| 服务 | 6 | 8 | ARL 高端口识别更细 |
| 指纹/技术 | 4 | 58 | ARL 指纹库覆盖更强 |
| 证书 | 1 | 0 | XLens +1 |
| WIH/Secret | 0 | 137 | 口径不同 |
| C 段 | 1 CIDR | 1 CIP | 一致 |
| ASN | 1 | 未统计 | XLens 独有 |
| 失败 Job | 0/187 | 无失败 | 双方健康 |

### 3.1 网络资产集合

```text
IP：194.67.193.1 = 194.67.193.1
端口：80, 443, 8080, 8443, 8880, 2082, 2083, 2086, 2087, 2096
      双方 10/10 完全一致
```

### 3.2 子域差异

双方共有：

```text
1win.com
www.1win.com
forum.1win.com
```

ARL 独有：

```text
s.1win.com
```

XLens 独有：

```text
common.1win.com
www.common.1win.com
h-3fb27s7b.online-metrix.net   ← 第三方噪声，应降噪
```

结论：XLens 不是漏了 `s.1win.com` 的解析能力，而是子域枚举/爆破召回不同；同时混入了 1 条第三方域名噪声。

### 3.3 站点口径

- XLens：12 个 WebApp，全部是域名站点（http/https + 8080/8880）。
- ARL：15 个 Site，包含 3 个 IP 直连站点（`http://194.67.193.1`、`:8080`、`:8880`），但没有域名的基础 HTTP 站点。

这是**站点归一化口径差异**，不是单纯漏扫。

### 3.4 服务与指纹

- 端口集合一致，但服务标签不同：
  - XLens：6 个 service（80/443/8080/8443/8880 的 http/https）。
  - ARL：8 个 service，额外把 2082/2083/2086/2087/2096 识别为 `nbx-dir`、`eli`、`gnunet`、`radsec`、`infowave`，并将 8443 标为 `https-alt`。
- 指纹：XLens 4 个（Cloudflare、Cloudflare Bot Management、Envoy、HTTP/3），ARL 58 个（Wix、Google Font API、jQuery、Magento、GitLab、Web 框架等）。
- 这是本次最大能力差距：**不是没探测，而是 fingerprintx 规则覆盖不足**。

### 3.5 内容层

XLens：

- URL 727
- Endpoint 774
- 证书 1
- ASN 1
- CIDR 1

ARL：

- URL 158
- WIH 137
- 证书 0
- CIP 1

XLens 的 katana + api_extract 在 URL/API 参数层面明显更深；ARL 的 WIH 更偏向 JS 中的域名/URL 提取。

---

## 4. 质量与噪声

### XLens 需要处理

1. `h-3fb27s7b.online-metrix.net` 属于第三方反欺诈域名，应加入第三方/噪声过滤。
2. 高端口只落 port，没有 service 资产；需要补 `2082/2083/2086/2087/2096` 的服务命名。
3. 指纹资产只有 4 个，远低于 ARL 的 58 个；需要扩展 fingerprintx/技术识别规则。

### ARL-Next 需要处理

1. 高端口 nmap 服务名有大量罕见的猜测标签（`nbx-dir`、`radsec` 等），实际业务价值有限，也可能误报。
2. 没有域名基础 HTTP 站点，站点口径与 XLens 不一致。

---

## 5. 下一步

按收益排序：

1. **补指纹库覆盖**：扩充 fingerprintx 规则，至少覆盖 Wix、jQuery、Google Font API、Magento、GitLab、Web 框架等常见技术。
2. **高端口服务归一化**：对 2000–2100、8000+ 端口补服务名/协议识别。
3. **第三方域名降噪**：`online-metrix.net`、统计/广告/反欺诈域名加入排除列表。
4. **站点口径统一**：明确是否把 IP 直连站点计入 WebApp；如果计入，ARL 的 15 与 XLens 的 12 才可直接比较。

---

## 6. 前端验证顺带修复

- 任务管理内资产维度页签（站点/子域名/…）在窄屏下会横向裁切，已改为横向滚动。
- 概览页「最近事件」卡片已移除，概览网格改为两列。
- 前端 dev server：`http://localhost:9527`，账号 `admin`。
