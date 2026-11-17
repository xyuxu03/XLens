package dirs

import (
	"os"
	"runtime"
)

// PrivatePermissionIssue identifies a sensitive file readable or writable by
// group/other users. Checks never change existing file permissions.
type PrivatePermissionIssue struct {
	Path string
	Mode os.FileMode
}

// CheckPrivatePermissions reports existing regular files broader than 0600.
// Missing paths are ignored because SQLite sidecars may not exist yet.
func CheckPrivatePermissions(paths ...string) []PrivatePermissionIssue {
	if runtime.GOOS == "windows" {
		return nil
	}
	var issues []PrivatePermissionIssue
	for _, path := range paths {
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 == 0 {
			continue
		}
		issues = append(issues, PrivatePermissionIssue{Path: path, Mode: info.Mode()})
	}
	return issues
}
