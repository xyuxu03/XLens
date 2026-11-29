import { useQuery } from '@tanstack/react-query'
import {
  fetchAIActions,
  fetchAIChatMessages,
  fetchAIConfig,
  fetchAIEndpointCandidates,
  fetchAIInsights,
  fetchAIRuns,
  fetchListProjects,
  queryKeys,
} from '@/api'

const AI_STALE = 15_000

export function useAIConfig() {
  return useQuery({
    queryKey: queryKeys.ai.config(),
    queryFn: fetchAIConfig,
    staleTime: AI_STALE,
  })
}

export function useAIChatMessages() {
  return useQuery({
    queryKey: queryKeys.ai.chatMessages('default'),
    queryFn: () => fetchAIChatMessages(),
  })
}

function listParams(projectId?: string) {
  return { project_id: projectId, limit: 100 }
}

export function useAIRuns(projectId?: string) {
  return useQuery({
    queryKey: queryKeys.ai.runs(listParams(projectId)),
    queryFn: () => fetchAIRuns(listParams(projectId)),
    staleTime: AI_STALE,
  })
}

export function useAIInsights(projectId?: string) {
  return useQuery({
    queryKey: queryKeys.ai.insights(listParams(projectId)),
    queryFn: () => fetchAIInsights(listParams(projectId)),
    staleTime: AI_STALE,
  })
}

export function useAIActions(projectId?: string) {
  return useQuery({
    queryKey: queryKeys.ai.actions(listParams(projectId)),
    queryFn: () => fetchAIActions(listParams(projectId)),
    staleTime: AI_STALE,
  })
}

export function useAICandidates(
  projectId: string | undefined,
  limit: number,
  offset: number
) {
  return useQuery({
    queryKey: queryKeys.ai.candidates({
      project_id: projectId,
      limit,
      offset,
    }),
    queryFn: () =>
      fetchAIEndpointCandidates({ project_id: projectId, limit, offset }),
    placeholderData: (previous) => previous,
    staleTime: AI_STALE,
  })
}

export function useAIProjects() {
  return useQuery({
    queryKey: queryKeys.projects.list(),
    queryFn: fetchListProjects,
    staleTime: 60_000,
  })
}
