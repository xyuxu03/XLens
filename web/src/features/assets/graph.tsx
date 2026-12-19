import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { fetchGetAssetGraph, queryKeys } from '@/api'
import { ArrowLeftIcon, NetworkIcon, Share2Icon } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Main } from '@/components/layout/main'
import { PageHeader, QueryState } from '@/components/shared'
import { profileKindForAssetType } from './utils'

const route = getRouteApi('/_authenticated/assets/graph')

const RELATION_LABELS: Record<string, string> = {
  subdomain_of: '子域属于',
  cnames_to: 'CNAME 指向',
  resolves_to: '解析到',
  binds_on: '绑定于',
  listens_on: '监听于',
  served_by: '由…提供服务',
  belongs_to: '归属于',
  uses_tech: '使用技术',
  has_vuln: '存在漏洞',
  issued_for: '签发给',
  announced_by: '由…宣告',
  protected_by: '受…防护',
}

/** 关联图谱：以资产为中心，按关系分组展示关联资产 */
export function AssetGraphPage() {
  const { asset_id: assetId = '' } = route.useSearch()
  const navigate = route.useNavigate()

  const graphQuery = useQuery({
    queryKey: queryKeys.assets.graph(assetId),
    queryFn: () => fetchGetAssetGraph(assetId),
    enabled: Boolean(assetId),
  })

  const graph = graphQuery.data
  const groups = useMemo(() => {
    if (!graph) return []
    const byId = new Map(graph.peers.map((peer) => [peer.id, peer]))
    const grouped = new Map<string, Api.Asset.Asset[]>()
    for (const edge of graph.edges) {
      const other =
        edge.src_id === graph.asset.id
          ? byId.get(edge.dst_id)
          : byId.get(edge.src_id)
      if (!other) continue
      const list = grouped.get(edge.relation) ?? []
      if (!list.some((item) => item.id === other.id)) list.push(other)
      grouped.set(edge.relation, list)
    }
    return [...grouped.entries()]
      .map(([relation, peers]) => ({ relation, peers }))
      .sort((a, b) => b.peers.length - a.peers.length)
  }, [graph])

  const peerCount = new Set(graph?.peers.map((peer) => peer.id) ?? []).size

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='关联图谱'
        description='以当前资产为中心，按关系类型展开整个攻击面'
        breadcrumbs={[
          { label: '资产中心', href: '/assets' },
          { label: '关联图谱' },
        ]}
        actions={
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() =>
              void navigate({ to: '/assets', viewTransition: true })
            }
          >
            <ArrowLeftIcon />
            返回资产中心
          </Button>
        }
      />

      <QueryState
        isLoading={graphQuery.isLoading}
        isError={graphQuery.isError}
        error={graphQuery.error}
        onRetry={() => void graphQuery.refetch()}
        isEmpty={!graphQuery.isLoading && !graph}
        emptyTitle='未找到资产'
        emptyDescription='该资产可能已被删除，或链接中的资产 ID 无效。'
      >
        {graph ? (
          <div className='flex flex-col gap-4'>
            <Card>
              <CardHeader>
                <CardDescription>中心资产</CardDescription>
                <CardTitle className='flex flex-wrap items-center gap-2'>
                  <Badge variant='outline' className='font-mono text-xs'>
                    {graph.asset.type}
                  </Badge>
                  <span className='font-mono text-base break-all'>
                    {graph.asset.value}
                  </span>
                </CardTitle>
              </CardHeader>
              <CardContent className='flex flex-wrap items-center gap-6 text-sm'>
                <div className='flex items-center gap-2'>
                  <NetworkIcon
                    aria-hidden='true'
                    className='size-4 text-info'
                  />
                  <span className='text-muted-foreground'>关联资产</span>
                  <span className='font-semibold tabular-nums'>
                    {peerCount}
                  </span>
                </div>
                <div className='flex items-center gap-2'>
                  <Share2Icon
                    aria-hidden='true'
                    className='size-4 text-primary'
                  />
                  <span className='text-muted-foreground'>关系类型</span>
                  <span className='font-semibold tabular-nums'>
                    {groups.length}
                  </span>
                </div>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='ms-auto'
                  onClick={() =>
                    void navigate({
                      to: '/assets/profile',
                      search: {
                        kind: profileKindForAssetType(graph.asset.type),
                        subject: graph.asset.value,
                        project_id: graph.asset.project_id,
                      },
                      viewTransition: true,
                    })
                  }
                >
                  打开画像
                </Button>
              </CardContent>
            </Card>

            {groups.length ? (
              <div className='grid gap-4 md:grid-cols-2 xl:grid-cols-3'>
                {groups.map((group) => (
                  <Card key={group.relation}>
                    <CardHeader>
                      <div className='flex items-center justify-between gap-2'>
                        <CardTitle className='text-base'>
                          {RELATION_LABELS[group.relation] ?? group.relation}
                        </CardTitle>
                        <Badge
                          variant='secondary'
                          className='font-mono tabular-nums'
                        >
                          {group.peers.length}
                        </Badge>
                      </div>
                      <CardDescription className='font-mono text-xs'>
                        {group.relation}
                      </CardDescription>
                    </CardHeader>
                    <CardContent className='max-h-72 overflow-y-auto'>
                      <ul className='flex flex-col gap-1.5'>
                        {group.peers.map((peer) => (
                          <li key={peer.id}>
                            <button
                              type='button'
                              onClick={() =>
                                void navigate({
                                  to: '/assets/profile',
                                  search: {
                                    kind: profileKindForAssetType(peer.type),
                                    subject: peer.value,
                                    project_id: peer.project_id,
                                  },
                                  viewTransition: true,
                                })
                              }
                              className='flex w-full items-center gap-2 rounded-md border px-2 py-1.5 text-start transition-colors hover:border-primary hover:bg-muted/50'
                            >
                              <Badge
                                variant='outline'
                                className='shrink-0 font-mono text-xs'
                              >
                                {peer.type}
                              </Badge>
                              <span
                                className='truncate font-mono text-xs'
                                title={peer.value}
                              >
                                {peer.value}
                              </span>
                            </button>
                          </li>
                        ))}
                      </ul>
                    </CardContent>
                  </Card>
                ))}
              </div>
            ) : (
              <Card>
                <CardContent className='py-12 text-center text-sm text-muted-foreground'>
                  暂无关联资产
                </CardContent>
              </Card>
            )}
          </div>
        ) : null}
      </QueryState>
    </Main>
  )
}
