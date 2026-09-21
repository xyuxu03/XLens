// respack packs a nuclei-templates directory into the gzip tarball embedded
// by internal/resources (assets/templates.tar.gz). Used by `make release`.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

func main() {
	src := flag.String("src", "", "source templates directory")
	dst := flag.String("dst", "internal/resources/assets/templates.tar.gz", "output tarball")
	flag.Parse()
	if *src == "" {
		fmt.Fprintln(os.Stderr, "usage: respack --src <templates-dir> [--dst out.tar.gz]")
		os.Exit(2)
	}
	if err := pack(*src, *dst); err != nil {
		fmt.Fprintln(os.Stderr, "respack:", err)
		os.Exit(1)
	}
}

func pack(src, dst string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	h := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(f, h))
	tw := tar.NewWriter(gz)

	count := 0
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = rel
		hdr.Mode = 0o644
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, in)
		_ = in.Close()
		if err != nil {
			return err
		}
		count++
		return nil
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	st, err := os.Stat(dst)
	if err != nil {
		return err
	}
	fmt.Printf("packed %d files -> %s (%.1f MB, version %s)\n",
		count, dst, float64(st.Size())/1024/1024, hex.EncodeToString(h.Sum(nil))[:8])
	return nil
}
