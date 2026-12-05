// Package rules holds the rule/policy services: scan policies, custom
// pipelines, the fingerprint library, false-positive suppression, CDN rules,
// the fixed dictionaries (PostgreSQL entry store), hosted nuclei templates
// and the built-in rule seeder.
//
// It is a leaf service package: it depends on contract + domain packages (and
// the dictionary repo from internal/storage, injected like service/sensitive
// does), never on a sibling service package.
package rules
