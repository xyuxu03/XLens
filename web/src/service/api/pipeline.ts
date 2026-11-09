import { getAuthorization } from '../request/shared';
import { request, xlensBaseURL } from '../request';

/** list user-defined pipelines (GET /pipelines/custom, ?project_id=) */
export function fetchListCustomPipelines(params?: { project_id?: string }) {
  return request<Api.Pipeline.Detail[]>({ url: '/pipelines/custom', params });
}

/** get a custom pipeline with its compiled form (by name/id/seq) */
export function fetchGetCustomPipeline(ref: string) {
  return request<Api.Pipeline.Detail>({ url: `/pipelines/custom/${encodeURIComponent(ref)}` });
}

/** create a custom pipeline */
export function fetchCreateCustomPipeline(data: Api.Pipeline.Request) {
  return request<Api.Pipeline.Detail>({ url: '/pipelines/custom', method: 'post', data });
}

/** update a custom pipeline */
export function fetchUpdateCustomPipeline(ref: string, data: Api.Pipeline.Request) {
  return request<Api.Pipeline.Detail>({ url: `/pipelines/custom/${encodeURIComponent(ref)}`, method: 'put', data });
}

/** delete a custom pipeline */
export function fetchDeleteCustomPipeline(ref: string) {
  return request<{ deleted: boolean }>({ url: `/pipelines/custom/${encodeURIComponent(ref)}`, method: 'delete' });
}

/** dry-compile a pipeline spec (no persistence) */
export function fetchValidatePipeline(spec: Api.Pipeline.Spec) {
  return request<Api.Pipeline.CompileResult>({ url: '/pipelines/validate', method: 'post', data: { spec } });
}

/** list registered stage-edge converters (GET /converters) */
export function fetchListConverters() {
  return request<Api.Pipeline.ConvertersResponse>({ url: '/converters' });
}

/** export a pipeline as YAML (GET /pipelines/custom/:ref/export) */
export async function fetchExportPipelineYAML(ref: string): Promise<string> {
  // The endpoint returns text/yaml; the shared request wrapper is JSON-only,
  // so fetch it directly with the same bearer token.
  const res = await fetch(`${xlensBaseURL}/pipelines/custom/${encodeURIComponent(ref)}/export`, {
    headers: { Authorization: getAuthorization() ?? '' }
  });
  if (!res.ok) {
    throw new Error(await res.text());
  }
  return res.text();
}

/** import a pipeline from raw YAML (POST /pipelines/import, text/yaml body) */
export async function fetchImportPipeline(yaml: string): Promise<void> {
  const res = await fetch(`${xlensBaseURL}/pipelines/import`, {
    method: 'POST',
    headers: { Authorization: getAuthorization() ?? '', 'Content-Type': 'application/yaml' },
    body: yaml
  });
  if (!res.ok) {
    throw new Error(await res.text());
  }
}
