package extract

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// GraphQLIntrospector runs a full introspection query against /graphql on
// every webapp origin. Introspection is a privileged operation (it reveals
// the whole schema) and is policy-gated OFF by default (architecture §9).
type GraphQLIntrospector struct{}

func (GraphQLIntrospector) Name() string { return SourceGraphQL }

const introspectionQuery = `{"query":"query IntrospectionQuery { __schema { queryType { name } mutationType { name } subscriptionType { name } } }"}`

func (e GraphQLIntrospector) Extract(ctx context.Context, client *http.Client, req Request, emit func(Candidate) error) error {
	for _, origin := range req.Origins {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		endpoint := strings.TrimRight(origin, "/") + "/graphql"
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte(introspectionQuery)))
		if err != nil {
			continue
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Accept", "application/json")
		httpReq.Header.Set("User-Agent", "xlens-endpoint-extractor")
		resp, err := client.Do(httpReq)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			continue
		}
		var out struct {
			Data struct {
				Schema struct {
					QueryType        *struct{ Name string } `json:"queryType"`
					MutationType     *struct{ Name string } `json:"mutationType"`
					SubscriptionType *struct{ Name string } `json:"subscriptionType"`
				} `json:"__schema"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &out); err != nil || out.Data.Schema.QueryType == nil {
			continue
		}
		s := out.Data.Schema
		ops := []struct{ name, def string }{}
		if s.QueryType != nil {
			ops = append(ops, struct{ name, def string }{s.QueryType.Name, "query"})
		}
		if s.MutationType != nil {
			ops = append(ops, struct{ name, def string }{s.MutationType.Name, "mutation"})
		}
		if s.SubscriptionType != nil {
			ops = append(ops, struct{ name, def string }{s.SubscriptionType.Name, "subscription"})
		}
		if len(ops) == 0 {
			continue
		}
		var params []Param
		for _, op := range ops {
			params = append(params, Param{Name: op.name, In: "body", Type: op.def})
		}
		if err := emit(Candidate{
			Method:      http.MethodPost,
			URL:         endpoint,
			Params:      params,
			ContentType: "application/json",
			StatusCode:  resp.StatusCode,
			Source:      SourceGraphQL,
			Confidence:  ConfidenceAuthoritative,
			From:        endpoint,
		}); err != nil {
			return err
		}
	}
	return ctx.Err()
}
