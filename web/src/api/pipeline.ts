import { authFetchBlob } from './auth-fetch'
import { apiUrl } from './base-url'
import { request } from './http'

/** List custom pipelines (GET /pipelines/custom, ?project_id=). */
export function fetchListCustomPipelines(params?: { project_id?: string }) {
  return request<Api.Pipeline.Detail[]>({
    url: '/pipelines/custom',
    params,
  })
}

export function fetchGetCustomPipeline(
  ref: string,
  params?: { project_id?: string }
) {
  return request<Api.Pipeline.Detail>({
    url: `/pipelines/custom/${encodeURIComponent(ref)}`,
    params,
  })
}

export function fetchCreateCustomPipeline(data: Api.Pipeline.Request) {
  return request<Api.Pipeline.Detail>({
    url: '/pipelines/custom',
    method: 'post',
    data,
  })
}

export function fetchUpdateCustomPipeline(
  ref: string,
  data: Api.Pipeline.Request
) {
  return request<Api.Pipeline.Detail>({
    url: `/pipelines/custom/${encodeURIComponent(ref)}`,
    method: 'put',
    data,
  })
}

export function fetchDeleteCustomPipeline(ref: string) {
  return request<{ deleted: boolean }>({
    url: `/pipelines/custom/${encodeURIComponent(ref)}`,
    method: 'delete',
  })
}

/** Portable YAML export of one stored pipeline. */
export function fetchExportCustomPipeline(ref: string) {
  return authFetchBlob(
    apiUrl(`/pipelines/custom/${encodeURIComponent(ref)}/export`)
  )
}

/** Compile a draft spec without persisting (POST /pipelines/validate). */
export function fetchValidatePipeline(data: Api.Pipeline.Request) {
  return request<Api.Pipeline.CompileResult>({
    url: '/pipelines/validate',
    method: 'post',
    data,
  })
}

/** Import a YAML pipeline document (raw request body, not multipart). */
export function fetchImportPipeline(yaml: string) {
  return request<Api.Pipeline.Detail>({
    url: '/pipelines/import',
    method: 'post',
    data: yaml,
    headers: { 'Content-Type': 'application/yaml; charset=utf-8' },
  })
}

export function fetchListConverters() {
  return request<Api.Pipeline.ConvertersResponse>({ url: '/converters' })
}
