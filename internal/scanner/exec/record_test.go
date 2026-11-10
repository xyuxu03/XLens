package exec

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func TestPortRecordPreservesHostnameForSNI(t *testing.T) {
	records := toRecords("port_scan", capability.PortResult{
		IP: "194.67.193.1", Host: "s.1win.com", Port: 2083, Proto: "tcp",
	})
	require.Len(t, records, 1)
	var record model.PortRecord
	require.NoError(t, json.Unmarshal(records[0], &record))
	require.Equal(t, "s.1win.com", record.Host)
	require.Equal(t, 2083, record.Port)
}
