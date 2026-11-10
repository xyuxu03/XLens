package alterx

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBoundedPermutationSamples(t *testing.T) {
	samples := []string{"z.example"}
	for i := 0; i < 100; i++ {
		samples = append(samples, fmt.Sprintf("n%03d.example.com", i))
	}
	samples = append(samples, "example.org", "example.org")
	got := boundedPermutationSamples(samples)
	require.Len(t, got, maxPermutationSamples)
	require.Contains(t, got, "example.org", "all bare roots are preserved before other samples")
	require.Equal(t, "example.org", got[0])
	require.Less(t, got[0], got[1])
}
