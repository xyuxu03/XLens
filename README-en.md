<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/logo-white.png">
    <img src=".github/assets/logo.png" width="96" alt="XLens">
  </picture>
  <h1>XLens</h1>
  <p><strong>Deterministic attack surface management for authorized security teams</strong></p>
</div>

<p align="center">
  <a href="https://github.com/xyuxu03/XLens/releases"><img src="https://img.shields.io/github/v/release/xyuxu03/XLens?style=flat-square" alt="Release"></a>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go">
  <img src="https://img.shields.io/badge/PostgreSQL-14%2B-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
  <img src="https://img.shields.io/badge/Vue-3-42B883?style=flat-square&logo=vuedotjs&logoColor=white" alt="Vue">
  <img src="https://img.shields.io/badge/MCP-ready-8B5CF6?style=flat-square" alt="MCP">
  <img src="https://img.shields.io/badge/platform-linux%2Famd64-2EA44F?style=flat-square" alt="Platform">
</p>

[简体中文](README.md) ｜ [English](README-en.md)

<p align="center">
  <img src=".github/assets/screens/overview.png" alt="XLens console overview" width="100%">
</p>

## Overview

XLens is a self-hosted attack surface management platform for public-facing assets. Given a root domain or CIDR, it runs fixed recipes for subdomain discovery, port and service identification, HTTP/TLS collection, browser crawling, endpoint/API extraction, fingerprinting, and vulnerability template detection, then writes assets, relationships, and evidence to PostgreSQL.

The console is built for human triage, while MCP hands the same results to AI agents. Collection is deterministic; interpretation and decisions stay upstream.

## Features

- **Fixed recipes, reproducible results**: six strategies — `subdomain`, `web`, `network`, `full`, `tls`, and `vuln` — with stages, input edges, and execution order defined as code constants.
- **One result chain**: every engine goes through `exec → reduce → merger`, so deduplication, materialization, and writes share a single path.
- **Evidence first**: every asset traces back to an Observation with source, time, status, and match context.
- **Browser runtime**: optional local Chrome/CDP for lazy-loaded routes, fetch/XHR, and rendered forms.
- **MCP native**: assets, relationships, endpoints, TargetCards, and scan state are exposed to agents directly, with no recon logic copied between platforms.
- **Single binary**: one static binary plus a `data/` directory; extract, edit config, and start.

## Quick Start

### Requirements

- Linux x86_64 (release package)
- PostgreSQL 14+
- Optional: Chrome/Chromium for browser-runtime collection
- Optional: `pg_dump` / `pg_restore` for online backup and restore

### 1. Prepare the database

```sql
CREATE USER xlens WITH PASSWORD 'secret';
CREATE DATABASE xlens OWNER xlens;
```

### 2. Download and extract

```bash
curl -LO https://github.com/xyuxu03/XLens/releases/download/v1.0.4/xlens-1.0.4-linux-amd64.tar.gz
tar xzf xlens-1.0.4-linux-amd64.tar.gz
cd xlens-1.0.4-linux-amd64
cp data/config.example.yaml data/config.yaml
```

### 3. Edit the config

```yaml
listen: "127.0.0.1:8080"
database:
  host: "127.0.0.1"
  port: 5432
  user: "xlens"
  password: "secret"
  dbname: "xlens"
  sslmode: "disable"
```

### 4. Start

```bash
./xlens
```

Open <http://127.0.0.1:8080>. `./xlens` is equivalent to `./xlens web`; `web` is the default subcommand. The database schema is initialized on first start, and the first registered account becomes `system_admin`.

The release package contains only the binary and `data/`:

```text
xlens-1.0.1-linux-amd64/
├── xlens
└── data/
    ├── config.example.yaml
    ├── fingerprints/
    ├── cdn/
    ├── dicts/
    └── nuclei/
```

`data/config.yaml`, `data/logs/`, and `data/cache/` are created on first start; no `/opt`, `/var/lib`, or systemd install is required. The config is always read from `data/config.yaml`; no other location is used.

### Build from source

Go 1.27, Node.js 20+ / pnpm, and PostgreSQL 14+ are required:

```bash
git clone https://github.com/xyuxu03/XLens.git
cd XLens
(cd web && corepack pnpm install)
make release-pkg VERSION=1.0.1
```

The artifact is written to `dist/xlens-1.0.1-linux-amd64.tar.gz`. For local development:

```bash
make run              # backend :8080
cd web && pnpm dev    # frontend :5173
```

## Screenshots

<table>
  <tr>
    <td width="50%"><img src=".github/assets/screens/scans.png" alt="Scans" width="100%"></td>
    <td width="50%"><img src=".github/assets/screens/assets.png" alt="Assets" width="100%"></td>
  </tr>
  <tr>
    <td width="50%"><img src=".github/assets/screens/endpoints.png" alt="Endpoints / APIs" width="100%"></td>
    <td width="50%"><img src=".github/assets/screens/rules.png" alt="Rules and templates" width="100%"></td>
  </tr>
</table>

## Scan strategies

| Strategy | Use case | Main stages | Main engines |
|---|---|---|---|
| **Subdomain discovery** `subdomain` | Find subdomains under a root domain | Passive enum → brute force → DNS → certificate SAN | subfinder, brute, dnsx, tlsx |
| **Web asset discovery** `web` | Find sites, URLs, APIs, and JS info | Subdomain/DNS → web port probe → TLS → crawl → endpoint/API | subfinder, dnsx, httpx, katana, apiextract |
| **Network asset discovery** `network` | IP/CIDR, ports, and non-HTTP services | DNS → port scan → protocol fingerprint → HTTP/TLS | naabu, fingerprintx, httpx, tlsx |
| **Full asset discovery** `full` | The most complete day-to-day inventory | Subdomain, port, fingerprint, HTTP/TLS, crawl, optional browser runtime, API/JS, ASN, fuzz, light nuclei | All of the above + runtimecrawl, httpfuzz, nuclei |
| **TLS/certificate discovery** `tls` | Expand scope through certificate SANs | DNS → certificate collection → SAN re-resolution | dnsx, tlsx |
| **Vulnerability discovery** `vuln` | Template checks against live web assets | Web asset discovery → nuclei templates; optional DAST | httpx, nuclei, katana |

`full` does not include DAST injection checks. For deep injection testing, choose `vuln` and enable DAST; weak-password checks run through the separate `weak_password` pipeline backed by the `brutusx` adapter.

## Assets and data

- **Domains and IPs**: subdomains, A/AAAA, CNAME, PTR, ASN prefixes, CDN detection
- **Ports and services**: TCP ports, protocol fingerprints, versions, banners
- **Web and TLS**: URLs, status codes, response headers, tech stack, certificate CN/SAN/fingerprint
- **Endpoints / APIs**: method, URL, parameters, source, auth requirements, confidence
- **Runtime collection**: SPA routes, lazy-loaded requests, fetch/XHR, rendered forms
- **Exposure checks**: sensitive information, weak passwords, vulnerability template results
- **Relationships and timelines**: asset edges, Observations, scan events, page monitoring changes

## Rules and templates

The release package ships the full upstream template set and curated templates; nothing is embedded in the binary:

| Path | Contents |
|---|---|
| `data/nuclei/` | **14,910** YAML templates; 14,633 community and 277 curated; **251** DAST templates |
| `data/fingerprints/` | `webapp.json` with 8,769 entries + 43 curated fingerprints |
| `data/dicts/` | 19,706 subdomain brute-force entries, 1,345 web directories, 58 usernames / 291 passwords for weak-password checks |
| `data/cdn/` | 20 CDN suffix rules |

The template library loads `http/`, `dns/`, `dast/`, and `workflows/` recursively. Use **Rules → Template Sync** in the console for online updates, or replace `data/nuclei/` directly.

## MCP

Issue a token under **Settings → MCP Center**, then configure your MCP client:

```json
{
  "mcp": {
    "xlens": {
      "type": "remote",
      "url": "http://127.0.0.1:8080/mcp",
      "headers": {
        "Authorization": "Bearer xlmcp_..."
      }
    }
  }
}
```

`/mcp/core` exposes only six task tools for a minimal automation surface:

```text
recon_start → recon_wait → recon_results → asset_profile
                         ↘ recon_status / recon_stop
```

`/mcp` keeps the full advanced toolset: projects, scans, asset graph, endpoints, TargetCards, vulnerabilities, intelligence, and atomic capability calls. Every tool shares the same service layer as REST and never bypasses `planner → scheduler → queue → worker → exec → reduce → merger`.

## Architecture

```mermaid
flowchart LR
  UI["Browser console<br/>REST · SSE"] --> API
  AI["MCP client<br/>Bearer Token"] --> API

  subgraph APP["XLens single process"]
    API["API / MCP"] --> PLAN["Fixed recipe<br/>Planner"]
    PLAN --> SCHED["Scheduler"]
    SCHED --> QUEUE["PostgreSQL job queue"]
    QUEUE --> WORKER["Worker"]
    WORKER --> EXEC["Adapters<br/>subfinder · dnsx · naabu · httpx<br/>tlsx · katana · runtimecrawl<br/>nuclei · apiextract · httpfuzz"]
    EXEC --> REDUCE["Reducer"]
    REDUCE --> MERGE["Merger / dedup"]
    MERGE --> DB[("PostgreSQL")]
  end

  API --> DB
```

Stages run in persisted ordinal order and in parallel within a stage; certificate SANs expand at most once. Each job gets one emitter, flushes on terminal state, and batches writes inside a single PostgreSQL transaction.

## Configuration

| Setting | Purpose |
|---|---|
| `listen` | Shared listener for REST / SSE / MCP |
| `database.host` / `port` / `user` / `password` / `dbname` | PostgreSQL connection details (DSN auto-generated; or set `database.dsn` directly) |
| `adapters.nuclei.template_dirs` | Custom template directories; empty uses `data/nuclei/` |
| `adapters.dnsx.resolvers` | Custom DNS resolvers |
| `adapters.subfinder.sources` | Passive subdomain sources; disabled by default |
| `adapters.runtime_crawl.chrome_path` | Local Chrome/Chromium path; auto-detected when empty |
| `enrich.github.token` | GitHub code-leak search token (optional) |
| `enrich.cve.api_key` | NVD CVE API key (optional, raises rate limits only) |
| Settings → Proxy pool | Platform default egress proxy and per-project proxy selection |
| Settings → Runtime and security | Speed profiles, scan exclusions, HTTP auth gate, viewer redaction |
| Settings → MCP Center | MCP tokens, tool allowlists, global/per-tool switches |

All configuration lives in `<data>/config.yaml`. The CLI keeps only three startup overrides — `--data-dir`, `--host`, and `--port` — with precedence `--host/--port > config.yaml > built-in defaults`.

## Development

```bash
# Backend
go test -race -count=1 ./...
go vet ./...
CGO_ENABLED=0 go build ./...

# PostgreSQL integration tests (writes gitignored .xlens-test-dsn)
make test-pg TEST_DSN='postgres://xlens@127.0.0.1:5432/xlens_test?sslmode=disable'

# Frontend
cd web
pnpm typecheck
pnpm lint
pnpm test
pnpm build
```

Release builds use:

```bash
CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -ldflags='-s -w -buildid= -X github.com/xyuxu/xlens/internal/version.Version=1.0.1' \
  -o xlens ./cmd/xlens
```

## Documentation

| Document | Contents |
|---|---|
| [Module map](docs/module-map.md) | Package boundaries, dependency direction, runtime index |
| [API](internal/api/README.md) | REST routes, auth, response contracts |
| [MCP](internal/mcp/README.md) | Tool catalog, tokens, policy, audit |
| [Scan execution](internal/scanner/exec/README.md) | Executor, emitter, batching, rate limits |
| [Scheduling](internal/scanner/scheduler/README.md) | Recipes, materialization, leases, terminal states |
| [Storage](internal/storage/README.md) | PostgreSQL schema, transactions, initialization |
| [Deployment](deploy/README.md) | Portable startup, backup, restore, upgrade |
| [Resources](resources/README.md) | Shipped config example, templates, fingerprints, dictionaries, CDN source assets |

## Security

> [!WARNING]
> XLens is intended only for security research, red-team exercises, and asset review with **explicit authorization**. You must comply with local laws and the authorized scope of every target. The authors accept no liability for unauthorized use.

- Report security issues privately through GitHub Security Advisories; do not open a public issue.
- API keys, database passwords, and MCP tokens are write-only; the server never echoes them back.
- For public deployments, put XLens behind an HTTPS reverse proxy, enable the HTTP auth gate, and issue MCP tokens with least privilege.
- Confirm the authorized scope before scanning; exclusion lists are engineering safeguards, not authorization.

## Credits

XLens builds on open-source tools from [ProjectDiscovery](https://github.com/projectdiscovery), including subfinder, dnsx, naabu, httpx, tlsx, katana, and nuclei. The console is built with Vue 3 and Vite, and data is stored in PostgreSQL.
