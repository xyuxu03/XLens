import { request } from '../request';

/** GitHub code leak search (GET /intel/github/search) */
export function fetchGitHubSearch(q: string, limit = 30) {
  return request<Api.Intel.GitHubResult>({ url: '/intel/github/search', params: { q, limit } });
}

export function fetchGitHubStatus() {
  return request<{ configured: boolean }>({ url: '/intel/github/status' });
}

/** NVD CVE search (GET /intel/cve/search) */
export function fetchCVESearch(q: string, limit = 30) {
  return request<Api.Intel.CVEResult>({ url: '/intel/cve/search', params: { q, limit } });
}
