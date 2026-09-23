package pipeline

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func compileJSON(t *testing.T, s string) CompileResult {
	t.Helper()
	spec, err := DecodeSpecJSON([]byte(s))
	require.NoError(t, err)
	return Compile(spec)
}

func codes(res CompileResult) []string {
	out := make([]string, 0, len(res.Diagnostics))
	for _, d := range res.Diagnostics {
		out = append(out, d.Code)
	}
	return out
}

func TestCompileValidSpecWithInference(t *testing.T) {
	res := compileJSON(t, `{
	  "schema_version": 1,
	  "name": "recon",
	  "stages": [
	    {"name": "subs", "capability": "subdomain", "inputs": [{"from": "target_set"}]},
	    {"name": "dns",  "capability": "resolve",   "inputs": [{"from": "subs"}]},
	    {"name": "http", "capability": "http_probe","inputs": [{"from": "dns"}]},
	    {"name": "vuln", "capability": "vuln_scan", "inputs": [{"from": "http"}],
	     "options": {"tags": ["unauth"], "severities": ["critical"]}}
	  ]
	}`)
	require.True(t, res.OK(), "diagnostics: %+v", res.Diagnostics)
	require.Len(t, res.Template.Stages, 4)
	// Auto-inferred converters on kind mismatches.
	require.Equal(t, "subdomain_records_to_resolve_names", res.Template.Stages[1].Inputs[0].Convert)
	require.Equal(t, "resolve_records_to_probe_targets", res.Template.Stages[2].Inputs[0].Convert)
	require.Equal(t, "probe_records_to_vuln_targets", res.Template.Stages[3].Inputs[0].Convert)
}

func TestCompileUnknownCapabilityHasCandidates(t *testing.T) {
	res := compileJSON(t, `{"schema_version":1,"name":"x","stages":[
	  {"name":"a","capability":"subdomainx","inputs":[{"from":"target_set"}]}]}`)
	require.False(t, res.OK())
	require.Contains(t, codes(res), "capability")
	require.Contains(t, res.Diagnostics[0].Candidates, "subdomain")
}

func TestCompileUnknownOptionHasCandidates(t *testing.T) {
	res := compileJSON(t, `{"schema_version":1,"name":"x","stages":[
	  {"name":"a","capability":"http_probe","inputs":[{"from":"target_set"}],
	   "options":{"tech_detect":true,"teck_detect":true}}]}`)
	require.False(t, res.OK())
	var found bool
	for _, d := range res.Diagnostics {
		if d.Code == "unknown_option" {
			found = true
			require.Contains(t, d.Candidates, "tech_detect")
		}
	}
	require.True(t, found, "expected unknown_option diagnostic: %+v", res.Diagnostics)
}

func TestCompileOptionTypeMismatch(t *testing.T) {
	res := compileJSON(t, `{"schema_version":1,"name":"x","stages":[
	  {"name":"a","capability":"crawl","inputs":[{"from":"target_set"}],
	   "options":{"depth":"deep"}}]}`)
	require.False(t, res.OK())
	require.Contains(t, codes(res), "option_type")
}

func TestCompilePrivilegedOptionRejected(t *testing.T) {
	// http.proxy would let a spec override egress; graphql is privileged.
	res := compileJSON(t, `{"schema_version":1,"name":"x","stages":[
	  {"name":"a","capability":"http_probe","inputs":[{"from":"target_set"}],
	   "options":{"proxy":"http://evil:8080"}}]}`)
	require.False(t, res.OK())
	require.Contains(t, codes(res), "unknown_option")
}

func TestCompileExplicitConverterMismatch(t *testing.T) {
	res := compileJSON(t, `{"schema_version":1,"name":"x","stages":[
	  {"name":"subs","capability":"subdomain","inputs":[{"from":"target_set"}]},
	  {"name":"dns","capability":"resolve","inputs":[{"from":"subs","convert":"targets_to_resolve_names"}]}]}`)
	require.False(t, res.OK())
	var d Diagnostic
	for _, x := range res.Diagnostics {
		if x.Code == "converter" {
			d = x
		}
	}
	require.Equal(t, "converter", d.Code)
	require.Contains(t, d.Candidates, "subdomain_records_to_resolve_names")
}

func TestCompileParamSubstitution(t *testing.T) {
	res := compileJSON(t, `{"schema_version":1,"name":"x",
	  "parameters":[{"name":"depth","type":"number","default":3,"min":0,"max":5}],
	  "stages":[{"name":"c","capability":"crawl","inputs":[{"from":"target_set"}],
	    "options":{"depth":"${{depth}}"}}]}`)
	require.True(t, res.OK(), "%+v", res.Diagnostics)
	require.Equal(t, float64(3), res.Template.Stages[0].Options["depth"])

	withVar := compileJSON(t, `{"schema_version":1,"name":"x",
	  "parameters":[{"name":"depth","type":"number","default":3,"min":0,"max":5}],
	  "vars":{"depth":5},
	  "stages":[{"name":"c","capability":"crawl","inputs":[{"from":"target_set"}],
	    "options":{"depth":"${{depth}}"}}]}`)
	require.True(t, withVar.OK(), "%+v", withVar.Diagnostics)
	require.Equal(t, float64(5), withVar.Template.Stages[0].Options["depth"])
}

func TestCompileParamRangeAndUnknownRef(t *testing.T) {
	bad := compileJSON(t, `{"schema_version":1,"name":"x",
	  "parameters":[{"name":"depth","type":"number","default":3,"max":5}],
	  "vars":{"depth":9},
	  "stages":[{"name":"c","capability":"crawl","inputs":[{"from":"target_set"}]}]}`)
	require.False(t, bad.OK())
	require.Contains(t, codes(bad), "param_range")

	unknown := compileJSON(t, `{"schema_version":1,"name":"x","stages":[
	  {"name":"c","capability":"crawl","inputs":[{"from":"target_set"}],
	   "options":{"depth":"${{nope}}"}}]}`)
	require.False(t, unknown.OK())
	require.Contains(t, codes(unknown), "param")
}

func TestCompileSchemaVersionAndOnFailure(t *testing.T) {
	badVer := compileJSON(t, `{"schema_version":99,"name":"x","stages":[
	  {"name":"a","capability":"subdomain","inputs":[{"from":"target_set"}]}]}`)
	require.False(t, badVer.OK())
	require.Contains(t, codes(badVer), "schema_version")

	badOF := compileJSON(t, `{"schema_version":1,"name":"x","stages":[
	  {"name":"a","capability":"subdomain","inputs":[{"from":"target_set"}],"on_failure":"explode"}]}`)
	require.False(t, badOF.OK())
	require.Contains(t, codes(badOF), "on_failure")
}

func TestCompileRejectsNonUpstreamEdge(t *testing.T) {
	res := compileJSON(t, `{"schema_version":1,"name":"x","stages":[
	  {"name":"dns","capability":"resolve","inputs":[{"from":"subs"}]},
	  {"name":"subs","capability":"subdomain","inputs":[{"from":"target_set"}]}]}`)
	require.False(t, res.OK())
}

func TestDecodeSpecYAMLStrict(t *testing.T) {
	spec, err := DecodeSpecYAML([]byte(`
schema_version: 1
name: y
stages:
  - name: s
    capability: subdomain
    inputs:
      - from: target_set
`))
	require.NoError(t, err)
	require.Equal(t, "y", spec.Name)

	_, err = DecodeSpecYAML([]byte("schema_version: 1\nname: y\nbogus: 1\nstages: []\n"))
	require.Error(t, err, "unknown fields must be rejected")
}

func TestCompileJSONStrictUnknownField(t *testing.T) {
	_, err := DecodeSpecJSON([]byte(`{"name":"x","nope":1,"stages":[]}`))
	require.Error(t, err)
}

func TestConvertersForAndOptionNames(t *testing.T) {
	require.Contains(t, ConvertersFor(InputSubdomainRecords, InputResolveNames), "subdomain_records_to_resolve_names")
	require.Contains(t, OptionNames("http_probe"), "tech_detect")
	require.NotContains(t, OptionNames("http_probe"), "proxy")
}
