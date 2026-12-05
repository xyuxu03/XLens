package asset

import (
	"crypto/sha256"
	"encoding/hex"
)

func ID(projectID string, typ Type, value string) string {
	h := sha256.New()
	h.Write([]byte(projectID))
	h.Write([]byte{0})
	h.Write([]byte(typ))
	h.Write([]byte{0})
	h.Write([]byte(value))
	return hex.EncodeToString(h.Sum(nil))
}

func EdgeID(projectID, srcID, dstID string, rel Relation) string {
	h := sha256.New()
	h.Write([]byte(projectID))
	h.Write([]byte{0})
	h.Write([]byte(srcID))
	h.Write([]byte{0})
	h.Write([]byte(dstID))
	h.Write([]byte{0})
	h.Write([]byte(rel))
	return hex.EncodeToString(h.Sum(nil))
}

// HashBody returns the lowercase SHA-256 hex digest of a body — the shared
// content address used by the page-watch body store and evidence blobs.
func HashBody(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
