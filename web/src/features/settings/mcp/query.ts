import { useQuery } from '@tanstack/react-query'
import {
  fetchListMCPTokens,
  fetchMCPConfig,
  fetchMCPToolPolicy,
  queryKeys,
} from '@/api'

/** MCP 服务配置（开关、接入路径、Token 存储可用性） */
export function useMCPConfig() {
  return useQuery({
    queryKey: queryKeys.mcp.config(),
    queryFn: fetchMCPConfig,
    staleTime: 15_000,
  })
}

/** 工具目录与全局开关状态（含 `persistent` 持久化标记） */
export function useMCPPolicy() {
  return useQuery({
    queryKey: queryKeys.mcp.policy(),
    queryFn: fetchMCPToolPolicy,
    staleTime: 15_000,
  })
}

/** 已签发的 Token 行（不含明文） */
export function useMCPTokens() {
  return useQuery({
    queryKey: queryKeys.mcp.tokens(),
    queryFn: fetchListMCPTokens,
    staleTime: 10_000,
  })
}
