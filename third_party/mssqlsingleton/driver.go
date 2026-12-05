// Package mssql deliberately has no driver-registration side effects.
//
// nuclei already brings in microsoft/go-mssqldb, which registers the "mssql"
// database/sql driver used by both nuclei and brutus. brutus also blank-imports
// this legacy module path solely for driver registration. Replacing that legacy
// path with this empty package keeps exactly one driver registration and avoids
// the startup panic "sql: Register called twice for driver mssql".
//
// This is a dependency-singleton shim, not a second MSSQL implementation. If
// brutus switches to microsoft/go-mssqldb, remove this module and its replace
// directive from the root go.mod.
package mssql
