import { CopyIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DetailSheet, EvidenceViewer, KeyValueList } from '@/components/shared'
import { buildEndpointCurl } from '../utils'
import { ConfidenceBadge, MethodBadge } from './endpoint-badges'

type CandidateDetailSheetProps = {
  candidate: Api.AI.EndpointCandidate | null
  onOpenChange: (open: boolean) => void
}

/** AI 端点候选详情：模型、证据、cURL、参数 */
export function CandidateDetailSheet({
  candidate,
  onOpenChange,
}: CandidateDetailSheetProps) {
  const curl = candidate ? buildEndpointCurl(candidate) : ''
  const params = candidate?.params ?? []

  return (
    <DetailSheet
      open={candidate !== null}
      onOpenChange={onOpenChange}
      title={candidate?.url ?? '候选详情'}
      description={
        candidate ? `${candidate.method} · ${candidate.source}` : undefined
      }
      width='2xl'
      footer={
        candidate ? (
          <div className='flex justify-end gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => {
                void navigator.clipboard.writeText(curl)
                toast.success('cURL 已复制')
              }}
            >
              <CopyIcon />
              复制 cURL
            </Button>
            <Button type='button' size='sm' onClick={() => onOpenChange(false)}>
              关闭
            </Button>
          </div>
        ) : null
      }
    >
      {candidate ? (
        <div className='flex flex-col gap-5'>
          <div className='flex flex-wrap items-center gap-2'>
            <MethodBadge method={candidate.method} />
            <ConfidenceBadge confidence={candidate.confidence} />
            {candidate.promoted_endpoint_id ? (
              <Badge variant='outline' className='text-xs text-success'>
                已提升
              </Badge>
            ) : (
              <Badge
                variant='outline'
                className='text-xs text-muted-foreground'
              >
                未提升
              </Badge>
            )}
          </div>

          <KeyValueList
            columns={2}
            items={[
              {
                id: 'url',
                label: 'URL',
                value: (
                  <span className='font-mono text-xs break-all'>
                    {candidate.url}
                  </span>
                ),
              },
              { id: 'source', label: '来源', value: candidate.source },
              { id: 'model', label: '模型', value: candidate.model || '—' },
              {
                id: 'prompt',
                label: 'Prompt 版本',
                value: candidate.prompt_version || '—',
              },
              {
                id: 'run',
                label: 'Run ID',
                value: (
                  <span className='font-mono text-xs'>
                    {candidate.run_id || '—'}
                  </span>
                ),
              },
              {
                id: 'from',
                label: '来源 URL',
                value: (
                  <span className='font-mono text-xs break-all'>
                    {candidate.from_url || '—'}
                  </span>
                ),
              },
              {
                id: 'promoted',
                label: '已提升为',
                value: (
                  <span className='font-mono text-xs'>
                    {candidate.promoted_endpoint_id || '—'}
                  </span>
                ),
              },
              {
                id: 'project',
                label: '所属项目',
                value: (
                  <span className='font-mono text-xs'>
                    {candidate.project_id}
                  </span>
                ),
              },
              {
                id: 'created',
                label: '创建时间',
                value: formatDateTime(candidate.created_at),
              },
              {
                id: 'updated',
                label: '更新时间',
                value: formatDateTime(candidate.updated_at),
              },
            ]}
          />

          <section className='flex flex-col gap-2'>
            <h3 className='text-sm font-medium'>参数</h3>
            {params.length ? (
              <div className='flex flex-wrap gap-1.5'>
                {params.map((param) => (
                  <Badge
                    key={`${param.in ?? 'query'}-${param.name}`}
                    variant='secondary'
                    className='font-mono text-xs font-normal'
                  >
                    {param.in ?? 'query'}:{param.name}
                    {param.type ? `:${param.type}` : ''}
                  </Badge>
                ))}
              </div>
            ) : (
              <p className='text-sm text-muted-foreground'>无参数</p>
            )}
          </section>

          <section className='flex flex-col gap-2'>
            <h3 className='text-sm font-medium'>复现命令</h3>
            <pre className='max-h-48 overflow-auto rounded-md bg-muted p-2 font-mono text-xs whitespace-pre-wrap'>
              {curl}
            </pre>
          </section>

          <section className='flex flex-col gap-2'>
            <h3 className='text-sm font-medium'>证据引用</h3>
            <EvidenceViewer
              data={candidate.evidence_refs ?? []}
              title='证据'
              maxHeight={240}
            />
          </section>
        </div>
      ) : null}
    </DetailSheet>
  )
}
