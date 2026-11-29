import { useState } from 'react'
import { LightbulbIcon } from 'lucide-react'
import { formatDateTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { DetailSheet, EvidenceViewer, KeyValueList } from '@/components/shared'
import { useAIInsights } from '../query'

type InsightsTabProps = {
  projectId?: string
}

/** 洞察记录：模型结论、置信度、证据引用 */
export function InsightsTab({ projectId }: InsightsTabProps) {
  const insightsQuery = useAIInsights(projectId)
  const [detail, setDetail] = useState<Api.AI.Insight | null>(null)
  const insights = insightsQuery.data ?? []

  return (
    <div className='flex flex-col gap-4'>
      <Card>
        <CardHeader>
          <div className='flex items-center justify-between gap-2'>
            <div>
              <CardTitle>洞察记录</CardTitle>
              <CardDescription>共 {insights.length} 条</CardDescription>
            </div>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void insightsQuery.refetch()}
              disabled={insightsQuery.isFetching}
            >
              刷新
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          {insights.length ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>类型</TableHead>
                  <TableHead>摘要</TableHead>
                  <TableHead className='w-24'>置信度</TableHead>
                  <TableHead className='w-24'>验证</TableHead>
                  <TableHead className='w-32'>模型</TableHead>
                  <TableHead className='w-32'>创建</TableHead>
                  <TableHead className='w-20 text-end'>操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {insights.map((insight) => (
                  <TableRow key={insight.id}>
                    <TableCell className='font-mono text-xs'>
                      {insight.kind}
                    </TableCell>
                    <TableCell
                      className='max-w-96 truncate text-sm'
                      title={insight.summary}
                    >
                      {insight.summary}
                    </TableCell>
                    <TableCell>
                      <Badge variant='outline' className='text-xs'>
                        {insight.confidence || '—'}
                      </Badge>
                    </TableCell>
                    <TableCell className='text-xs text-muted-foreground'>
                      {insight.verification || '—'}
                    </TableCell>
                    <TableCell className='max-w-32 truncate font-mono text-xs text-muted-foreground'>
                      {insight.model || '—'}
                    </TableCell>
                    <TableCell className='text-xs whitespace-nowrap text-muted-foreground'>
                      {formatDateTime(insight.created_at)}
                    </TableCell>
                    <TableCell className='text-end'>
                      <Button
                        type='button'
                        variant='link'
                        size='sm'
                        className='h-8 px-1'
                        onClick={() => setDetail(insight)}
                      >
                        详情
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <p className='py-12 text-center text-sm text-muted-foreground'>
              {insightsQuery.isLoading ? '正在加载洞察…' : '暂无洞察记录'}
            </p>
          )}
        </CardContent>
      </Card>

      <DetailSheet
        open={detail !== null}
        onOpenChange={(open) => {
          if (!open) setDetail(null)
        }}
        title={detail?.summary || '洞察详情'}
        description={
          detail ? `${detail.kind} · ${detail.confidence}` : undefined
        }
        width='2xl'
      >
        {detail ? (
          <div className='flex flex-col gap-4'>
            <KeyValueList
              columns={2}
              items={[
                {
                  id: 'id',
                  label: 'Insight ID',
                  value: <span className='font-mono text-xs'>{detail.id}</span>,
                },
                {
                  id: 'run',
                  label: 'Run ID',
                  value: (
                    <span className='font-mono text-xs'>{detail.run_id}</span>
                  ),
                },
                {
                  id: 'project',
                  label: '项目',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.project_id}
                    </span>
                  ),
                },
                {
                  id: 'asset',
                  label: '资产',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.asset_id || '—'}
                    </span>
                  ),
                },
                { id: 'kind', label: '类型', value: detail.kind },
                { id: 'confidence', label: '置信度', value: detail.confidence },
                {
                  id: 'verification',
                  label: '验证',
                  value: detail.verification,
                },
                { id: 'model', label: '模型', value: detail.model || '—' },
                {
                  id: 'prompt',
                  label: 'Prompt 版本',
                  value: detail.prompt_version || '—',
                },
                {
                  id: 'hash',
                  label: '证据哈希',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.evidence_hash || '—'}
                    </span>
                  ),
                },
                {
                  id: 'created',
                  label: '创建',
                  value: formatDateTime(detail.created_at),
                },
              ]}
            />

            {detail.labels?.length ? (
              <div className='flex flex-wrap gap-1.5'>
                {detail.labels.map((label) => (
                  <Badge key={label} variant='secondary' className='text-xs'>
                    {label}
                  </Badge>
                ))}
              </div>
            ) : null}

            <div>
              <h3 className='mb-1 flex items-center gap-1 text-sm font-medium'>
                <LightbulbIcon className='size-3.5 text-warning' />
                载荷
              </h3>
              <EvidenceViewer
                data={detail.payload ?? {}}
                title='载荷'
                maxHeight={320}
              />
            </div>

            {detail.evidence_refs?.length ? (
              <div>
                <h3 className='mb-1 text-sm font-medium'>证据引用</h3>
                <EvidenceViewer
                  data={detail.evidence_refs}
                  title='证据'
                  maxHeight={240}
                />
              </div>
            ) : null}
          </div>
        ) : null}
      </DetailSheet>
    </div>
  )
}
