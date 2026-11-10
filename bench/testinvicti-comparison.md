# testinvicti.com：XLens vs ARL-Next 实测对比

> 测试日期：2026-11-10
> 目标：`testinvicti.com`（HTTP-only，IIS 8.5；443 端口 TLS 不可用）
> 环境：同一台宿主机；ARL-Next 运行在本机 Docker 桥（后端 172.18.0.4:5000），XLens 为本地单二进制（127.0.0.1:18080）
> 原始数据：
> - XLens：`bench/results/testinvicti-xlens-full.json`、`bench/results/testinvicti-xlens-web.json`
> - ARL-Next：`bench/results/testinvicti-arl.json`

---

## 1. 结论

**核心侦察结果完全对齐：子域 10/10、IP 9/9、开放端口 13/13，三个集合逐项相等。**

在此基础上：

- **XLens 更强**：URL 263 vs 0、Endpoint/API 246 vs 无对应、证书 1 vs 0、总耗时 440s vs 746s、首结果 5s vs 约 24s。
- **ARL-Next 略强**：服务标签 2 vs 0（XLens 有端口和指纹，但未落 `service` 资产）；站点口径 12 vs 10（ARL 的 site 含 IP 直连站点，XLens webapp 只统计域名站点）。
- **双方都有噪声**：XLens 的 secret 有 3 条明显 JS 误报 + 1 条 `adminpassword` + 1 条 Stripe publishable key；ARL 的 WIH 只有 3 条外部域名（nginx.org / nginx.com / fonts.googleapis.com）。

**总体判断：在该目标上，XLens 的公网 Web 暴露面结果已达到或超过 ARL-Next；需要补的两个点是“service 资产落库”和“secret 规则降噪”。**

---

## 2. 测试配置

| 项 | XLens | ARL-Next |
|---|---|---|
| 任务/策略 | `full` + `normal` | 域名任务 + `domain_brute_type=big` |
| 子域爆破 | 内嵌 ~19.7k 字典 + alterx | ~2 万字典 + altDNS |
| 被动源 | subfinder 无 Key 源 | dns_query_plugin + arl_search |
| 端口 | common ~75 端口 | top100 |
| 服务识别 | fingerprintx + httpx | nmap `-sV`（service_detection=true） |
| Web/TLS | httpx + tlsx | checkHTTP + fetchCert |
| 爬虫/JS | katana + api_extract（endpoint/secret/domain） | site_spider + WebInfoHunter |
| 目录/漏洞 | fuzz、nuclei 未启用 | file_leak、nuclei、findvhost、npoc 未启用 |
| 速度 | normal preset | 默认并发 |

---

## 3. 结果对比

| 维度 | XLens | ARL-Next | 差异 |
|---|---:|---:|---|
| 任务状态 | completed | done | 双方终态 |
| 总耗时 | **440.5s** | **746.1s** | XLens 快 41% |
| 首结果 | **5.0s** | 约 24s（brute 结束落库） | XLens 更快 |
| 子域 | **10** | **10** | 集合完全一致 |
| IP | **9** | **9** | 集合完全一致 |
| 开放端口 | **13** | **13** | 集合完全一致 |
| 站点/Web | 10 webapp | 12 site | ARL 含 IP 直连站点，口径不同 |
| URL | **263** | 0 | XLens 明显更多 |
| Endpoint / API | **246** | 无对应 | XLens 独有 |
| 证书 | **1** | 0 | XLens +1 |
| 服务标签 | 0 | **2**（http/https） | ARL 有 service 资产 |
| WIH / Secret | 5 secret | 3 WIH 域名 | 双方口径不同，均有噪声 |
| 指纹/技术 | 15 technology | 24 stat_finger | 统计口径不同 |
| C 段 | 8 CIDR | 9 CIP | 接近 |
| ASN | 2 | 未在统计中 | XLens 独有 |
| 失败 Job | **0 / 157** | 任务 done | 双方无失败 |

### 3.1 集合一致性（关键）

```text
子域：完全一致（10/10）
IP：完全一致（9/9）
端口：完全一致（13/13）
```

也就是说，**ARL-Next 能发现的域名、IP、开放端口，XLens 全部发现了，没有遗漏。**

### 3.2 逐项差异

- **URL/Endpoint**：ARL 的 `site_spider` 本次产出 0 条 URL；XLens 的 katana + api_extract 产出 263 URL、246 endpoint。这是本次最大的能力差异。
- **服务标签**：ARL 的 nmap `-sV` 落库 2 个 service（http/https）；XLens 有 13 个 port、15 个 technology，但没有生成 `service` 资产记录。属于**结果呈现/归一化缺口**，不是扫描缺失。
- **站点**：ARL 12 个 site 中有 6 个是 IP 直连站点；XLens 的 webapp 只统计域名站点（10）。需要按“URL host”口径进一步对齐。
- **证书**：XLens 抓到 1 张证书，ARL 为 0；该目标 443 TLS 异常，XLens 可能从其他 HTTPS 端口/主机抓到。
- **指纹**：ARL `stat_finger` 按“指纹名 × 站点”统计 24；XLens `technology` 是去重后的技术资产 15，不能直接比较。

---

## 4. 质量与噪声

### XLens

`secret` 5 条：

- `),$?Re.createElement(` ×3：明显的 JS 压缩代码误报；
- `adminpassword`：关键字误报；
- `pk_live_...`：Stripe **publishable key**，不是 secret，应降级或排除。

**建议**：收紧 secret 规则（排除 JS 标识符/压缩片段、把 `pk_` 可发布 key 标为 low/info、屏蔽常见占位词），并给 secret 增加置信度字段。

### ARL-Next

`wih` 3 条均为外部域名（nginx.org、nginx.com、fonts.googleapis.com），没有发现真正的密钥；属于 WIH 的正常域名提取结果，但对“敏感信息”价值有限。

**结论**：双方都没有在该目标上发现高价值密钥；XLens 的误报需要修，ARL 的 WIH 也没有更强。

---

## 5. 时间线

| 时间点 | 事件 |
|---|---|
| 16:36:46 | ARL 任务开始 |
| 16:37:10 | ARL brute 结束，首批 7 个域名落库（约 24s） |
| 16:38:08 | ARL 开始端口扫描 |
| 16:41:02 | ARL 端口扫描结束（13 个端口） |
| 16:41:58 | ARL 首批站点探活完成（12 个站点） |
| 16:49:12 | ARL 任务 done（746s） |
| 16:32:39 | XLens full 开始 |
| 16:32:44 | XLens 首结果（5s） |
| 16:40:00 | XLens full 完成（440.5s，157 jobs，0 失败） |

---

## 6. 结论与下一步

**已达到的效果：**

- 子域、IP、端口三项核心覆盖 **与 ARL-Next 完全一致**；
- URL/Endpoint/API 表面 **显著超过** ARL-Next；
- 速度更快、终态更干净（157 jobs，0 失败）。

**需要补的两点：**

1. **service 资产落库**：把 fingerprintx/httpx 的服务识别归一化为 `service` 资产，避免“有端口、有技术，但没有服务记录”。
2. **secret 降噪**：排除 JS 压缩片段/占位词/可发布 key，并增加置信度与风险级别。

**可选对齐：**

3. 站点统计增加“IP 直连站点”维度，使 webapp/site 口径与 ARL 一致。
4. 与 ARL 的 `stat_finger` 做一次同口径指纹对比（当前一个按站点计数，一个按技术资产去重）。

---

## 7. 原始产物

| 文件 | 内容 |
|---|---|
| `bench/results/testinvicti-xlens-full.json` | XLens full 指标 |
| `bench/results/testinvicti-xlens-web.json` | XLens web 指标 |
| `bench/results/testinvicti-arl.json` | ARL 任务统计、域名/IP/端口/站点/WIH 明细 |

> 说明：本次对比在同一宿主机、同一时间窗内完成；ARL 的 `site_spider` 本次 URL 为 0，未做进一步根因排查，因此 URL 一项不作为“ARL 能力上限”的结论，只作为本次实测结果。

---

## 8. 后续修复（本轮已落地）

### service 资产落库

对比发现 XLens 有 13 个 port、15 个 technology，但 service 资产为 0。根因：

- HTTP reducer 只在 `HostIP` 非空时生成 `ip/port/scheme` service；httpx 对域名探测常只填 A/AAAA，导致 service 丢失；
- fingerprint reducer 对 `http/https/http2` 直接跳过，未补 service 标签。

已修复：

- `internal/scanner/reduce/reduce.go`：`HostIP` 为空时回退到首条 A 记录；fingerprint 的 `http/https/http2` 也生成 service（http2 按 TLS 归一为 http/https）。
- 新增/更新测试：
  - `TestHTTPDerivesServiceFromARecord`
  - `TestFingerprint` 覆盖 http/https/http2。

验证：`go test ./internal/scanner/...` 全部通过。

### secret 策略

按产品判断，暂不做强降噪：保留原始 secret 与来源，交给后续 AI 分析。工程上建议后续只增加 `confidence/source/risk` 标注，不删除候选，避免丢失 AI 需要判断的上下文。
