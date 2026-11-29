import { useState } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { BugIcon, GitBranchIcon, PlayCircleIcon, RadarIcon } from 'lucide-react'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Card, CardContent } from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import { CVETab } from './components/cve-tab'
import { GitHubTab } from './components/github-tab'
import { MonitorsTab } from './components/monitors-tab'
import {
  useCVESearch,
  useGitHubSearch,
  useGitHubStatus,
  useIntelMonitors,
} from './query'
import type { IntelTab } from './utils'

const route = getRouteApi('/_authenticated/intel/')

/** 情报监控：GitHub 代码泄露、CVE 漏洞检索与定时监控任务 */
export function Intel() {
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const { canWrite, canManageSystem } = useCapabilities()
  const tab = (search.tab ?? 'github') as IntelTab

  const [githubInput, setGithubInput] = useState('')
  const [githubQuery, setGithubQuery] = useState('')
  const [cveInput, setCveInput] = useState('')
  const [cveQuery, setCveQuery] = useState('')

  const statusQuery = useGitHubStatus()
  const githubSearch = useGitHubSearch(githubQuery)
  const cveSearch = useCVESearch(cveQuery)
  const monitorsQuery = useIntelMonitors()

  const monitors = monitorsQuery.data?.items ?? []
  const enabledCount = monitors.filter((monitor) => monitor.enabled).length

  function searchGithub(value: string) {
    const next = value.trim()
    if (!next) return
    setGithubInput(next)
    if (next === githubQuery) void githubSearch.refetch()
    else setGithubQuery(next)
  }

  function searchCve(value: string) {
    const next = value.trim()
    if (!next) return
    setCveInput(next)
    if (next === cveQuery) void cveSearch.refetch()
    else setCveQuery(next)
  }

  const statItems = [
    {
      key: 'github',
      label: 'GitHub 命中',
      value: (githubSearch.data?.total ?? 0).toLocaleString('zh-CN'),
      icon: GitBranchIcon,
      className: 'text-primary',
    },
    {
      key: 'cve',
      label: 'CVE 结果',
      value: (cveSearch.data?.total ?? 0).toLocaleString('zh-CN'),
      icon: BugIcon,
      className: 'text-destructive',
    },
    {
      key: 'monitors',
      label: '监控任务',
      value: monitors.length.toLocaleString('zh-CN'),
      icon: RadarIcon,
      className: 'text-info',
    },
    {
      key: 'active',
      label: '启用中',
      value: enabledCount.toLocaleString('zh-CN'),
      icon: PlayCircleIcon,
      className: 'text-success',
    },
  ]

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='情报监控'
        description='GitHub 代码泄露、CVE 漏洞检索与定时监控任务'
      />

      <div className='grid grid-cols-2 gap-3 sm:grid-cols-4'>
        {statItems.map((item) => {
          const Icon = item.icon
          return (
            <Card key={item.key}>
              <CardContent className='flex items-center gap-3'>
                <span className='flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted'>
                  <Icon
                    aria-hidden='true'
                    className={`size-4 ${item.className}`}
                  />
                </span>
                <div className='min-w-0'>
                  <div className='truncate text-lg leading-tight font-semibold tabular-nums'>
                    {item.value}
                  </div>
                  <div className='truncate text-xs text-muted-foreground'>
                    {item.label}
                  </div>
                </div>
              </CardContent>
            </Card>
          )
        })}
      </div>

      <Tabs
        value={tab}
        onValueChange={(next) =>
          void navigate({
            to: '/intel',
            search: { tab: next as IntelTab },
            replace: true,
          })
        }
        className='gap-3'
      >
        <TabsList className='h-auto w-full flex-wrap justify-start'>
          <TabsTrigger value='github' className='h-8 flex-none'>
            GitHub 代码泄露
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {githubSearch.data?.total ?? 0}
            </span>
          </TabsTrigger>
          <TabsTrigger value='cve' className='h-8 flex-none'>
            CVE 漏洞
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {cveSearch.data?.total ?? 0}
            </span>
          </TabsTrigger>
          <TabsTrigger value='monitor' className='h-8 flex-none'>
            监控任务
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {monitors.length}
            </span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value='github' className='mt-0'>
          <GitHubTab
            configured={statusQuery.data?.configured ?? false}
            canManageSystem={canManageSystem}
            input={githubInput}
            onInputChange={setGithubInput}
            onSubmit={() => searchGithub(githubInput)}
            onQuickSearch={searchGithub}
            query={githubSearch}
          />
        </TabsContent>
        <TabsContent value='cve' className='mt-0'>
          <CVETab
            input={cveInput}
            onInputChange={setCveInput}
            onSubmit={() => searchCve(cveInput)}
            onQuickSearch={searchCve}
            query={cveSearch}
          />
        </TabsContent>
        <TabsContent value='monitor' className='mt-0'>
          <MonitorsTab
            canWrite={canWrite}
            monitors={monitors}
            isLoading={monitorsQuery.isLoading}
            isFetching={monitorsQuery.isFetching}
            isError={monitorsQuery.isError}
            error={monitorsQuery.error}
            onRefresh={() => void monitorsQuery.refetch()}
          />
        </TabsContent>
      </Tabs>
    </Main>
  )
}
