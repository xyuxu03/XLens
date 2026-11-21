// Package seeds loads rule-data assets (wordlists, fingerprint corpora,
// Nuclei seed templates, CDN rules) from the runtime data directory instead
// of embedding them in the binary.
//
// The data layout mirrors the previous embed.FS layout so the seeding
// logic above this package is unchanged:
//
//	<data>/seeds/
//	  dictionaries/        # *.txt wordlists (subdomain brute, fuzz paths, ...)
//	  nuclei/              # *.yaml Nuclei seed templates
//	  fingerprints.json    # hand-picked fingerprint seeds
//	  cdn.json             # CDN provider suffix rules
//	  webapp.json           # ARL web fingerprint corpus
//	  fscan.json            # normalized fscan fingerprint corpus
//	  words.txt             # subdomain brute wordlist (discovery)
//	  wordlist.txt          # fuzz path wordlist (httpfuzz)
//
// Missing files degrade to empty data sets (logged once at boot) rather than
// crashing the process: a fresh binary without the data directory still
// boots, it just runs with no built-in rules until the operator installs the
// seed bundle or syncs from the console.
package seeds

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// Loader resolves seed asset paths under a data directory.
type Loader struct {
	root string
	once sync.Once
	log  *slog.Logger
}

// New returns a loader rooted at <dataDir>/seeds.
func New(dataDir string, log *slog.Logger) *Loader {
	if log == nil {
		log = slog.Default()
	}
	return &Loader{root: filepath.Join(dataDir, "seeds"), log: log}
}

// Root returns the seeds root directory.
func (l *Loader) Root() string { return l.root }

// Path joins relative segments under the seeds root.
func (l *Loader) Path(parts ...string) string {
	return filepath.Join(append([]string{l.root}, parts...)...)
}

// ReadFile reads a seed asset, returning nil + a logged warning when missing.
// Callers treat nil as "no seed data, skip" — the process keeps booting.
func (l *Loader) ReadFile(parts ...string) ([]byte, error) {
	l.once.Do(l.checkRoot)
	path := l.Path(parts...)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			l.log.Warn("seeds: asset missing (degraded: empty data set)", "path", path)
			return nil, nil
		}
		return nil, err
	}
	return data, nil
}

// ReadDir lists a seed directory, returning nil when missing.
func (l *Loader) ReadDir(parts ...string) ([]os.DirEntry, error) {
	l.once.Do(l.checkRoot)
	path := l.Path(parts...)
	entries, err := os.ReadDir(path)
	if err != nil {
		if os.IsNotExist(err) {
			l.log.Warn("seeds: directory missing (degraded: empty data set)", "path", path)
			return nil, nil
		}
		return nil, err
	}
	return entries, nil
}

// checkRoot warns once if the seeds root is entirely missing — usually a
// sign the operator deployed the bare binary without the data bundle.
func (l *Loader) checkRoot() {
	if _, err := os.Stat(l.root); err != nil {
		l.log.Warn("seeds: root directory missing (degraded: no built-in rule assets)",
			"path", l.root, "hint", "install the seed bundle or sync from the console")
	}
}
