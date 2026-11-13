package service_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func newPipelineSvc(st *storage.Store) *rules.PipelineService {
	return rules.NewPipelineService(st, st, servicetest.QuietLog())
}

func TestPipelineCRUDValidateAndYAML(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	ps := newPipelineSvc(st)

	spec := json.RawMessage(`{"schema_version":1,"name":"my-recon","stages":[
	  {"name":"subs","capability":"subdomain","inputs":[{"from":"target_set"}]},
	  {"name":"dns","capability":"resolve","inputs":[{"from":"subs"}]}]}`)
	detail, err := ps.Create(ctx, rules.PipelineRequest{Spec: spec})
	require.NoError(t, err)
	require.Equal(t, "my-recon", detail.Pipeline.Name)
	require.True(t, detail.Compiled.OK(), "%+v", detail.Compiled.Diagnostics)
	require.Equal(t, "subdomain_records_to_resolve_names", detail.Compiled.Template.Stages[1].Inputs[0].Convert)

	// Resolve by public seq and by name.
	bySeq, err := ps.Resolve(ctx, strconv.Itoa(detail.Pipeline.Seq))
	require.NoError(t, err)
	require.Equal(t, detail.Pipeline.ID, bySeq.ID)
	byName, err := ps.Resolve(ctx, "my-recon")
	require.NoError(t, err)
	require.Equal(t, detail.Pipeline.ID, byName.ID)

	// Update bumps the version.
	upd, err := ps.Update(ctx, "my-recon", rules.PipelineRequest{Spec: json.RawMessage(
		`{"schema_version":1,"name":"my-recon","stages":[{"name":"http","capability":"http_probe","inputs":[{"from":"target_set"}]}]}`)})
	require.NoError(t, err)
	require.Equal(t, 2, upd.Pipeline.Version)

	// Reserved names: built-in template and discovery strategy.
	_, err = ps.Create(ctx, rules.PipelineRequest{Spec: json.RawMessage(
		`{"name":"dns","stages":[{"name":"r","capability":"resolve","inputs":[{"from":"target_set"}]}]}`)})
	require.Error(t, err)
	_, err = ps.Create(ctx, rules.PipelineRequest{Spec: json.RawMessage(
		`{"name":"web","stages":[{"name":"r","capability":"resolve","inputs":[{"from":"target_set"}]}]}`)})
	require.Error(t, err)

	// Non-compiling specs are rejected at write time.
	_, err = ps.Create(ctx, rules.PipelineRequest{Spec: json.RawMessage(
		`{"name":"bad","stages":[{"name":"x","capability":"nope","inputs":[{"from":"target_set"}]}]}`)})
	require.Error(t, err)

	// Validate (no persistence).
	res, err := ps.ValidateSpec([]byte(`{"name":"probe","stages":[{"name":"h","capability":"http_probe","inputs":[{"from":"target_set"}]}]}`))
	require.NoError(t, err)
	require.True(t, res.OK())

	// YAML export/import round-trip.
	yamlBytes, err := ps.ExportYAML(ctx, "my-recon")
	require.NoError(t, err)
	require.Contains(t, string(yamlBytes), "http")
	_, err = ps.ImportYAML(ctx, yamlBytes)
	require.Error(t, err, "duplicate name must conflict")
	require.NoError(t, ps.Delete(ctx, "my-recon"))
	imp, err := ps.ImportYAML(ctx, yamlBytes)
	require.NoError(t, err)
	require.Equal(t, "my-recon", imp.Pipeline.Name)

	list, err := ps.List(ctx, "")
	require.NoError(t, err)
	require.Len(t, list, 1)
}

func TestCustomPipelineScanUsesSpecSnapshot(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	ps := newPipelineSvc(st)

	_, err := ps.Create(ctx, rules.PipelineRequest{Spec: json.RawMessage(
		`{"schema_version":1,"name":"mini","stages":[{"name":"dns","capability":"resolve","inputs":[{"from":"target_set"}]}]}`)})
	require.NoError(t, err)

	scanSvc := servicetest.NewScanSvc(st).WithPipelines(ps)
	res, err := scanSvc.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Pipeline: "mini", Targets: []string{"example.com"},
	})
	require.NoError(t, err)
	require.Equal(t, "mini", res.Scan.Pipeline)
	require.NotEmpty(t, res.Scan.Spec, "spec snapshot must be stamped on the scan")

	stages, err := st.ListStages(ctx, res.Scan.ID)
	require.NoError(t, err)
	require.Len(t, stages, 1)
	require.Equal(t, "dns", stages[0].Name)
}
