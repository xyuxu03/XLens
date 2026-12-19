import { useQuery } from '@tanstack/react-query'
import {
  fetchDictionaries,
  fetchDictionaryEntries,
  fetchFingerprints,
  fetchNucleiStats,
  fetchNucleiSyncStatus,
  fetchNucleiTemplates,
  queryKeys,
} from '@/api'
import { projectListOptions } from '@/lib/query/query-options'
import { QUERY_POLICIES, withQueryPolicy } from '@/lib/query/query-policy'

export function useNucleiStats() {
  return useQuery({
    queryKey: queryKeys.rules.nucleiStats(),
    queryFn: ({ signal }) => fetchNucleiStats({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.ruleLibrary),
  })
}

export function useTemplates(params: Api.Rules.TemplateQuery) {
  return useQuery({
    queryKey: queryKeys.rules.nucleiTemplates(params),
    queryFn: ({ signal }) => fetchNucleiTemplates(params, { signal }),
    placeholderData: (previous) => previous,
    ...withQueryPolicy(QUERY_POLICIES.ruleLibrary),
  })
}

/** 同步状态：运行中每 2s 轮询（离开页面不取消后台任务）。 */
export function useSyncStatus() {
  return useQuery({
    queryKey: queryKeys.rules.nucleiSync(),
    queryFn: ({ signal }) => fetchNucleiSyncStatus({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.activeScanDetail),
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
    queryFn: ({ signal }) => fetchFingerprints(params, { signal }),
    placeholderData: (previous) => previous,
    ...withQueryPolicy(QUERY_POLICIES.ruleLibrary),
  })
}

export function useDictionaries() {
  return useQuery({
    queryKey: queryKeys.rules.dictionaries(),
    queryFn: ({ signal }) => fetchDictionaries({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.ruleLibrary),
  })
}

export function useDictionaryEntries(params: Api.Rules.DictionaryEntriesQuery) {
  return useQuery({
    queryKey: [...queryKeys.rules.dictionaries(), 'entries', params] as const,
    queryFn: ({ signal }) => fetchDictionaryEntries(params, { signal }),
    placeholderData: (previous) => previous,
    ...withQueryPolicy(QUERY_POLICIES.ruleLibrary),
  })
}

export function useRuleProjects() {
  return useQuery(projectListOptions())
}
