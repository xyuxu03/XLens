package rules

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xyuxu/xlens/internal/core/cdn"
	"github.com/xyuxu/xlens/internal/core/fingerprint"
	"github.com/xyuxu/xlens/internal/rulesdata"
)

// seedAssets loads bundled rule-data assets (dictionaries, Nuclei seed
// templates, fingerprint/CDN JSON) from <data>/rules/ instead of embedding
// them in the binary. A fresh binary without the rule bundle boots with
// empty data sets (logged once) rather than crashing.
var seedAssets *rulesdata.Loader

// UseSeedAssets installs the runtime rule-data loader. Called once from
// cmd/xlens after the data directory is resolved.
func UseSeedAssets(loader *rulesdata.Loader) { seedAssets = loader }

// SeedBuiltinRuleAssets syncs the bundled wordlists, Nuclei templates and
// fingerprint rules on every boot. Product-owned namespaces are refreshed on
// upgrade; custom and community-synced content is never touched.
//
// The Nuclei set mixes home-grown exposure checks with signatures translated
// from the chaitin/xray community PoCs. Xray's YAML DSL is not executable by
// the embedded Nuclei engine, so only constrained passive checks are ported:
// single-rule pure-GET probes without writes, payloads or interactsh.
// Original authors and source links are credited in each template's metadata.
func SeedBuiltinRuleAssets(ctx context.Context, loader *rulesdata.Loader, dataDir, templateRoot string, cdns *CDNService, fps *FingerprintService) (map[string]int, error) {
	if loader != nil {
		UseSeedAssets(loader)
		// The fingerprint package reads webapp.json/fscan.json from the
		// same seed loader; install it so CatalogRules/MatchBuiltin find
		// the corpora without a separate wiring step.
		fingerprint.SetRuleLoader(loader)
	}
	counts := map[string]int{}
	var errs []error

	if n, err := seedDictionaries(dataDir); err != nil {
		errs = append(errs, fmt.Errorf("dictionaries: %w", err))
	} else {
		counts["dictionaries"] = n
	}
	if n, err := seedNucleiTemplates(templateRoot); err != nil {
		errs = append(errs, fmt.Errorf("nuclei: %w", err))
	} else {
		counts["nuclei"] = n
	}
	if n, err := seedFingerprints(ctx, fps); err != nil {
		errs = append(errs, fmt.Errorf("fingerprints: %w", err))
	} else {
		counts["fingerprints"] = n
	}
	if n, err := seedCDNRules(ctx, cdns); err != nil {
		errs = append(errs, fmt.Errorf("cdn: %w", err))
	} else {
		counts["cdn"] = n
	}
	return counts, errors.Join(errs...)
}

// seedCDNRules imports the bundled CDN provider suffixes. Provider names that
// already exist (operator-created or hand-edited) are left untouched.
func seedCDNRules(ctx context.Context, svc *CDNService) (int, error) {
	if svc == nil || seedAssets == nil {
		return 0, nil
	}
	data, err := seedAssets.ReadFile("cdn.json")
	if err != nil || data == nil {
		return 0, err
	}
	var rules []cdn.Rule
	if err := json.Unmarshal(data, &rules); err != nil {
		return 0, fmt.Errorf("invalid cdn seeds: %w", err)
	}
	return svc.SeedBuiltin(ctx, rules)
}

// seedDictionaries rewrites the bundled wordlists on every boot so upgraded
// binaries push refreshed lists. A same-named operator edit is overwritten —
// custom lists belong under other filenames.
func seedDictionaries(dataDir string) (int, error) {
	if seedAssets == nil {
		return 0, nil
	}
	root := filepath.Join(dataDir, "dictionaries")
	entries, err := seedAssets.ReadDir("dicts", "dictionaries")
	if err != nil || entries == nil {
		return 0, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return 0, err
	}
	store := NewDictionaryStore(root)
	seeded := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		dst, err := store.path(strings.TrimSuffix(e.Name(), ".txt"))
		if err != nil {
			return seeded, err
		}
		data, err := seedAssets.ReadFile("dicts", "dictionaries", e.Name())
		if err != nil {
			return seeded, err
		}
		if err := atomicWriteFile(dst, data, 0o644); err != nil {
			return seeded, err
		}
		seeded++
	}
	return seeded, nil
}

// seedNucleiTemplates rewrites the bundled templates into the xlens-seeds/
// namespace on every boot, so an upgraded binary pushes refreshed signatures.
// Operator content under custom/ and synced community templates is untouched.
func seedNucleiTemplates(templateRoot string) (int, error) {
	if strings.TrimSpace(templateRoot) == "" || seedAssets == nil {
		return 0, nil
	}
	store := NewTemplateStore(templateRoot)
	entries, err := seedAssets.ReadDir("nuclei")
	if err != nil || entries == nil {
		return 0, err
	}
	seeded := 0
	wanted := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		wanted[e.Name()] = struct{}{}
		data, err := seedAssets.ReadFile("nuclei", e.Name())
		if err != nil {
			return seeded, err
		}
		if _, err := store.Import("xlens-seeds/"+e.Name(), data); err != nil {
			return seeded, err
		}
		seeded++
	}
	// Retired bundled templates must disappear on upgrade; otherwise an old
	// file (including its stale metadata) keeps loading forever.
	if names, err := os.ReadDir(filepath.Join(templateRoot, "xlens-seeds")); err == nil {
		for _, n := range names {
			if n.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(n.Name()))
			if ext != ".yaml" && ext != ".yml" {
				continue
			}
			if _, ok := wanted[n.Name()]; ok {
				continue
			}
			if err := os.Remove(filepath.Join(templateRoot, "xlens-seeds", n.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return seeded, err
			}
		}
	}
	return seeded, nil
}

// seedFingerprints imports the bundled rule set on first boot only. After
// that the console owns the library: operator edits and deletions must survive
// restarts, so once any seeded rule exists the catalog is never re-applied.
func seedFingerprints(ctx context.Context, svc *FingerprintService) (int, error) {
	if svc == nil || seedAssets == nil {
		return 0, nil
	}
	existing, err := svc.List(ctx)
	if err != nil {
		return 0, err
	}
	for _, rule := range existing {
		if strings.HasPrefix(rule.ID, "fp_builtin_") {
			return 0, nil
		}
	}
	data, err := seedAssets.ReadFile("fingerprints.json")
	if err != nil || data == nil {
		return 0, err
	}
	var seedsList []fingerprint.Rule
	if err := json.Unmarshal(data, &seedsList); err != nil {
		return 0, fmt.Errorf("invalid fingerprint seeds: %w", err)
	}
	// Hand-picked rules first so they win the name+pattern dedupe over the
	// larger ARL/fscan catalog.
	rules := append(seedsList, fingerprint.CatalogRules()...)
	for i := range rules {
		rules[i].ID = builtinFingerprintID(rules[i])
	}
	return svc.Seed(ctx, rules)
}

// builtinFingerprintID gives each seeded rule a stable id so upgrades can tell
// the bundled catalog apart from operator content.
func builtinFingerprintID(rule fingerprint.Rule) string {
	sum := sha1.Sum([]byte(rule.Name + "|" + rule.Field + "|" + rule.Pattern)) //nolint:gosec // deterministic seed id, not security-sensitive
	return "fp_builtin_" + hex.EncodeToString(sum[:])[:16]
}
