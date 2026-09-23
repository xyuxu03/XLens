import { request } from '../request';

/**
 * MCP console API (admin only): service on/off switch and agent-token
 * issuance/revocation. Tokens authenticate the /mcp endpoint as
 * `Authorization: Bearer <token>` alongside the static master token and
 * user JWT sessions.
 */

/** GET /mcp/config */
export function fetchMCPConfig() {
  return request<Api.MCP.Config>({ url: '/mcp/config' });
}

/** POST /mcp/config */
export function fetchSetMCPEnabled(enabled: boolean) {
  return request<Api.MCP.SetEnabledResult>({ url: '/mcp/config', method: 'post', data: { enabled } });
}

/** GET /mcp/tokens */
export function fetchListMCPTokens() {
  return request<Api.MCP.TokenRow[]>({ url: '/mcp/tokens' });
}

/** POST /mcp/token — returns the plaintext exactly once */
export function fetchCreateMCPToken(name: string) {
  return request<Api.MCP.TokenCreated>({ url: '/mcp/token', method: 'post', data: { name } });
}

/** DELETE /mcp/token/:id */
export function fetchDeleteMCPToken(id: string) {
  return request<{ success: boolean }>({ url: `/mcp/token/${id}`, method: 'delete' });
}