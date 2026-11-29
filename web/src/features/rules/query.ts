import { useQuery } from '@tanstack/react-query'
import {
  fetchDictionaries,
  fetchDictionaryPreview,
  fetchFingerprints,
  fetchListProjects,
  fetchNucleiStats,
  fetchNucleiSyncStatus,
  fetchNucleiTemplates,
  queryKeys,
} from '@/api'

export function useNucleiStats() {
  return useQuery({
    queryKey: queryKeys.rules.nucleiStats(),
    queryFn: fetchNucleiStats,
    staleTime: 30_000,
  })
}

export function useTemplates(params: Api.Rules.TemplateQuery) {
  return useQuery({
    queryKey: queryKeys.rules.nucleiTemplates(params),
    queryFn: () => fetchNucleiTemplates(params),
    placeholderData: (previous) => previous,
  })
}

/** 同步状态：运行中每 2s 轮询（离开页面不取消后台任务） */
export function useSyncStatus() {
  return useQuery({
    queryKey: queryKeys.rules.nucleiSync(),
    queryFn: fetchNucleiSyncStatus,
    refetchInterval: (query) => (query.state.data?.running ? 2_000 : false),
  })
}

export function useFingerprints(params: {
  q?: string
  limit: number
  offset: number
}) {
  return useQuery({
    queryKey: queryKeys.rules.fingerprints(params),
    queryFn: () => fetchFingerprints(params),
    placeholderData: (previous) => previous,
  })
}

export function useDictionaries() {
  return useQuery({
    queryKey: queryKeys.rules.dictionaries(),
    queryFn: fetchDictionaries,
    staleTime: 30_000,
  })
}

export function useDictionaryPreview(params: {
  name: string
  search?: string
  offset: number
  limit: number
}) {
  return useQuery({
    queryKey: [...queryKeys.rules.dictionaries(), 'preview', params] as const,
    queryFn: () => fetchDictionaryPreview(params),
    placeholderData: (previous) => previous,
  })
}

export function useRuleProjects() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
}
