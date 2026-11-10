package icp

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLiveMIIT(t *testing.T) {
	if os.Getenv("ICP_LIVE") != "1" {
		t.Skip("set ICP_LIVE=1 to query MIIT")
	}
	c, err := New(Config{Interval: 2700 * time.Millisecond, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	res, err := c.Query(ctx, "miit.gov.cn")
	if err != nil {
		t.Fatalf("live query: %v", err)
	}
	t.Logf("total=%d records=%+v", res.Total, res.Records)
}
