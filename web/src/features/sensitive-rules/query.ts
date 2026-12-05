import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  fetchCreateSensitiveRule,
  fetchDeleteSensitiveRule,
  fetchListSensitiveRules,
  fetchSetSensitiveRuleEnabled,
  fetchUpdateSensitiveRule,
  queryKeys,
} from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'

/** 列表（with_total=1 → 服务端分页包络） */
export function useSensitiveRules(params: Api.Sensitive.RuleListParams) {
  return useQuery({
    queryKey: queryKeys.sensitive.rules(params),
    queryFn: () => fetchListSensitiveRules({ ...params, with_total: true }),
    placeholderData: (previous) => previous,
  })
}

export function useSensitiveRuleMutations() {
  const queryClient = useQueryClient()
  const refresh = () =>
    queryClient.invalidateQueries({ queryKey: queryKeys.sensitive.all })

  const create = useMutation({
    mutationFn: fetchCreateSensitiveRule,
    onSuccess: async () => {
      toast.success('规则已创建')
      await refresh()
    },
    onError: (error) => toast.error(getErrorMessage(error, '创建规则失败')),
  })

  const update = useMutation({
    mutationFn: ({
      ref,
      data,
    }: {
      ref: string
      data: Api.Sensitive.RuleRequestBody
    }) => fetchUpdateSensitiveRule(ref, data),
    onSuccess: async () => {
      toast.success('规则已更新')
      await refresh()
    },
    onError: (error) => toast.error(getErrorMessage(error, '更新规则失败')),
  })

  const remove = useMutation({
    mutationFn: ({ ref, projectId }: { ref: string; projectId?: string }) =>
      fetchDeleteSensitiveRule(ref, projectId),
    onSuccess: async () => {
      toast.success('规则已删除')
      await refresh()
    },
    onError: (error) => toast.error(getErrorMessage(error, '删除规则失败')),
  })

  const toggle = useMutation({
    mutationFn: ({
      ref,
      enabled,
      projectId,
    }: {
      ref: string
      enabled: boolean
      projectId?: string
    }) =>
      fetchSetSensitiveRuleEnabled(ref, enabled, {
        project_id: projectId,
        enabled,
      }),
    onSuccess: async (_data, variables) => {
      toast.success(variables.enabled ? '规则已启用' : '规则已停用')
      await refresh()
    },
    onError: (error) => toast.error(getErrorMessage(error, '切换规则失败')),
  })

  return { create, update, remove, toggle }
}
