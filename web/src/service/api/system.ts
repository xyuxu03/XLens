import { getAuthorization } from '../request/shared';
import { request, xlensBaseURL } from '../request';

export function fetchScanRuntimeConfig() {
  return request<Api.System.RuntimeConfig>({ url: '/settings/scan' });
}

export function fetchUpdateScanRuntimeConfig(data: Api.System.RuntimeConfig) {
  return request<Api.System.RuntimeConfig>({ url: '/settings/scan', method: 'put', data });
}

export function fetchSystemHealth() {
  return request<Api.System.Health>({ url: '/system/health' });
}

export function fetchSystemVersion() {
  return request<Api.System.Version>({ url: '/system/version' });
}

export function fetchSystemUpdateCheck() {
  return request<Api.System.UpdateInfo>({ url: '/system/update-check', method: 'post', timeout: 15000 });
}

export function fetchSystemBackups() {
  return request<{ items: Api.System.Backup[]; total: number }>({ url: '/system/backups' });
}

export function fetchCreateSystemBackup() {
  return request<Api.System.Backup>({ url: '/system/backups', method: 'post' });
}

export function fetchDeleteSystemBackup(name: string) {
  return request<{ deleted: boolean }>({ url: `/system/backups/${encodeURIComponent(name)}`, method: 'delete' });
}

export function fetchDownloadSystemBackup(name: string) {
  return request<Blob, 'blob'>({ url: `/system/backups/${encodeURIComponent(name)}/download`, responseType: 'blob' });
}

export async function uploadSystemRestore(file: File): Promise<Api.System.RestoreResult> {
  const res = await fetch(`${xlensBaseURL}/system/restore`, {
    method: 'POST',
    headers: { Authorization: getAuthorization() ?? '', 'Content-Type': 'application/octet-stream' },
    body: file
  });
  const data = await res.json();
  if (!res.ok) throw new Error(data?.error || `恢复上传失败（${res.status}）`);
  return data;
}
