# fscan PoC 转换报告

- 来源：`/home/xyuxu/workspace/参考项目/扫描工具/fscan-main/webscan/pocs`
- 生成时间：2026-11-12T09:50:28Z
- 成功转换：78
- 跳过：409

## 跳过原因

| 原因 | 数量 | 示例 |
|---|---|---|
| already_converted | 192 | 74cms-sqli-2.yml |
| capture | 28 | activemq-cve-2016-3088.yml |
| duplicate_content | 36 | confluence-cve-2021-26084.yml |
| filename_collision | 2 | elasticsearch-unauth.yaml |
| multi_rule_flow | 30 | CVE-2022-22947.yml |
| non_get | 28 | ecology-filedownloadforoutdoc-sqli.yaml |
| oob | 10 | dlink-cve-2019-16920-rce.yml |
| parse_error | 14 | apache-druid-cve-2021-36749.yml |
| unsupported_expression | 51 | CVE-2017-7504-Jboss-serialization-RCE.yml |
| unsupported_set | 18 | backup-file.yml |

> 跳过项包括：写方法（POST/PUT/DELETE，会修改目标）、OOB 交互、响应变量捕获、多请求顺序/复杂流程、无法安全求值的 payload 或 set 表达式。这些能力需要 xray 运行时，Nuclei 无法等价表达，因此不生成弱化后的模板。
