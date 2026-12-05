package pagewatch

import (
	"crypto/sha256"
	"encoding/hex"
	"math/bits"
	"strings"
)

const (
	// maxSimilarityRunes bounds the simhash input so a multi-megabyte page
	// cannot make comparison unbounded. 200k runes is far larger than a
	// useful HTML/JS body prefix.
	maxSimilarityRunes = 200_000
	shingleSize        = 3
)

// HashBody returns the lowercase SHA-256 hex digest used as the content
// address and observation body_hash.
func HashBody(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Similarity returns a bounded [0,1] SimHash similarity. Identical non-empty
// bodies are 1; two empty bodies are 1; one empty body is 0. The algorithm is
// O(runes) and caps its input, so large pages cannot trigger O(n*m) work.
func Similarity(previous, current string) float64 {
	if previous == "" && current == "" {
		return 1
	}
	if previous == "" || current == "" {
		return 0
	}
	a := simhash64(previous)
	b := simhash64(current)
	return 1 - float64(bits.OnesCount64(a^b))/64
}

func simhash64(text string) uint64 {
	runes := []rune(text)
	if len(runes) > maxSimilarityRunes {
		runes = runes[:maxSimilarityRunes]
	}
	if len(runes) == 0 {
		return 0
	}
	n := shingleSize
	if len(runes) < n {
		n = len(runes)
	}
	var vector [64]int
	for i := 0; i+n <= len(runes); i++ {
		h := fnv64Runes(runes[i : i+n])
		for bit := 0; bit < 64; bit++ {
			if h&(uint64(1)<<uint(bit)) != 0 {
				vector[bit]++
			} else {
				vector[bit]--
			}
		}
	}
	var out uint64
	for bit := 0; bit < 64; bit++ {
		if vector[bit] > 0 {
			out |= uint64(1) << uint(bit)
		}
	}
	return out
}

func fnv64Runes(runes []rune) uint64 {
	const (
		offset64 = uint64(14695981039346656037)
		prime64  = uint64(1099511628211)
	)
	h := offset64
	for _, r := range runes {
		h ^= uint64(r)
		h *= prime64
	}
	return h
}

// NormalizeWhitespace is a small helper for callers that want stable
// comparison/diff text without reimplementing line-ending normalization.
func NormalizeWhitespace(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}
