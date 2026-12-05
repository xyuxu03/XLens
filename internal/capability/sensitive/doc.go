// Package sensitive is the standalone sensitive-content detection core.
//
// It turns one body (a fetched URL, its bytes and its declared content type)
// into a bounded, deduplicated set of secret findings plus per-source errors.
// It is deliberately decoupled from storage, triage and the web console so
// the future PostgreSQL finding-state table and the ResultWorkbench can
// consume a stable contract:
//
//	Body{URL, Data, ContentType} -> ScanResult{Findings, Errors}
//
// The core is pure Go and free of CGO, so it builds into the static
// CGO_ENABLED=0 binary. It lives in the capability domain
// (internal/capability/sensitive) as a pure detection implementation; the
// fetch/page-I/O boundary stays in the adapters and the executor, exactly
// as before the move.
//
// # Rule sources — one shared catalog
//
// Built-in rules live in one place: internal/extract (SecretRuleSpec). The
// JS secret miner (extract.mineSecrets / RunSecrets) and this engine both
// compile from that single catalog, so the console scanner and the JS
// mining path cannot drift apart. User-defined rules are added through
// Config.CustomRules (or loaded from TruffleHog-style YAML documents via
// LoadYAMLDetectors) and compiled into the same immutable Engine snapshot.
//
// # Bounded by construction
//
//   - bodies above Limits.MaxBodyBytes are rejected, never partially scanned;
//   - text is scanned in fixed-size windows with overlap so tokens crossing
//     a window boundary are still caught (token length ≤ overlap);
//   - every rule is a Go RE2 regex: no catastrophic backtracking is possible,
//     no user input can degrade scanning to super-linear time;
//   - patterns that can match the empty string are rejected at compile time;
//   - total rules, per-rule pattern size, raw match bytes, context bytes and
//     total findings are all capped, and Scan honors context cancellation.
//
// # Keyword prefilter
//
// Rules may declare lowercase keywords that every regex match is guaranteed
// to contain. An Aho-Corasick automaton (cloudflare/ahocorasick) matches the
// lowercased window once; only rules whose keywords hit — plus every rule
// with no keywords, which always takes the full-scan path — run their regex.
// The prefilter is a strict superset filter (keyword and window are both
// lowercased), so it can never remove recall; Config.DisablePrefilter runs
// every rule unfiltered and is the A/B control used by the parity tests.
//
// # PDF
//
// PDF bodies (detected by declared content type, ".pdf" URL extension or
// the %PDF- magic sniff) are extracted page by page with ledongthuc/pdf
// (pure Go, BSD-licensed, zero transitive dependencies), with an explicit
// file-size and extracted-text cap and a context check between pages. A
// parse failure is reported as a per-source error, never as an empty body.
// HTML/JS/plain text keep using the single normal scanning path.
//
// # TruffleHog: status — NOT integrated
//
// The upstream Go module github.com/trufflesecurity/trufflehog/v3 is NOT
// imported by this package. Three honest reasons, recorded so nobody later
// mistakes the custom-detector YAML support for a TruffleHog integration:
//
//  1. License: TruffleHog is AGPL-3.0; linking it into this binary would
//     impose AGPL terms on the whole product.
//  2. Boundedness: it drags a very large dependency tree that conflicts
//     with the CGO_ENABLED=0 static build and the bounded-dependency
//     constraint this engine was started under.
//  3. Verification: TruffleHog's active verification sends candidate
//     secrets to third-party endpoints; this engine performs no outbound
//     network calls at all. Any future verification — TruffleHog-backed or
//     not — must stay opt-in and default-off.
//
// What this package does provide is the seam a future in-process TruffleHog
// provider would implement: per-source rule groups (the "builtin"/"custom"
// sources here), keyword-driven prefilter dispatch (a TruffleHog scanner is
// identified by its keywords the same way a rule is), and per-source error
// reporting in ScanResult. LoadYAMLDetectors parses TruffleHog-compatible
// custom-detector YAML documents (name/keywords/regex.secret; the verify
// block is read and deliberately never executed) so operators can port their
// existing detector files to the builtin engine today.
package sensitive
