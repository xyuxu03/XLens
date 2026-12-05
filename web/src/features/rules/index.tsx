import { useMemo } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import {
  BookOpenIcon,
  CloudSyncIcon,
  FileCodeIcon,
  FingerprintIcon,
} from 'lucide-react'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Card, CardContent } from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import { DictionariesTab } from './components/dictionaries-tab'
import { FingerprintsTab } from './components/fingerprints-tab'
import { TemplatesTab } from './components/templates-tab'
import { useDictionaries, useNucleiStats, useSyncStatus } from './query'
import { type RulesTab } from './utils'

const route = getRouteApi('/_authenticated/rules/')

export function Rules() {
  const { canWrite } = useCapabilities()
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const tab = (search.tab ?? 'templates') as RulesTab

  const statsQuery = useNucleiStats()
  const syncQuery = useSyncStatus()
  const dictsQuery = useDictionaries()

  const stats = statsQuery.data
  const sync = syncQuery.data
  const dictTotal = useMemo(
    () =>
      (dictsQuery.data?.items ?? []).reduce(
        (sum, item) => sum + item.entries,
        0
      ),
    [dictsQuery.data]
  )

  const syncLabel = sync?.running
    ? '同步中'
    : sync?.status === 'failed'
      ? '异常'
      : '就绪'

  const statItems = [
    {
      key: 'templates',
      label: '启用模板',
      value: (stats?.total ?? 0).toLocaleString('zh-CN'),
      icon: FileCodeIcon,
      className: 'text-primary',
    },
    {
      key: 'disabled',
      label: '已禁用',
      value: (stats?.disabled ?? 0).toLocaleString('zh-CN'),
      icon: BookOpenIcon,
      className: 'text-warning',
    },
    {
      key: 'custom',
      label: '自建/移植',
      value: (stats?.custom ?? 0).toLocaleString('zh-CN'),
      icon: FingerprintIcon,
      className: 'text-info',
    },
    {
      key: 'dict',
      label: '字典条目',
      value: dictTotal.toLocaleString('zh-CN'),
      icon: BookOpenIcon,
      className: 'text-success',
    },
    {
      key: 'sync',
      label: '模板同步',
      value: syncLabel,
      icon: CloudSyncIcon,
      className:
        sync?.status === 'failed'
          ? 'text-destructive'
          : 'text-muted-foreground',
    },
  ]

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='规则与模板库'
        description='Nuclei 漏洞模板、Web 指纹与爆破字典的统一管理'
      />

      <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5'>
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
            to: '/rules',
            search: { tab: next as RulesTab },
            replace: true,
          })
        }
        className='gap-3'
      >
        <TabsList className='h-auto w-full flex-wrap justify-start'>
          <TabsTrigger value='templates' className='h-8 flex-none'>
            漏洞模板
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {stats?.total ?? 0}
            </span>
          </TabsTrigger>
          <TabsTrigger value='fingerprints' className='h-8 flex-none'>
            指纹库
          </TabsTrigger>
          <TabsTrigger value='dicts' className='h-8 flex-none'>
            字典
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {dictTotal}
            </span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value='templates' className='mt-0'>
          <TemplatesTab canWrite={canWrite} />
        </TabsContent>
        <TabsContent value='fingerprints' className='mt-0'>
          <FingerprintsTab canWrite={canWrite} />
        </TabsContent>
        <TabsContent value='dicts' className='mt-0'>
          <DictionariesTab canWrite={canWrite} />
        </TabsContent>
      </Tabs>
    </Main>
  )
}
