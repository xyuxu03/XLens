//go:build !linux

package platform

// Disk availability is optional on non-Linux platforms. Keeping the platform
// call isolated makes the service cross-compile without a CGO/sys dependency.
func systemDiskAvailable(string) (uint64, bool) { return 0, false }
