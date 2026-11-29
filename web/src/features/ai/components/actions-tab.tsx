import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { approveAIAction, queryKeys, rejectAIAction, stopAIAction } from '@/api'
import { CheckIcon, SquareIcon, XIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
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
import { ConfirmDialog } from '@/components/confirm-dialog'
import { DetailSheet, EvidenceViewer, KeyValueList } from '@/components/shared'
import { useAIActions } from '../query'
import { isActionPending } from '../utils'
import { AIStatusBadge } from './ai-status-badge'

type ActionsTabProps = {
  projectId?: string
  canWrite: boolean
}

type Decision = { action: Api.AI.Action; kind: 'approve' | 'reject' }

function targetSummary(targets: string[] | undefined): string {
  const list = targets ?? []
  if (!list.length) return '—'
  return list.length > 2
    ? `${list.slice(0, 2).join('、')} +${list.length - 2}`
    : list.join('、')
}

/** 审批列表：批准 / 拒绝 / 停止 Assist 动作 */
export function ActionsTab({ projectId, canWrite }: ActionsTabProps) {
  const queryClient = useQueryClient()
  const actionsQuery = useAIActions(projectId)
  const [detail, setDetail] = useState<Api.AI.Action | null>(null)
  const [decision, setDecision] = useState<Decision | null>(null)
  const [busy, setBusy] = useState(false)

  const actions = actionsQuery.data ?? []

  async function decide() {
    if (!decision) return
    setBusy(true)
    try {
      if (decision.kind === 'approve') {
        await approveAIAction(decision.action.id)
        toast.success('已批准并开始执行')
      } else {
        await rejectAIAction(decision.action.id)
        toast.success('已拒绝该动作')
      }
      setDecision(null)
      await queryClient.invalidateQueries({ queryKey: queryKeys.ai.all })
    } catch (error) {
      toast.error(
        getErrorMessage(
          error,
          decision.kind === 'approve' ? '批准失败' : '拒绝失败'
        )
      )
    } finally {
      setBusy(false)
    }
  }

  async function stop(action: Api.AI.Action) {
    try {
      await stopAIAction(action.id)
      toast.success('已停止执行')
      await queryClient.invalidateQueries({ queryKey: queryKeys.ai.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '停止失败'))
    }
  }

  return (
    <div className='flex flex-col gap-4'>
      <Card>
        <CardHeader>
          <div className='flex items-center justify-between gap-2'>
            <div>
              <CardTitle>审批与执行</CardTitle>
              <CardDescription>
                模型生成的写操作必须人工批准后才会执行。共 {actions.length} 条。
              </CardDescription>
            </div>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void actionsQuery.refetch()}
              disabled={actionsQuery.isFetching}
            >
              刷新
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          {actions.length ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>能力</TableHead>
                  <TableHead>目标</TableHead>
                  <TableHead>速率</TableHead>
                  <TableHead>原因</TableHead>
                  <TableHead>状态</TableHead>
                  <TableHead>创建</TableHead>
                  <TableHead className='text-end'>操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {actions.map((action) => (
                  <TableRow key={action.id}>
                    <TableCell className='font-mono text-xs'>
                      {action.tool_name || action.capability}
                    </TableCell>
                    <TableCell
                      className='max-w-56 truncate font-mono text-xs text-muted-foreground'
                      title={(action.targets ?? []).join('\n')}
                    >
                      {targetSummary(action.targets)}
                    </TableCell>
                    <TableCell className='font-mono text-xs'>
                      {action.rate || '—'}
                    </TableCell>
                    <TableCell
                      className='max-w-64 truncate text-sm'
                      title={action.reason}
                    >
                      {action.reason || '—'}
                    </TableCell>
                    <TableCell>
                      <AIStatusBadge status={action.status} kind='action' />
                    </TableCell>
                    <TableCell className='text-xs whitespace-nowrap text-muted-foreground'>
                      {formatDateTime(action.created_at)}
                    </TableCell>
                    <TableCell className='text-end'>
                      <div className='flex justify-end gap-1'>
                        <Button
                          type='button'
                          variant='link'
                          size='sm'
                          className='h-8 px-1'
                          onClick={() => setDetail(action)}
                        >
                          详情
                        </Button>
                        {canWrite && isActionPending(action.status) ? (
                          <>
                            <Button
                              type='button'
                              variant='ghost'
                              size='sm'
                              className='h-8 px-1 text-success'
                              onClick={() =>
                                setDecision({ action, kind: 'approve' })
                              }
                            >
                              <CheckIcon />
                              批准
                            </Button>
                            <Button
                              type='button'
                              variant='ghost'
                              size='sm'
                              className='h-8 px-1 text-destructive'
                              onClick={() =>
                                setDecision({ action, kind: 'reject' })
                              }
                            >
                              <XIcon />
                              拒绝
                            </Button>
                          </>
                        ) : null}
                        {canWrite && action.status === 'running' ? (
                          <Button
                            type='button'
                            variant='ghost'
                            size='sm'
                            className='h-8 px-1 text-destructive'
                            onClick={() => void stop(action)}
                          >
                            <SquareIcon />
                            停止
                          </Button>
                        ) : null}
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <p className='py-12 text-center text-sm text-muted-foreground'>
              {actionsQuery.isLoading ? '正在加载审批列表…' : '暂无待审批动作'}
            </p>
          )}
        </CardContent>
      </Card>

      <DetailSheet
        open={detail !== null}
        onOpenChange={(open) => {
          if (!open) setDetail(null)
        }}
        title={detail ? `${detail.tool_name || detail.capability}` : '动作详情'}
        description={
          detail ? `${detail.status} · 第 ${detail.round} 轮` : undefined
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
                  label: 'Action ID',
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
                { id: 'capability', label: '能力', value: detail.capability },
                { id: 'tool', label: '工具', value: detail.tool_name || '—' },
                { id: 'rate', label: '速率', value: detail.rate || '—' },
                {
                  id: 'status',
                  label: '状态',
                  value: <AIStatusBadge status={detail.status} kind='action' />,
                },
                {
                  id: 'recon',
                  label: '侦察 Run',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.recon_run_id || '—'}
                    </span>
                  ),
                },
                { id: 'user', label: '审批人', value: detail.user_id || '—' },
                {
                  id: 'created',
                  label: '创建',
                  value: formatDateTime(detail.created_at),
                },
                {
                  id: 'decided',
                  label: '审批时间',
                  value: detail.decided_at
                    ? formatDateTime(detail.decided_at)
                    : '—',
                },
                {
                  id: 'finished',
                  label: '完成时间',
                  value: detail.finished_at
                    ? formatDateTime(detail.finished_at)
                    : '—',
                },
              ]}
            />

            <div>
              <h3 className='mb-1 text-sm font-medium'>目标</h3>
              <pre className='max-h-40 overflow-auto rounded-md bg-muted p-2 font-mono text-xs whitespace-pre-wrap'>
                {(detail.targets ?? []).join('\n') || '—'}
              </pre>
            </div>

            {detail.reason ? (
              <div>
                <h3 className='mb-1 text-sm font-medium'>原因</h3>
                <p className='text-sm whitespace-pre-wrap text-muted-foreground'>
                  {detail.reason}
                </p>
              </div>
            ) : null}

            <div>
              <h3 className='mb-1 text-sm font-medium'>工具参数 / 预览</h3>
              <EvidenceViewer
                data={{
                  tool_args: detail.tool_args ?? {},
                  preview: detail.preview ?? {},
                }}
                title='参数'
                maxHeight={280}
              />
            </div>

            {detail.result_summary || detail.error ? (
              <div>
                <h3 className='mb-1 text-sm font-medium'>执行结果</h3>
                <EvidenceViewer
                  data={detail.error ?? detail.result_summary ?? {}}
                  title='结果'
                  maxHeight={240}
                />
              </div>
            ) : null}
          </div>
        ) : null}
      </DetailSheet>

      <ConfirmDialog
        open={decision !== null}
        onOpenChange={(open) => {
          if (!open) setDecision(null)
        }}
        title={decision?.kind === 'approve' ? '批准该动作？' : '拒绝该动作？'}
        desc={
          decision
            ? `${decision.kind === 'approve' ? '批准后将立即执行' : '拒绝后不会执行'}「${
                decision.action.tool_name || decision.action.capability
              }」，目标：${targetSummary(decision.action.targets)}。`
            : ''
        }
        confirmText={decision?.kind === 'approve' ? '批准' : '拒绝'}
        destructive={decision?.kind === 'reject'}
        isLoading={busy}
        handleConfirm={() => void decide()}
      />
    </div>
  )
}
