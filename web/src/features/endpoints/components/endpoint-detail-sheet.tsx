import { CopyIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DetailSheet, EvidenceViewer, KeyValueList } from '@/components/shared'
import { buildEndpointCurl } from '../utils'
import { ConfidenceBadge, MethodBadge } from './endpoint-badges'

type EndpointDetailSheetProps = {
  endpoint: Api.Endpoint.Endpoint | null
  onOpenChange: (open: boolean) => void
}

/** 端点详情：方法/URL/参数/cURL/原始数据 */
export function EndpointDetailSheet({
  endpoint,
  onOpenChange,
}: EndpointDetailSheetProps) {
  const curl = endpoint ? buildEndpointCurl(endpoint) : ''
  const params = endpoint?.params ?? []

  return (
    <DetailSheet
      open={endpoint !== null}
      onOpenChange={onOpenChange}
      title={endpoint?.url ?? '端点详情'}
      description={
        endpoint ? `${endpoint.method} · ${endpoint.source}` : undefined
      }
      width='2xl'
      footer={
        endpoint ? (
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
      {endpoint ? (
        <div className='flex flex-col gap-5'>
          <div className='flex flex-wrap items-center gap-2'>
            <MethodBadge method={endpoint.method} />
            <ConfidenceBadge confidence={endpoint.confidence} />
            {endpoint.auth_required ? (
              <Badge variant='outline' className='text-xs text-destructive'>
                需认证
              </Badge>
            ) : null}
          </div>

          <KeyValueList
            columns={2}
            items={[
              {
                id: 'url',
                label: 'URL',
                value: (
                  <span className='font-mono text-xs break-all'>
                    {endpoint.url}
                  </span>
                ),
              },
              {
                id: 'status',
                label: '状态码',
                value: endpoint.status_code ?? '—',
              },
              {
                id: 'content',
                label: 'Content-Type',
                value: endpoint.content_type || '—',
              },
              { id: 'source', label: '来源', value: endpoint.source },
              { id: 'confidence', label: '置信度', value: endpoint.confidence },
              {
                id: 'auth',
                label: '需认证',
                value: endpoint.auth_required ? '是' : '否',
              },
              {
                id: 'project',
                label: '所属项目',
                value: (
                  <span className='font-mono text-xs'>
                    {endpoint.project_id}
                  </span>
                ),
              },
              {
                id: 'from',
                label: '发现来源',
                value: (
                  <span className='font-mono text-xs break-all'>
                    {endpoint.from || '—'}
                  </span>
                ),
              },
              {
                id: 'first',
                label: '首次发现',
                value: formatDateTime(endpoint.first_seen),
              },
              {
                id: 'last',
                label: '最近发现',
                value: formatDateTime(endpoint.last_seen),
              },
            ]}
          />

          <section className='flex flex-col gap-2'>
            <h3 className='text-sm font-medium'>参数</h3>
            {params.length ? (
              <div className='overflow-hidden rounded-md border'>
                <table className='w-full text-sm'>
                  <thead className='bg-muted/40'>
                    <tr>
                      <th className='px-3 py-1.5 text-start font-medium'>
                        位置
                      </th>
                      <th className='px-3 py-1.5 text-start font-medium'>
                        名称
                      </th>
                      <th className='px-3 py-1.5 text-start font-medium'>
                        类型
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {params.map((param) => (
                      <tr
                        key={`${param.in ?? 'query'}-${param.name}`}
                        className='border-t'
                      >
                        <td className='px-3 py-1.5 font-mono text-xs text-muted-foreground'>
                          {param.in ?? 'query'}
                        </td>
                        <td className='px-3 py-1.5 font-mono text-xs'>
                          {param.name}
                        </td>
                        <td className='px-3 py-1.5 font-mono text-xs text-muted-foreground'>
                          {param.type || '—'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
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
            <h3 className='text-sm font-medium'>原始数据</h3>
            <EvidenceViewer data={endpoint} title='端点数据' maxHeight={320} />
          </section>
        </div>
      ) : null}
    </DetailSheet>
  )
}
