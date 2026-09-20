package target

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		raw  string
		want model.TargetType
	}{
		{"example.com", model.TargetDomain},
		{"Example.COM.", model.TargetDomain},
		{"example.co.uk", model.TargetDomain},
		{"www.example.com", model.TargetSubdomain},
		{"a.b.example.co.uk", model.TargetSubdomain},
		{"1.2.3.4", model.TargetIP},
		{"2001:db8::1", model.TargetIP},
		{"10.0.0.0/8", model.TargetCIDR},
		{"2001:db8::/32", model.TargetCIDR},
		{"1.1.1.1-1.1.1.254", model.TargetIPRange},
		{"AS15169", model.TargetASN},
		{"as15169", model.TargetASN},
		{"https://example.com/x?y=1", model.TargetURL},
		{"http://1.2.3.4:8080/", model.TargetURL},
	}
	for _, c := range cases {
		got, err := Classify(c.raw)
		require.NoError(t, err, c.raw)
		require.Equal(t, c.want, got, c.raw)
	}
}

func TestClassifyInvalid(t *testing.T) {
	bad := []string{"", "   ", "foo bar", "999.999.999.999", "10.0.0.0/33", "AS", "ASabc"}
	for _, raw := range bad {
		_, err := Classify(raw)
		require.Error(t, err, raw)
	}
}

func TestNormalizeValues(t *testing.T) {
	cases := []struct {
		typ  model.TargetType
		raw  string
		want string
	}{
		{model.TargetDomain, "Example.COM.", "example.com"},
		{model.TargetIP, " 8.8.8.8 ", "8.8.8.8"},
		{model.TargetIP, "::ffff:8.8.8.8", "8.8.8.8"},
		{model.TargetCIDR, "10.0.0.5/24", "10.0.0.0/24"},
		{model.TargetASN, "as15169", "AS15169"},
		{model.TargetURL, "HTTP://Example.COM:80/a", "http://example.com/a"},
		{model.TargetIPRange, " 1.1.1.1 - 1.1.1.10 ", "1.1.1.1-1.1.1.10"},
	}
	for _, c := range cases {
		got, err := Normalize(c.typ, c.raw)
		require.NoError(t, err, c.raw)
		require.Equal(t, c.want, got)
	}
}

func TestParseRangeErrors(t *testing.T) {
	bad := []string{
		"1.1.1.10-1.1.1.1",        // reversed
		"1.1.1.1-2001:db8::1",     // mixed family
		"1.1.1.1",                 // missing end
		"1.1.1.1-999.999.999.999", // bad end
	}
	for _, raw := range bad {
		_, _, err := ParseRange(raw)
		require.Error(t, err, raw)
	}
}

func TestParseDedupesAndPreservesOrder(t *testing.T) {
	targets, skipped := Parse([]string{
		"example.com",
		"EXAMPLE.com.",
		"www.example.com",
		"example.com",
		"1.2.3.4",
		"not a target",
		"1.2.3.4",
	})
	require.Len(t, targets, 3)
	require.Len(t, skipped, 1)
	require.Equal(t, model.TargetDomain, targets[0].Type)
	require.Equal(t, "example.com", targets[0].Value)
	require.Equal(t, 0, targets[0].Seq)
	require.Equal(t, model.TargetSubdomain, targets[1].Type)
	require.Equal(t, model.TargetIP, targets[2].Type)
	require.Equal(t, 2, targets[2].Seq)
	require.Equal(t, model.TargetStatePending, targets[0].State)
}

func TestParseFile(t *testing.T) {
	in := "example.com\n\nwww.example.com\nEXAMPLE.com.\nbad target !!\n1.2.3.4\n"
	targets, skipped, err := ParseFile(strings.NewReader(in))
	require.NoError(t, err)
	require.Len(t, targets, 3)
	require.Len(t, skipped, 1)
	require.Equal(t, "example.com", targets[0].Value)
	require.Equal(t, "www.example.com", targets[1].Value)
	require.Equal(t, "1.2.3.4", targets[2].Value)
}
