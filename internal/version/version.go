// Package version holds the build stamp. The value is injected at link time
// by the Makefile LDFLAGS (`git describe` → tag or short SHA); a plain
// `go build` keeps "dev".
//
// The variable lives outside package main because the go1.27 linker no
// longer resolves `-X <importpath>.<var>` for main-package symbols — the
// full import path form only works for regular packages.
package version

var Version = "dev"
