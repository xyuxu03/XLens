import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  fetchUpdateProjectAuth,
  fetchUpdateProjectEgress,
  fetchUpdateProjectScope,
  queryKeys,
} from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useProxyOptions } from '../../query'
import {
  proxyBackendValue,
  proxyOptionValue,
  splitScopeText,
} from '../../utils'

type ProjectConfigTabProps = {
  /** 项目 ID（完整 id 或公开序号均可） */
  projectId: string
  /** 当前项目数据（用于同步表单初值） */
  project: Api.Project.Project
}

/**
 * 项目配置：扫描范围（Scope）、出网策略（Egress）、认证（headers/cookies）。
 * viewer 不可见。父组件以 query dataUpdatedAt 为 key 重挂载本组件，
 * 保存成功并刷新 Query 后表单自动回到服务端最新值。
 */
export function ProjectConfigTab({
  projectId,
  project,
}: ProjectConfigTabProps) {
  return (
    <div className='flex flex-col gap-4'>
      <ScopeCard projectId={projectId} project={project} />
      <EgressCard projectId={projectId} project={project} />
      <AuthCard projectId={projectId} project={project} />
    </div>
  )
}

// ---------------------------------------------------------------------------
// 扫描范围（Scope）
// ---------------------------------------------------------------------------

function ScopeCard({
  projectId,
  project,
}: {
  projectId: string
  project: Api.Project.Project
}) {
  const queryClient = useQueryClient()
  const [scopeText, setScopeText] = useState(() =>
    [...(project.scope_domains ?? []), ...(project.scope_cidrs ?? [])].join(
      '\n'
    )
  )

  const scopeMutation = useMutation({
    mutationFn: () =>
      fetchUpdateProjectScope(projectId, splitScopeText(scopeText)),
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: queryKeys.projects.detail(projectId),
      })
      await queryClient.invalidateQueries({
        queryKey: queryKeys.projects.all,
      })
      toast.success('扫描范围约束已保存')
    },
    onError: (error) => toast.error(getErrorMessage(error, '范围保存失败')),
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>扫描范围约束</CardTitle>
        <CardDescription>
          留空表示不限制目标；设置后，新建任务的目标必须落在该范围内。
        </CardDescription>
      </CardHeader>
      <CardContent className='flex flex-col gap-3'>
        <Textarea
          value={scopeText}
          onChange={(event) => setScopeText(event.target.value)}
          rows={8}
          className='font-mono'
          placeholder={'example.com&#10;1.2.3.0/24'}
          aria-label='扫描范围约束'
        />
        <div className='flex justify-end'>
          <Button
            onClick={() => scopeMutation.mutate()}
            disabled={scopeMutation.isPending}
          >
            {scopeMutation.isPending ? '保存中…' : '保存范围约束'}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

// ---------------------------------------------------------------------------
// 出网策略（Egress）
// ---------------------------------------------------------------------------

function EgressCard({
  projectId,
  project,
}: {
  projectId: string
  project: Api.Project.Project
}) {
  const queryClient = useQueryClient()
  const { options: proxyOptions, isLoading: proxiesLoading } = useProxyOptions()
  const policy = project.egress_policy ?? {}
  const [proxyId, setProxyId] = useState(() =>
    proxyOptionValue(policy.proxy_id)
  )
  const [denyPrivate, setDenyPrivate] = useState(
    () => policy.deny_private !== false
  )
  const [denyMetadata, setDenyMetadata] = useState(
    () => policy.deny_metadata !== false
  )

  const egressMutation = useMutation({
    mutationFn: () =>
      fetchUpdateProjectEgress(projectId, {
        proxy_id: proxyBackendValue(proxyId),
        deny_private: denyPrivate,
        deny_metadata: denyMetadata,
      }),
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: queryKeys.projects.detail(projectId),
      })
      toast.success('出网策略已保存，对新建扫描生效')
    },
    onError: (error) => toast.error(getErrorMessage(error, '出网策略保存失败')),
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>出网策略</CardTitle>
        <CardDescription>扫描流量的出口与内网访问限制</CardDescription>
      </CardHeader>
      <CardContent className='flex flex-col gap-4'>
        <div className='flex flex-col gap-2'>
          <Label htmlFor='egress-proxy'>出站代理</Label>
          <Select
            value={proxyId}
            onValueChange={setProxyId}
            disabled={proxiesLoading}
          >
            <SelectTrigger id='egress-proxy' className='w-full sm:w-96'>
              <SelectValue placeholder='选择出站代理' />
            </SelectTrigger>
            <SelectContent>
              {proxyOptions.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className='flex flex-wrap items-center gap-8'>
          <div className='flex items-center gap-2'>
            <Switch
              id='egress-deny-private'
              checked={denyPrivate}
              onCheckedChange={setDenyPrivate}
            />
            <Label htmlFor='egress-deny-private'>禁内网地址</Label>
          </div>
          <div className='flex items-center gap-2'>
            <Switch
              id='egress-deny-metadata'
              checked={denyMetadata}
              onCheckedChange={setDenyMetadata}
            />
            <Label htmlFor='egress-deny-metadata'>禁云元数据</Label>
          </div>
        </div>
        <div className='flex justify-end'>
          <Button
            onClick={() => egressMutation.mutate()}
            disabled={egressMutation.isPending}
          >
            {egressMutation.isPending ? '保存中…' : '保存出网策略'}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

// ---------------------------------------------------------------------------
// 认证配置（Auth：headers / cookies）
// ---------------------------------------------------------------------------

function headersToText(headers?: Record<string, string>): string {
  if (!headers) return ''
  return Object.entries(headers)
    .map(([key, value]) => `${key}: ${value}`)
    .join('\n')
}

function textToHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const i = trimmed.indexOf(':')
    if (i <= 0) continue
    out[trimmed.slice(0, i).trim()] = trimmed.slice(i + 1).trim()
  }
  return out
}

function AuthCard({
  projectId,
  project,
}: {
  projectId: string
  project: Api.Project.Project
}) {
  const queryClient = useQueryClient()
  const initialAuth = (project.config?.auth ?? {}) as Api.Project.Auth
  const [headersText, setHeadersText] = useState(() =>
    headersToText(initialAuth.headers)
  )
  const [cookies, setCookies] = useState(() => initialAuth.cookies ?? '')

  const authMutation = useMutation({
    mutationFn: () => {
      const headers = textToHeaders(headersText)
      const auth: Api.Project.Auth = {}
      if (Object.keys(headers).length) auth.headers = headers
      if (cookies.trim()) auth.cookies = cookies.trim()
      return fetchUpdateProjectAuth(projectId, {
        auth: Object.keys(auth).length ? auth : null,
      })
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: queryKeys.projects.detail(projectId),
      })
      toast.success(
        textToHeaders(headersText) || cookies.trim()
          ? '认证配置已保存'
          : '已清除认证配置'
      )
    },
    onError: (error) => toast.error(getErrorMessage(error, '认证配置保存失败')),
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>认证配置</CardTitle>
        <CardDescription>
          额外请求头与 Cookie 会用于 http 探测 / 爬虫 / 漏洞扫描 / API 提取。
          两项都留空表示清除认证配置。
        </CardDescription>
      </CardHeader>
      <CardContent className='flex flex-col gap-4'>
        <div className='flex flex-col gap-2'>
          <Label htmlFor='auth-headers'>
            请求头（每行一条，格式 `Header: Value`）
          </Label>
          <Textarea
            id='auth-headers'
            value={headersText}
            onChange={(event) => setHeadersText(event.target.value)}
            rows={4}
            className='font-mono'
            placeholder={'Authorization: Bearer xxx\nX-Api-Key: yyy'}
          />
        </div>
        <div className='flex flex-col gap-2'>
          <Label htmlFor='auth-cookies'>Cookie（原始 Cookie 头的值）</Label>
          <Input
            id='auth-cookies'
            value={cookies}
            onChange={(event) => setCookies(event.target.value)}
            className='font-mono'
            placeholder='session=abc; token=xyz'
          />
        </div>
        <div className='flex justify-end'>
          <Button
            onClick={() => authMutation.mutate()}
            disabled={authMutation.isPending}
          >
            {authMutation.isPending ? '保存中…' : '保存认证配置'}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}
