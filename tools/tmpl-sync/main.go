package main

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type manifest struct {
	Version       string    `json:"version"`
	SyncedAt      time.Time `json:"synced_at"`
	TemplateCount int       `json:"template_count"`
	ChecksumFile  string    `json:"checksum_file_sha256"`
	Ignored       int       `json:"ignored_entries"`
}

func main() {
	source := flag.String("source", "", "nuclei-templates source directory")
	target := flag.String("target", "", "target directory for synced templates")
	version := flag.String("version", "unknown", "pinned version label written to manifest")
	flag.Parse()
	if *source == "" || *target == "" {
		fmt.Fprintln(os.Stderr, "usage: tmpl-sync --source <dir> --target <dir> [--version vX.Y.Z]")
		os.Exit(2)
	}
	if err := run(*source, *target, *version); err != nil {
		fmt.Fprintln(os.Stderr, "tmpl-sync:", err)
		os.Exit(1)
	}
}

func run(source, target, version string) error {
	checkPath := filepath.Join(source, "templates-checksum.txt")
	entries, err := parseChecksums(checkPath)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("no checksum entries found in %s", checkPath)
	}
	if err := os.MkdirAll(target, 0o750); err != nil {
		return err
	}

	copied, skipped, missing := 0, 0, 0
	for rel, sum := range entries {
		src := filepath.Join(source, rel)
		dst := filepath.Join(target, rel)
		data, err := os.ReadFile(src)
		if err != nil {
			missing++
			continue
		}
		actual := fmt.Sprintf("%x", sha1.Sum(data))
		if actual != sum {
			return fmt.Errorf("checksum mismatch for %s: want %s got %s", rel, sum, actual)
		}
		if same, err := fileEquals(dst, data); err == nil && same {
			skipped++
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
		copied++
	}

	ignored := 0
	for _, aux := range []string{".nuclei-ignore", "cves.json"} {
		data, err := os.ReadFile(filepath.Join(source, aux))
		if err != nil {
			continue
		}
		ignored++
		if err := os.WriteFile(filepath.Join(target, aux), data, 0o644); err != nil {
			return err
		}
	}

	checkData, err := os.ReadFile(checkPath)
	if err != nil {
		return err
	}
	m := manifest{
		Version:       version,
		SyncedAt:      time.Now().UTC(),
		TemplateCount: copied + skipped,
		ChecksumFile:  hex.EncodeToString(sum256(checkData)),
		Ignored:       ignored,
	}
	mb, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(target, "manifest.json"), append(mb, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("tmpl-sync: version=%s templates=%d copied=%d skipped=%d missing=%d aux=%d\n",
		version, m.TemplateCount, copied, skipped, missing, ignored)
	if missing > 0 {
		fmt.Printf("tmpl-sync: warning: %d checksum entries had no source file\n", missing)
	}
	return nil
}

func parseChecksums(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read checksum file: %w", err)
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rel, sum string
		if i := strings.Index(line, ":"); i > 0 {
			rel, sum = strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
		} else if parts := strings.Fields(line); len(parts) == 2 {
			sum, rel = parts[0], parts[1]
		} else {
			continue
		}
		if len(sum) != 40 {
			continue
		}
		if !strings.HasSuffix(rel, ".yaml") && !strings.HasSuffix(rel, ".yml") {
			continue
		}
		out[rel] = sum
	}
	return out, nil
}

func fileEquals(path string, want []byte) (bool, error) {
	got, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	return string(got) == string(want), nil
}

func sum256(data []byte) []byte {
	h := sha256.Sum256(data)
	return h[:]
}

var _ = io.Discard
