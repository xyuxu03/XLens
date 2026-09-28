// Observation secret masking: mirrors core/asset masking for the observation
// stream (a secret observation's SubjectValue is the secret itself and its
// attrs embed the raw match context).
package model

import "github.com/xyuxu/xlens/internal/core/asset"

// MaskedObservations returns a viewer-safe copy of in: secret observations
// get a masked SubjectValue and lose the raw "context" attr. The input is
// never mutated.
func MaskedObservations(in []*Observation) []*Observation {
	out := make([]*Observation, len(in))
	for i, o := range in {
		if o != nil && o.SubjectType == asset.TypeSecret {
			c := *o
			c.SubjectValue = asset.MaskSecretValue(o.SubjectValue)
			if len(o.Attrs) > 0 {
				attrs := make(map[string]any, len(o.Attrs))
				for k, v := range o.Attrs {
					attrs[k] = v
				}
				delete(attrs, "context")
				c.Attrs = attrs
			}
			out[i] = &c
			continue
		}
		out[i] = o
	}
	return out
}
