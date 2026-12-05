import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { fetchSetMCPEnabled, queryKeys } from '@/api'
import { RotateCwIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { SettingsSection } from '../components/settings-section'
import { CallsTab } from './components/calls-tab'
import { ConnectTab } from './components/connect-tab'
import { KeysTab } from './components/keys-tab'
import { ToolsTab } from './components/tools-tab'
import { useMCPConfig } from './query'
import { MCP_TABS, MCP_TAB_LABELS, type MCPTab } from './utils'

const route = getRouteApi('/_authenticated/settings/mcp')

function statusText(
  isLoading: boolean,
  isError: boolean,
  enabled: boolean | undefined
) {
  if (isLoading) return '正在读取服务状态…'
  if (isError || enabled === undefined) return '服务状态未知'
  return enabled ? '服务运行中' : '服务已停用'
}

/**
 * MCP 中心：把 XLens 能力以 Model Context Protocol 暴露给外部自动化客户端。
 * 四个 Tab（接入 / 密钥管理 / 工具策略 / 调用日志）与 URL `tab` 同步。
 */
export function SettingsMCP() {
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const queryClient = useQueryClient()
  const configQuery = useMCPConfig()

  const [toggling, setToggling] = useState(false)
  const [created, setCreated] = useState<Api.MCP.TokenCreated | null>(null)

  const config = configQuery.data
  const tab: MCPTab = search.tab ?? 'connect'

  function setTab(next: MCPTab) {
    void navigate({
      to: '/settings/mcp',
      search: { tab: next },
      replace: true,
    })
  }

  async function toggleEnabled(enabled: boolean) {
    setToggling(true)
    try {
      const result = await fetchSetMCPEnabled(enabled)
      toast.success(result.enabled ? 'MCP 服务已启用' : 'MCP 服务已停用')
      await Promise.all([
        configQuery.refetch(),
        queryClient.invalidateQueries({ queryKey: queryKeys.mcp.policy() }),
      ])
    } catch (error) {
      toast.error(getErrorMessage(error, '切换 MCP 服务状态失败'))
    } finally {
      setToggling(false)
    }
  }

  return (
    <SettingsSection
      title='MCP 中心'
      description='把 XLens 的资产、扫描与项目管理能力以 Model Context Protocol 暴露给外部自动化客户端；在此开关服务、签发 Token 并审计每一次工具调用。'
      actions={
        <>
          <span className='flex items-center gap-1.5 text-xs text-muted-foreground'>
            <span
              aria-hidden='true'
              className={cn(
                'inline-block size-2 rounded-full',
                configQuery.isError
                  ? 'bg-muted-foreground/40'
                  : config?.enabled
                    ? 'bg-success'
                    : 'bg-muted-foreground/50'
              )}
            />
            {statusText(
              configQuery.isLoading,
              configQuery.isError,
              config?.enabled
            )}
          </span>
          <Switch
            checked={config?.enabled ?? false}
            disabled={!config || toggling}
            onCheckedChange={(enabled) => void toggleEnabled(enabled)}
            aria-label='启用或停用 MCP 服务'
          />
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() => void configQuery.refetch()}
            disabled={configQuery.isFetching}
          >
            <RotateCwIcon
              className={configQuery.isFetching ? 'animate-spin' : ''}
              aria-hidden='true'
            />
            刷新
          </Button>
        </>
      }
    >
      <Tabs
        value={tab}
        onValueChange={(next) => setTab(next as MCPTab)}
        className='gap-4'
      >
        <TabsList className='h-auto w-full flex-nowrap justify-start overflow-x-auto'>
          {MCP_TABS.map((value) => (
            <TabsTrigger
              key={value}
              value={value}
              className='h-8 flex-none px-3'
            >
              {MCP_TAB_LABELS[value]}
            </TabsTrigger>
          ))}
        </TabsList>

        <TabsContent value='connect' className='mt-0'>
          <ConnectTab created={created} onGoToKeys={() => setTab('keys')} />
        </TabsContent>

        <TabsContent value='keys' className='mt-0'>
          <KeysTab onIssued={setCreated} />
        </TabsContent>

        <TabsContent value='tools' className='mt-0'>
          <ToolsTab />
        </TabsContent>

        <TabsContent value='calls' className='mt-0'>
          <CallsTab />
        </TabsContent>
      </Tabs>
    </SettingsSection>
  )
}
