import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { KeyValueList } from '@/components/shared/key-value-list'
import { StatusBadge } from '@/components/shared/status-badge'
import {
  formatDateTime,
  formatFromNow,
  projectScopeList,
  toStringRoute,
} from '../../utils'

type ProjectOverviewTabProps = {
  project: Api.Project.Project
  /** 精确统计（with_total 小请求，不受列表分页截断） */
  stats: {
    total: number
    running: number
    completed: number
  }
  statsLoading: boolean
  recentScans: Api.Scan.Scan[]
  recentLoading: boolean
  /** 出站代理标签（列表页与详情页共用逻辑，由页面传入） */
  proxyLabel: string
  hasAuth: boolean
}

/** 概览：统计卡 + 最近任务 + 项目信息/范围约束 */
export function ProjectOverviewTab({
  project,
  stats,
  statsLoading,
  recentScans,
  recentLoading,
  proxyLabel,
  hasAuth,
}: ProjectOverviewTabProps) {
  const scopeAll = projectScopeList(project)

  return (
    <div className='flex flex-col gap-4'>
      <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
        <StatCard
          title='扫描任务'
          value={statsLoading ? '…' : stats.total.toLocaleString('zh-CN')}
          description='该项目累计创建的任务数'
        />
        <StatCard
          title='进行中'
          value={statsLoading ? '…' : stats.running.toLocaleString('zh-CN')}
          description='running / pending 状态'
        />
        <StatCard
          title='已完成'
          value={statsLoading ? '…' : stats.completed.toLocaleString('zh-CN')}
          description='completed 状态'
        />
        <StatCard
          title='范围约束'
          value={scopeAll.length.toLocaleString('zh-CN')}
          description='域名与 CIDR 条目数'
        />
      </div>

      <div className='grid gap-4 lg:grid-cols-7'>
        <Card className='lg:col-span-4'>
          <CardHeader>
            <CardTitle>最近任务</CardTitle>
            <CardDescription>该项目最近创建的扫描任务</CardDescription>
          </CardHeader>
          <CardContent>
            {recentLoading ? (
              <p className='py-6 text-center text-sm text-muted-foreground'>
                加载中…
              </p>
            ) : recentScans.length ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>任务</TableHead>
                    <TableHead>状态</TableHead>
                    <TableHead className='w-20 text-end'>发现</TableHead>
                    <TableHead className='w-28'>创建</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {recentScans.map((scan) => (
                    <TableRow key={scan.id}>
                      <TableCell>
                        <Link
                          to={toStringRoute(
                            `/scans/${encodeURIComponent(scan.id)}`
                          )}
                          viewTransition
                          className='font-medium text-primary hover:underline'
                        >
                          {scan.name || `#${scan.seq ?? scan.id.slice(0, 6)}`}
                        </Link>
                      </TableCell>
                      <TableCell>
                        <StatusBadge status={scan.status} />
                      </TableCell>
                      <TableCell className='text-end tabular-nums'>
                        {scan.progress?.findings ?? 0}
                      </TableCell>
                      <TableCell className='whitespace-nowrap text-muted-foreground'>
                        {formatFromNow(scan.created_at)}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : (
              <p className='py-6 text-center text-sm text-muted-foreground'>
                创建第一个任务，开始发现这个项目的资产。
              </p>
            )}
          </CardContent>
        </Card>

        <div className='flex flex-col gap-4 lg:col-span-3'>
          <Card>
            <CardHeader>
              <CardTitle>项目信息</CardTitle>
            </CardHeader>
            <CardContent>
              <KeyValueList
                items={[
                  {
                    label: '项目 ID',
                    value: <span className='font-mono'>#{project.seq}</span>,
                  },
                  { label: '所属集团', value: project.group || '未分组' },
                  { label: '出站代理', value: proxyLabel },
                  { label: '认证配置', value: hasAuth ? '已配置' : '未配置' },
                  {
                    label: '创建时间',
                    value: (
                      <span className='tabular-nums'>
                        {formatDateTime(project.created_at)}
                      </span>
                    ),
                  },
                ]}
              />
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>范围约束</CardTitle>
              <CardDescription>
                设置后，新建任务的目标必须落在范围内
              </CardDescription>
            </CardHeader>
            <CardContent>
              {scopeAll.length ? (
                <div className='flex flex-wrap gap-1.5'>
                  {scopeAll.slice(0, 40).map((entry) => (
                    <Badge
                      key={entry}
                      variant='outline'
                      className='max-w-56 truncate font-mono text-xs'
                      title={entry}
                    >
                      {entry}
                    </Badge>
                  ))}
                  {scopeAll.length > 40 && (
                    <Badge variant='outline' className='text-xs'>
                      +{scopeAll.length - 40}
                    </Badge>
                  )}
                </div>
              ) : (
                <p className='text-sm text-muted-foreground'>
                  未设置范围约束，扫描目标不受限制；可在「项目配置」中补充。
                </p>
              )}
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  )
}

function StatCard({
  title,
  value,
  description,
}: {
  title: string
  value: string
  description?: string
}) {
  return (
    <Card>
      <CardHeader className='pb-2'>
        <CardTitle className='text-sm font-medium'>{title}</CardTitle>
      </CardHeader>
      <CardContent>
        <p className='text-2xl font-bold tabular-nums'>{value}</p>
        {description && (
          <p className='mt-1 text-xs text-muted-foreground'>{description}</p>
        )}
      </CardContent>
    </Card>
  )
}
