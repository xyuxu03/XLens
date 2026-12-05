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
// cmd/xlens after the data directory is resolved; the dictionary catalog's
// seeds are read through the same loader (DictionaryService.Seed).
func UseSeedAssets(loader *rulesdata.Loader) { seedAssets = loader }

// SeedBuiltinRuleAssets loads bundled rule data on every boot. Nuclei templates
// already live directly in <data>/rules/nuclei alongside the binary's data
// bundle, so there is no secondary template namespace or boot-time copy.
// Dictionary seeding is owned by DictionaryService.Seed.
func SeedBuiltinRuleAssets(ctx context.Context, loader *rulesdata.Loader, templateRoot string, cdns *CDNService, fps *FingerprintService) (map[string]int, error) {
	if loader != nil {
		UseSeedAssets(loader)
		// The fingerprint package reads fingerprints/webapp.json from the
		// same seed loader; install it so CatalogRules/MatchBuiltin find
		// the corpora without a separate wiring step.
		fingerprint.SetRuleLoader(loader)
	}
	counts := map[string]int{}
	var errs []error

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
	data, err := seedAssets.ReadFile("cdn", "cdn.json")
	if err != nil || data == nil {
		return 0, err
	}
	var rules []cdn.Rule
	if err := json.Unmarshal(data, &rules); err != nil {
		return 0, fmt.Errorf("invalid cdn seeds: %w", err)
	}
	return svc.SeedBuiltin(ctx, rules)
}

// seedNucleiTemplates removes the retired xlens-seeds namespace and counts
// the valid templates already present in the unified template root. Full
// upstream templates and the curated self-collected set share this directory;
// custom/ and community-synced content is never removed or rewritten.
func seedNucleiTemplates(templateRoot string) (int, error) {
	if strings.TrimSpace(templateRoot) == "" {
		return 0, nil
	}
	if err := os.RemoveAll(filepath.Join(templateRoot, "xlens-seeds")); err != nil {
		return 0, err
	}
	count := 0
	err := filepath.WalkDir(templateRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}
		data, err := os.ReadFile(path) // #nosec G304 -- operator-configured template root
		if err != nil {
			return err
		}
		if _, err := ParseNucleiTemplate(data); err == nil {
			count++
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	return count, err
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
	data, err := seedAssets.ReadFile("fingerprints", "fingerprints.json")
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
