// Package rulesdata loads rule-data assets (fingerprint corpus, wordlists,
// Nuclei seed templates, CDN rules) from the runtime data directory instead
// of embedding them in the binary.
//
// The data layout under <data>/ mirrors the release package and uses four
// asset categories directly under the data directory:
//
//	<data>/
//	  fingerprints/          # fingerprint corpora
//	    webapp.json          #   unified fingerprint corpus (ARL+fscan merged)
//	    fingerprints.json    #   hand-picked fingerprint seeds
//	  cdn/                   # CDN rules
//	    cdn.json             #   CDN provider suffix rules
//	  nuclei/                # full upstream + curated templates (recursive)
//	  dicts/                 # wordlists
//	    brute-words.txt      #   subdomain brute wordlist
//	    fuzz-paths.txt       #   fuzz path wordlist
//	    dictionaries/        #   username/password/directory dictionaries (*.txt)
//
// Missing files degrade to empty data sets (logged once at boot) rather than
// crashing the process: a fresh binary without the data directory still
// boots, it just runs with no built-in rules until the operator installs the
// rule bundle or syncs from the console.
package rulesdata

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// Loader resolves rule-data asset paths under a data directory.
type Loader struct {
	root string
	once sync.Once
	log  *slog.Logger
}

// New returns a loader rooted at the data directory itself; the four asset
// categories (fingerprints/, cdn/, nuclei/, dicts/) live directly under it.
func New(dataDir string, log *slog.Logger) *Loader {
	if log == nil {
		log = slog.Default()
	}
	return &Loader{root: dataDir, log: log}
}

// Root returns the rules root directory.
func (l *Loader) Root() string { return l.root }

// Path joins relative segments under the rules root.
func (l *Loader) Path(parts ...string) string {
	return filepath.Join(append([]string{l.root}, parts...)...)
}

// ReadFile reads a rule-data asset, returning nil + a logged warning when
// missing. Callers treat nil as "no data, skip" — the process keeps booting.
func (l *Loader) ReadFile(parts ...string) ([]byte, error) {
	l.once.Do(l.checkRoot)
	path := l.Path(parts...)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			l.log.Warn("rules: asset missing (degraded: empty data set)", "path", path)
			return nil, nil
		}
		return nil, err
	}
	return data, nil
}

// ReadDir lists a rule-data directory, returning nil when missing.
func (l *Loader) ReadDir(parts ...string) ([]os.DirEntry, error) {
	l.once.Do(l.checkRoot)
	path := l.Path(parts...)
	entries, err := os.ReadDir(path)
	if err != nil {
		if os.IsNotExist(err) {
			l.log.Warn("rules: directory missing (degraded: empty data set)", "path", path)
			return nil, nil
		}
		return nil, err
	}
	return entries, nil
}

// checkRoot warns once if the rules root is entirely missing — usually a
// sign the operator deployed the bare binary without the data bundle.
func (l *Loader) checkRoot() {
	if _, err := os.Stat(l.root); err != nil {
		l.log.Warn("rules: root directory missing (degraded: no built-in rule assets)",
			"path", l.root, "hint", "install the rule bundle or sync from the console")
	}
}
