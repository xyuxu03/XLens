import { CheckIcon, CopyIcon, KeyRoundIcon, PlugIcon } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { QueryState } from '@/components/shared'
import { useCopyToClipboard } from '@/components/shared/use-clipboard'
import { useMCPConfig } from '../query'
import { CodeBlock } from './code-block'

type ConnectTabProps = {
  /** 本次会话刚签发的 Token（含 opencode 配置）；刷新后丢失 */
  created: Api.MCP.TokenCreated | null
  onGoToKeys: () => void
}

/**
 * 接入：Streamable HTTP 接入地址 + 认证方式，以及签发后可用的
 * opencode 客户端配置。
 */
export function ConnectTab({ created, onGoToKeys }: ConnectTabProps) {
  const configQuery = useMCPConfig()
  const { copied, copy } = useCopyToClipboard()

  const config = configQuery.data
  const origin = typeof window === 'undefined' ? '' : window.location.origin
  const accessUrl = config ? `${origin}${config.mcp_path}` : ''
  const advancedUrl = config?.advanced_path
    ? `${origin}${config.advanced_path}`
    : ''

  async function copyOpencodeConfig() {
    if (!created) return
    const ok = await copy(created.opencode_config)
    if (ok) toast.success('opencode 配置已复制')
    else toast.error('复制失败，请手动选择文本')
  }

  return (
    <QueryState
      isLoading={configQuery.isLoading}
      isError={configQuery.isError}
      error={configQuery.error}
      onRetry={() => void configQuery.refetch()}
    >
      <div className='grid items-stretch gap-4 md:grid-cols-2'>
        <Card className='gap-4 py-4'>
          <CardHeader className='px-4'>
            <CardTitle className='flex items-center gap-2 text-base'>
              <PlugIcon aria-hidden='true' className='size-4' />
              Streamable HTTP
            </CardTitle>
            <CardDescription>
              将下列地址填入支持 Streamable HTTP 的 MCP 客户端（Claude
              Code、Cursor、opencode 等）。
            </CardDescription>
          </CardHeader>
          <CardContent className='flex flex-col gap-4 px-4'>
            <div className='flex flex-col gap-1.5'>
              <p className='text-sm font-medium'>接入地址</p>
              <CodeBlock
                value={accessUrl}
                label='MCP 接入地址'
                copyToast='接入地址已复制'
              />
              <p className='text-xs text-muted-foreground'>
                由当前控制台域名与后端注册的 MCP 路径拼接；反向代理后请确认外部
                域名可访问该路径。
              </p>
            </div>

            <div className='flex flex-col gap-1.5'>
              <p className='text-sm font-medium'>认证方式</p>
              <CodeBlock
                value='Authorization: Bearer <Token>'
                label='请求头'
                copyToast='请求头已复制'
                maxHeight={80}
              />
              <p className='text-xs text-muted-foreground'>
                请求头中的 Token 由「密钥管理」签发；明文仅在签发时显示一次。
              </p>
            </div>

            {advancedUrl ? (
              <div className='flex flex-col gap-1.5'>
                <p className='text-sm font-medium'>高级工具入口</p>
                <CodeBlock
                  value={advancedUrl}
                  label='高级 MCP 入口'
                  copyToast='高级入口已复制'
                />
                <p className='text-xs text-muted-foreground'>
                  暴露完整工具集，适合需要高级能力的客户端；日常接入建议使用上方
                  精简入口。
                </p>
              </div>
            ) : null}
          </CardContent>
        </Card>

        <Card className='gap-4 py-4'>
          <CardHeader className='px-4'>
            <CardTitle className='flex items-center gap-2 text-base'>
              <KeyRoundIcon aria-hidden='true' className='size-4' />
              opencode 配置
            </CardTitle>
            <CardDescription>
              将配置写入 opencode 的 MCP 配置文件即可接入。
            </CardDescription>
          </CardHeader>
          <CardContent className='flex min-h-0 flex-1 flex-col gap-2 px-4'>
            {created ? (
              <>
                <div className='flex items-center justify-between gap-2'>
                  <Label htmlFor='mcp-opencode-config'>配置内容</Label>
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    className='h-7 px-1.5 text-xs'
                    onClick={() => void copyOpencodeConfig()}
                  >
                    {copied ? (
                      <CheckIcon className='text-success' aria-hidden='true' />
                    ) : (
                      <CopyIcon aria-hidden='true' />
                    )}
                    复制
                  </Button>
                </div>
                <Textarea
                  id='mcp-opencode-config'
                  readOnly
                  rows={10}
                  value={created.opencode_config}
                  aria-label='opencode 配置内容'
                  className='font-mono text-xs'
                />
                {created.hint ? (
                  <p className='text-xs text-muted-foreground'>
                    {created.hint}
                  </p>
                ) : null}
              </>
            ) : (
              <div className='flex flex-1 flex-col items-center justify-center gap-2 rounded-lg border border-dashed px-4 py-10 text-center'>
                <KeyRoundIcon
                  aria-hidden='true'
                  className='size-8 text-muted-foreground/60'
                />
                <p className='text-sm font-medium'>尚未生成客户端配置</p>
                <p className='max-w-xs text-sm text-balance text-muted-foreground'>
                  先签发一个 Token，这里会展示可直接粘贴到 opencode 的配置片段。
                </p>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  onClick={onGoToKeys}
                >
                  前往密钥管理
                </Button>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </QueryState>
  )
}
