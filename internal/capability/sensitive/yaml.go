package sensitive

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// CustomDetectorDoc is the YAML shape of one custom detector document.
//
// Field names follow the upstream TruffleHog custom-detectors schema
// (name/keywords/regex.secret) so operators can port their existing files
// directly. The verify block is accepted and deliberately never executed:
// this engine performs no outbound calls, and active secret verification
// against third parties stays out of scope by design (see package doc).
//
// XLens extensions:
//
//	severity     info|low|medium|high|critical (default medium)
//	value_group  0=whole match, n=capture group, -1=last non-empty (default 0)
//	description  operator-facing sentence
//	enabled      false ships the rule disabled
type CustomDetectorDoc struct {
	Name        string   `yaml:"name"`
	Keywords    []string `yaml:"keywords"`
	Severity    string   `yaml:"severity"`
	Description string   `yaml:"description"`
	ValueGroup  *int     `yaml:"value_group"`
	Enabled     *bool    `yaml:"enabled"`
	Regex       struct {
		Secret string `yaml:"secret"`
	} `yaml:"regex"`
	// Verify is parsed only; running verification would send candidate
	// secrets to arbitrary endpoints, which this engine never does.
	Verify struct {
		Endpoint     string `yaml:"endpoint"`
		Unsafe       bool   `yaml:"unsafe"`
		SuccessCodes []int  `yaml:"success_codes"`
	} `yaml:"verify"`
}

// LoadYAMLDetectors parses one or more YAML documents (--- separated) into
// rule specs. Unknown fields are rejected — a typo'd key that silently
// dropped an operator's severity or regex would be a security bug here, not
// a convenience.
func LoadYAMLDetectors(data []byte) ([]RuleSpec, error) {
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	var specs []RuleSpec
	seen := map[string]bool{}
	for {
		var doc CustomDetectorDoc
		err := dec.Decode(&doc)
		if err != nil {
			if err.Error() == "EOF" || strings.TrimSpace(err.Error()) == "EOF" {
				break
			}
			// yaml.v3 reports io.EOF as an unexported sentinel; catch both.
			if strings.HasSuffix(err.Error(), "EOF") {
				break
			}
			return nil, fmt.Errorf("custom detector yaml: %w", err)
		}
		spec, err := detectorDocToRule(doc)
		if err != nil {
			return nil, err
		}
		if seen[spec.ID] {
			return nil, fmt.Errorf("custom detector yaml: duplicate detector name %q", spec.ID)
		}
		seen[spec.ID] = true
		specs = append(specs, spec)
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("custom detector yaml: no detectors found")
	}
	return specs, nil
}

// detectorDocToRule normalizes and pre-validates one document into a
// RuleSpec. Detector names are lowercased and space-like separators folded
// so they match the rule id charset. Severity, regex compilability and the
// empty-string-match trap are checked at load time — an operator importing
// a broken YAML file gets the error there, not at the first scan.
// (Engine-side limits like pattern size are enforced again by NewEngine.)
func detectorDocToRule(doc CustomDetectorDoc) (RuleSpec, error) {
	name := strings.TrimSpace(doc.Name)
	if name == "" {
		return RuleSpec{}, fmt.Errorf("custom detector yaml: detector name is required")
	}
	id := strings.ToLower(name)
	id = strings.NewReplacer(" ", "-", "\t", "-", "/", "-", ":", "-").Replace(id)
	if !ruleIDPattern.MatchString(id) {
		return RuleSpec{}, fmt.Errorf("custom detector yaml: detector name %q folds to invalid rule id %q", name, id)
	}
	pattern := doc.Regex.Secret
	if strings.TrimSpace(pattern) == "" {
		return RuleSpec{}, fmt.Errorf("custom detector yaml: detector %q is missing regex.secret", name)
	}
	if _, err := regexpCompileCheck(pattern); err != nil {
		return RuleSpec{}, fmt.Errorf("custom detector yaml: detector %q: %w", name, err)
	}
	severity := strings.TrimSpace(doc.Severity)
	if severity == "" {
		severity = string(DefaultSeverity)
	}
	if !ValidSeverity(severity) {
		return RuleSpec{}, fmt.Errorf("custom detector yaml: detector %q: invalid severity %q (want info|low|medium|high|critical)", name, severity)
	}
	spec := RuleSpec{
		ID:          id,
		Name:        name,
		Pattern:     pattern,
		Keywords:    doc.Keywords,
		Severity:    severity,
		Description: doc.Description,
		Enabled:     doc.Enabled,
	}
	if doc.ValueGroup != nil {
		spec.ValueGroup = *doc.ValueGroup
	}
	// value_group stays 0 (whole match) when unset: patterns without
	// capture groups still work that way.
	return spec, nil
}

// regexpCompileCheck compiles a pattern and rejects empty-string matches —
// the two load-time checks that need no engine limits.
func regexpCompileCheck(pattern string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("pattern: %w", err)
	}
	if re.MatchString("") {
		return nil, fmt.Errorf("pattern can match the empty string")
	}
	return re, nil
}
