// Package platform holds the console/infrastructure services: audit recording,
// the outbound-proxy pool, runtime scan defaults, system health, enrichment
// credentials, MIIT ICP lookups, intel monitors and settings.
//
// It is a leaf service package: it depends on contract + domain packages only,
// never on a sibling service package.
package platform
