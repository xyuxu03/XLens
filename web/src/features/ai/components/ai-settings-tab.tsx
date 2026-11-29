import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { queryKeys, testAIConfig, updateAIConfig } from '@/api'
import { LoaderCircleIcon, SaveIcon, ZapIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useAIConfig } from '../query'

type FormState = {
  enabled: boolean
  baseUrl: string
  model: string
  apiKey: string
  clearApiKey: boolean
  allowPrivate: boolean
  timeoutSeconds: string
  maxOutputTokens: string
  persona: string
}

const EMPTY_FORM: FormState = {
  enabled: false,
  baseUrl: '',
  model: '',
  apiKey: '',
  clearApiKey: false,
  allowPrivate: false,
  timeoutSeconds: '60',
  maxOutputTokens: '2048',
  persona: '',
}

/** AI 设置：模型端点、密钥、超时与人物设定 */
export function AISettingsTab() {
  const queryClient = useQueryClient()
  const configQuery = useAIConfig()
  const [form, setForm] = useState<FormState>(EMPTY_FORM)
  const [hydrated, setHydrated] = useState(false)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<Api.AI.TestResult | null>(null)

  if (!hydrated && configQuery.data) {
    setHydrated(true)
    setForm({
      enabled: configQuery.data.enabled,
      baseUrl: configQuery.data.base_url,
      model: configQuery.data.model,
      apiKey: '',
      clearApiKey: false,
      allowPrivate: configQuery.data.allow_private ?? false,
      timeoutSeconds: String(configQuery.data.timeout_seconds),
      maxOutputTokens: String(configQuery.data.max_output_tokens),
      persona: configQuery.data.persona ?? '',
    })
  }

  function patch(next: Partial<FormState>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  async function save() {
    setSaving(true)
    setTestResult(null)
    try {
      await updateAIConfig({
        enabled: form.enabled,
        provider: 'openai',
        base_url: form.baseUrl.trim(),
        model: form.model.trim(),
        ...(form.apiKey.trim() ? { api_key: form.apiKey.trim() } : {}),
        clear_api_key: form.clearApiKey,
        allow_private: form.allowPrivate,
        timeout_seconds: Number(form.timeoutSeconds) || 60,
        max_output_tokens: Number(form.maxOutputTokens) || 2048,
        persona: form.persona.trim(),
      })
      toast.success('AI 配置已保存')
      setForm((prev) => ({ ...prev, apiKey: '', clearApiKey: false }))
      setHydrated(false)
      await queryClient.invalidateQueries({ queryKey: queryKeys.ai.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '保存 AI 配置失败'))
    } finally {
      setSaving(false)
    }
  }

  async function test() {
    setTesting(true)
    setTestResult(null)
    try {
      const result = await testAIConfig()
      setTestResult(result)
      toast.success('模型连通性正常')
    } catch (error) {
      toast.error(getErrorMessage(error, '模型连通性测试失败'))
    } finally {
      setTesting(false)
    }
  }

  return (
    <div className='grid gap-4 xl:grid-cols-3'>
      <Card className='xl:col-span-2'>
        <CardHeader>
          <CardTitle>模型配置</CardTitle>
          <CardDescription>
            兼容 OpenAI
            协议的模型端点；密钥仅保存在服务端，读取时只返回是否已设置。
          </CardDescription>
        </CardHeader>
        <CardContent className='flex flex-col gap-4'>
          <div className='flex items-center justify-between rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='ai-enabled'>启用 AI</Label>
              <p className='text-xs text-muted-foreground'>
                关闭后对话与 Assist 不可用，已保存的配置保留。
              </p>
            </div>
            <Switch
              id='ai-enabled'
              checked={form.enabled}
              onCheckedChange={(enabled) => patch({ enabled })}
              aria-label='启用 AI'
            />
          </div>

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='ai-base-url'>Base URL</Label>
              <Input
                id='ai-base-url'
                value={form.baseUrl}
                onChange={(event) => patch({ baseUrl: event.target.value })}
                placeholder='https://api.openai.com/v1'
                className='font-mono text-xs'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='ai-model'>模型</Label>
              <Input
                id='ai-model'
                value={form.model}
                onChange={(event) => patch({ model: event.target.value })}
                placeholder='deepseek-chat'
                className='font-mono text-xs'
              />
            </div>
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='ai-api-key'>API Key</Label>
            <Input
              id='ai-api-key'
              type='password'
              value={form.apiKey}
              onChange={(event) => patch({ apiKey: event.target.value })}
              placeholder={
                configQuery.data?.api_key_set
                  ? '已设置，留空表示不修改'
                  : 'sk-...'
              }
              className='font-mono text-xs'
            />
          </div>

          {configQuery.data?.api_key_set ? (
            <div className='flex items-center justify-between rounded-lg border p-3'>
              <div className='space-y-0.5'>
                <Label htmlFor='ai-clear-key'>清除已保存的密钥</Label>
                <p className='text-xs text-muted-foreground'>
                  保存后需要重新填写密钥才能使用模型。
                </p>
              </div>
              <Switch
                id='ai-clear-key'
                checked={form.clearApiKey}
                onCheckedChange={(clearApiKey) => patch({ clearApiKey })}
                aria-label='清除已保存的密钥'
              />
            </div>
          ) : null}

          <div className='grid gap-4 sm:grid-cols-2'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='ai-timeout'>超时（秒）</Label>
              <Input
                id='ai-timeout'
                type='number'
                min={1}
                value={form.timeoutSeconds}
                onChange={(event) =>
                  patch({ timeoutSeconds: event.target.value })
                }
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='ai-max-tokens'>最大输出 Token</Label>
              <Input
                id='ai-max-tokens'
                type='number'
                min={1}
                value={form.maxOutputTokens}
                onChange={(event) =>
                  patch({ maxOutputTokens: event.target.value })
                }
              />
            </div>
          </div>

          <div className='flex items-center justify-between rounded-lg border p-3'>
            <div className='space-y-0.5'>
              <Label htmlFor='ai-allow-private'>允许私网模型端点</Label>
              <p className='text-xs text-muted-foreground'>
                仅在明确使用受控本地模型时开启；默认阻断私网地址。
              </p>
            </div>
            <Switch
              id='ai-allow-private'
              checked={form.allowPrivate}
              onCheckedChange={(allowPrivate) => patch({ allowPrivate })}
              aria-label='允许私网模型端点'
            />
          </div>

          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='ai-persona'>人物设定（可选）</Label>
            <Textarea
              id='ai-persona'
              rows={3}
              value={form.persona}
              onChange={(event) => patch({ persona: event.target.value })}
              placeholder='例如：你是 XLens 的资深安全运营助手，回答简洁、给出可执行步骤。'
            />
          </div>

          <div className='flex flex-wrap justify-end gap-2'>
            <Button
              type='button'
              variant='outline'
              onClick={() => void test()}
              disabled={testing || !configQuery.data?.api_key_set}
            >
              {testing ? (
                <LoaderCircleIcon className='animate-spin' />
              ) : (
                <ZapIcon />
              )}
              测试连通性
            </Button>
            <Button type='button' onClick={() => void save()} disabled={saving}>
              {saving ? (
                <LoaderCircleIcon className='animate-spin' />
              ) : (
                <SaveIcon />
              )}
              保存配置
            </Button>
          </div>
        </CardContent>
      </Card>

      <div className='flex flex-col gap-4'>
        <Card>
          <CardHeader>
            <CardTitle>当前状态</CardTitle>
          </CardHeader>
          <CardContent className='flex flex-col gap-2 text-sm'>
            <div className='flex items-center justify-between'>
              <span className='text-muted-foreground'>启用</span>
              <span className='font-medium'>
                {configQuery.data?.enabled ? '已启用' : '未启用'}
              </span>
            </div>
            <div className='flex items-center justify-between gap-3'>
              <span className='shrink-0 text-muted-foreground'>Base URL</span>
              <span className='truncate font-mono text-xs'>
                {configQuery.data?.base_url || '—'}
              </span>
            </div>
            <div className='flex items-center justify-between gap-3'>
              <span className='shrink-0 text-muted-foreground'>模型</span>
              <span className='truncate font-mono text-xs'>
                {configQuery.data?.model || '—'}
              </span>
            </div>
            <div className='flex items-center justify-between'>
              <span className='text-muted-foreground'>密钥</span>
              <span className='font-medium'>
                {configQuery.data?.api_key_set ? '已设置' : '未设置'}
              </span>
            </div>
          </CardContent>
        </Card>

        {testResult ? (
          <Alert>
            <ZapIcon />
            <AlertTitle>连通性正常</AlertTitle>
            <AlertDescription className='flex flex-col gap-1'>
              <span className='break-words whitespace-pre-wrap'>
                {testResult.content}
              </span>
              <span className='text-xs text-muted-foreground'>
                输入 {testResult.input_tokens} · 输出 {testResult.output_tokens}{' '}
                tokens
              </span>
            </AlertDescription>
          </Alert>
        ) : null}
      </div>
    </div>
  )
}
