package params

import (
	"encoding/json"
	"fmt"
)

func Decode[T any](m map[string]any) (T, error) {
	var out T
	if m == nil {
		return out, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return out, fmt.Errorf("marshal job params: %w", err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, fmt.Errorf("decode job params: %w", err)
	}
	return out, nil
}
