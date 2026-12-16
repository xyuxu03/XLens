# resources/rules — 随包规则与词表原件

本目录是发布包 `data/` 四类规则资产的**源文件**。`Makefile` 的
`stage-rules` 目标会把它们复制到目标 staging 目录（发布包里就是 `data/`），
运行时由 `internal/rulesdata` 从 `<data>/` 读取，不嵌入二进制。

```text
resources/rules/
├── fingerprints/
│   ├── webapp.json          # 统一指纹语料（ARL + fscan 合并，fscan 格式）
│   └── fingerprints.json    # 精选指纹种子
├── cdn/
│   └── cdn.json             # CDN 供应商后缀规则
├── dicts/
│   ├── brute-words.txt      # 子域爆破词表
│   ├── fuzz-paths.txt       # 路径 fuzz 词表
│   └── dictionaries/        # 用户名/密码/目录字典（*.txt）
└── nuclei/                  # 完整上游 nuclei-templates + 精选模板（递归）
    ├── http/ dns/ dast/ workflows/ ...
    └── *.yaml
```

## 维护方式

- **指纹语料**：`make fingerprints` 会调用 `cmd/xlens-mergefp` 合并 ARL 与
  fscan 数据并覆盖 `resources/rules/fingerprints/webapp.json`。
- **Nuclei 模板**：保留完整目录结构，直接增删 `nuclei/` 下的 YAML；
  运行时递归加载，不需要 flatten。
- **字典**：固定三类字典（`subdomain-brute`、`web-dir`、`weak-password`）的
  种子文件在 `dicts/` 下，启动时会灌入 PostgreSQL。
- 这些文件同时受上游项目许可约束；引入或替换资源时请保留相应许可与来源说明。

## 装配与运行

```bash
make stage-rules STAGING=/tmp/xlens-stage   # 源目录 → 运行时四分类布局
make release-pkg VERSION=x.y.z              # 连同 config.example.yaml 打进发布包
```

发布包内仍只出现：

```text
data/
├── config.example.yaml
├── fingerprints/
├── cdn/
├── dicts/
└── nuclei/
```

不会把 `resources/` 目录本身放进发布包。
