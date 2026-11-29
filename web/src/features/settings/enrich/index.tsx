import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { fetchGetEnrichment, fetchUpdateEnrichment, queryKeys } from '@/api'
import { LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { QueryState } from '@/components/shared'
import { SettingsSection } from '../components/settings-section'
import { EnrichmentField } from './components/enrichment-field'

/** 已配置凭证的占位哨兵：后端据此保留现有值 */
const KEEP_SENTINEL = '******'

type ClearingField = 'github' | 'cve' | null

/** 数据富化：GitHub Token 与 NVD API Key 配置 */
export function SettingsEnrich() {
  const queryClient = useQueryClient()
  const enrichmentQuery = useQuery({
    queryKey: queryKeys.system.enrichment(),
    queryFn: fetchGetEnrichment,
    staleTime: 60_000,
  })

  const [githubToken, setGithubToken] = useState('')
  const [cveApiKey, setCveApiKey] = useState('')
  const [saving, setSaving] = useState(false)
  const [clearing, setClearing] = useState<ClearingField>(null)

  const githubConfigured = enrichmentQuery.data?.github_configured ?? false
  const cveConfigured = enrichmentQuery.data?.cve_configured ?? false
  const busy = saving || clearing !== null

  function buildPayload(
    overrides: Partial<Api.Enrich.EnrichmentConfig> = {}
  ): Api.Enrich.EnrichmentConfig {
    return {
      github_token:
        githubToken.trim() || (githubConfigured ? KEEP_SENTINEL : ''),
      cve_api_key: cveApiKey.trim() || (cveConfigured ? KEEP_SENTINEL : ''),
      ...overrides,
    }
  }

  async function save() {
    setSaving(true)
    try {
      const result = await fetchUpdateEnrichment(buildPayload())
      queryClient.setQueryData(queryKeys.system.enrichment(), result)
      setGithubToken('')
      setCveApiKey('')
      toast.success('已保存，立即生效')
    } catch (error) {
      toast.error(getErrorMessage(error, '保存数据富化配置失败'))
    } finally {
      setSaving(false)
    }
  }

  async function clearField(field: Exclude<ClearingField, null>) {
    setClearing(field)
    try {
      const result = await fetchUpdateEnrichment(
        buildPayload({
          github_token:
            field === 'github' ? '' : githubConfigured ? KEEP_SENTINEL : '',
          cve_api_key:
            field === 'cve' ? '' : cveConfigured ? KEEP_SENTINEL : '',
        })
      )
      queryClient.setQueryData(queryKeys.system.enrichment(), result)
      if (field === 'github') setGithubToken('')
      else setCveApiKey('')
      toast.success('已清除')
    } catch (error) {
      toast.error(getErrorMessage(error, '清除凭证失败'))
    } finally {
      setClearing(null)
    }
  }

  return (
    <SettingsSection
      className='max-w-3xl'
      title='数据富化'
      description='GitHub Token 用于代码泄露搜索（未配置 10 次/分钟，配置后 30 次/分钟）；NVD API Key 可选，用于提升 CVE 情报查询配额。'
    >
      <QueryState
        isLoading={enrichmentQuery.isLoading}
        isError={enrichmentQuery.isError}
        error={enrichmentQuery.error}
        onRetry={() => void enrichmentQuery.refetch()}
      >
        <div className='flex flex-col gap-4'>
          <div className='grid gap-4 md:grid-cols-2'>
            <EnrichmentField
              id='enrich-github-token'
              label='GitHub Token'
              description='用于 GitHub 代码泄露搜索，提升 API 速率上限。'
              configured={githubConfigured}
              value={githubToken}
              placeholder='ghp_xxxxxxxxxxxxxxxx'
              disabled={busy}
              clearing={clearing === 'github'}
              onChange={setGithubToken}
              onClear={() => void clearField('github')}
            />
            <EnrichmentField
              id='enrich-cve-api-key'
              label='NVD API Key'
              description='可选，用于提高 NVD CVE 查询配额。'
              configured={cveConfigured}
              value={cveApiKey}
              placeholder='NVD API Key'
              disabled={busy}
              clearing={clearing === 'cve'}
              onChange={setCveApiKey}
              onClear={() => void clearField('cve')}
            />
          </div>

          <div className='flex flex-wrap items-center justify-between gap-2'>
            <p className='text-xs text-muted-foreground'>
              留空表示保留已配置的凭证；保存后立即生效，无需重启服务。
            </p>
            <Button
              type='button'
              size='sm'
              onClick={() => void save()}
              disabled={busy}
            >
              {saving ? (
                <>
                  <LoaderCircleIcon className='animate-spin' />
                  保存中…
                </>
              ) : (
                '保存'
              )}
            </Button>
          </div>
        </div>
      </QueryState>
    </SettingsSection>
  )
}
