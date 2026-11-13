// Package rules holds the rule/policy services: scan policies, custom
// pipelines, the fingerprint library, false-positive suppression, CDN rules,
// dictionaries, hosted nuclei templates and the built-in rule seeder.
//
// It is a leaf service package: it depends on contract + domain packages only,
// never on a sibling service package.
package rules
