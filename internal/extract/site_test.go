package extract

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMineJSParams(t *testing.T) {
	src := `
fetch("/api/orders/:id?limit=10", {method: "POST", body: JSON.stringify({name: "a", qty: 2})});
axios.post("/api/users", {user: "u", role: "admin"});
`
	cands := mineJS(src, "https://app.example.com/assets/app.js")
	require.NotEmpty(t, cands)

	byKey := map[string]Candidate{}
	for _, c := range cands {
		byKey[c.Method+" "+c.URL] = c
	}
	order := byKey["POST https://app.example.com/api/orders/:id?limit=10"]
	require.NotEmpty(t, order.URL)
	require.ElementsMatch(t, []Param{
		{Name: "limit", In: "query"},
		{Name: "id", In: "path"},
		{Name: "name", In: "body"},
		{Name: "qty", In: "body"},
	}, order.Params)

	users := byKey["POST https://app.example.com/api/users"]
	require.ElementsMatch(t, []Param{
		{Name: "user", In: "body"},
		{Name: "role", In: "body"},
	}, users.Params)
}

func TestDiscoverSiteRecordsInlineAndExternalJS(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body>
<script>fetch("/api/inline/:id?x=1", {method:"POST", body: JSON.stringify({user:"a"})})</script>
<script src="/assets/app.js"></script>
</body></html>`))
	})
	mux.HandleFunc("/assets/app.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write([]byte(`axios.post("/api/users", {name:"n"})`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	records := DiscoverSiteRecords(context.Background(), srv.Client(), []string{srv.URL}, 10)
	require.Len(t, records, 2)
	require.Equal(t, srv.URL, records[0].URL)
	require.NotEmpty(t, records[0].InlineJS)
	require.Equal(t, srv.URL+"/assets/app.js", records[1].URL)

	var cands []Candidate
	req := Request{Records: records}
	require.NoError(t, JSStaticExtractor{}.Extract(context.Background(), srv.Client(), req, func(c Candidate) error {
		cands = append(cands, c)
		return nil
	}))
	byKey := map[string]Candidate{}
	for _, c := range cands {
		byKey[c.Method+" "+c.URL] = c
	}
	require.Contains(t, byKey, "POST "+srv.URL+"/api/inline/:id?x=1")
	require.Contains(t, byKey, "POST "+srv.URL+"/api/users")
}
