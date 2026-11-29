import { request } from './http'

/**
 * MCP console API (system_admin only): service switch and agent-token
 * issuance/revocation. Issued tokens authenticate `/mcp` with a Bearer header.
 */
export function fetchMCPConfig() {
  return request<Api.MCP.Config>({ url: '/mcp/config' })
}

export function fetchSetMCPEnabled(enabled: boolean) {
  return request<Api.MCP.SetEnabledResult>({
    url: '/mcp/config',
    method: 'post',
    data: { enabled },
  })
}

export function fetchMCPToolPolicy() {
  return request<Api.MCP.PolicyConfig>({ url: '/mcp/policy' })
}

export function fetchSetMCPToolEnabled(name: string, enabled: boolean) {
  return request<{ success: boolean }>({
    url: `/mcp/tools/${encodeURIComponent(name)}`,
    method: 'put',
    data: { enabled },
  })
}

export function fetchListMCPTokens() {
  return request<Api.MCP.TokenRow[]>({ url: '/mcp/tokens' })
}

/** Returns the plaintext token exactly once. */
export function fetchCreateMCPToken(
  name: string,
  options?: { allowed_tools?: string[]; expires_at?: string }
) {
  return request<Api.MCP.TokenCreated>({
    url: '/mcp/token',
    method: 'post',
    data: { name, ...options },
  })
}

export function fetchUpdateMCPTokenPolicy(
  id: string,
  data: { allowed_tools?: string[]; expires_at?: string; disabled: boolean }
) {
  return request<{ success: boolean }>({
    url: `/mcp/token/${encodeURIComponent(id)}`,
    method: 'patch',
    data,
  })
}

export function fetchDeleteMCPToken(id: string) {
  return request<{ success: boolean }>({
    url: `/mcp/token/${id}`,
    method: 'delete',
  })
}
