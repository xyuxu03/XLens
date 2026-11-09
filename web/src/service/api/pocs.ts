import { getAuthorization } from '../request/shared';
import { request, xlensBaseURL } from '../request';

export function fetchPoCPlugins(params?: { search?: string }) {
  return request<{ items: Api.Rules.PoCPlugin[]; total: number }>({ url: '/rules/pocs', params });
}

export function fetchCreatePoCPlugin(data: { plugin_name: string; content: string }) {
  return request<{ plugin_name: string; saved: boolean }>({ url: '/rules/pocs', method: 'post', data });
}

export function fetchPoCPluginSource(name: string) {
  return request<{ name: string; content: string }>({ url: '/rules/pocs/source', params: { name } });
}

export function fetchSavePoCPluginSource(data: { plugin_name: string; content: string }) {
  return request<{ saved: boolean }>({ url: '/rules/pocs/source', method: 'put', data });
}

export function fetchDeletePoCPlugin(name: string) {
  return request<{ deleted: number }>({ url: '/rules/pocs', method: 'delete', params: { name } });
}

export function fetchDeletePoCPlugins(names: string[]) {
  return request<{ deleted: number }>({ url: '/rules/pocs/delete', method: 'post', data: { names } });
}

export async function uploadPoCPlugin(file: File) {
  const form = new FormData();
  form.append('file', file);
  const res = await fetch(`${xlensBaseURL}/rules/pocs/upload`, {
    method: 'POST',
    headers: { Authorization: getAuthorization() ?? '' },
    body: form
  });
  const data = await res.json();
  if (!res.ok) throw new Error(data?.error || 'PoC 上传失败');
  return data;
}

async function download(path: string, init?: RequestInit) {
  const headers = new Headers(init?.headers);
  headers.set('Authorization', getAuthorization() ?? '');
  const res = await fetch(`${xlensBaseURL}${path}`, { ...init, headers });
  if (!res.ok) throw new Error('下载失败');
  return res.blob();
}

export function fetchExportPoCPlugins(names: string[]) {
  return download('/rules/pocs/export', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ names })
  });
}

export function fetchDownloadPoCTemplate() {
  return download('/rules/pocs/template');
}

export function fetchSyncPoCPlugins() {
  return request<{ synchronized: number }>({ url: '/rules/pocs/sync', method: 'post' });
}
