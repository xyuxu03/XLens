package brutusx_test

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	// Link both adapters that carry an "mssql" database/sql driver: nuclei
	// via microsoft/go-mssqldb, brutus via the third_party/mssqlsingleton
	// shim (an empty stand-in for denisenkom/go-mssqldb).
	_ "github.com/xyuxu/xlens/internal/adapter/brutusx"
	_ "github.com/xyuxu/xlens/internal/adapter/nuclei"
)

// TestMssqlDriverRegisteredOnce guards the mssql driver singleton invariant:
// brutus (denisenkom/go-mssqldb, replaced by third_party/mssqlsingleton) and
// nuclei (microsoft/go-mssqldb) both link an mssql driver, and database/sql
// panics on duplicate registration ("sql: Register called twice for driver
// mssql"). Linking both adapters must leave exactly one registration.
func TestMssqlDriverRegisteredOnce(t *testing.T) {
	count := 0
	for _, name := range sql.Drivers() {
		if name == "mssql" {
			count++
		}
	}
	require.Equal(t, 1, count, "exactly one mssql driver may be registered")
}
