# xray PoC 转换报告

- 来源：`/tmp/xray-repo/pocs`
- 生成时间：2026-11-12T09:50:19Z
- 成功转换：121
- 跳过：231

## 跳过原因

| 原因 | 数量 | 示例 |
|---|---|---|
| already_converted | 75 | airflow-unauth.yml |
| capture | 25 | activemq-cve-2016-3088.yml |
| non_get | 110 | 74cms-sqli-1.yml |
| oob | 10 | dlink-cve-2019-16920-rce.yml |
| unsupported_expression | 2 | thinkphp-v6-file-write.yml |
| unsupported_placeholder | 2 | craftcms-seomatic-cve-2020-9757-rce.yml |
| unsupported_set | 7 | harbor-cve-2019-16097.yml |

> 跳过项包括：写方法（POST/PUT/DELETE，会修改目标）、OOB 交互、响应变量捕获、多请求顺序/复杂流程、无法安全求值的 payload 或 set 表达式。这些能力需要 xray 运行时，Nuclei 无法等价表达，因此不生成弱化后的模板。
