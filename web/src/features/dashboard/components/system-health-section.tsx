import { memo } from 'react'
import { useSystemHealth } from '../query'
import { SystemHealth } from './system-health'

/**
 * 系统健康独立订阅：健康查询轮询只重渲染这一小块，
 * 不牵动仪表盘统计与图表。
 */
export const SystemHealthSection = memo(function SystemHealthSection({
  live = false,
}: {
  live?: boolean
}) {
  const healthQuery = useSystemHealth({ live })
  return (
    <SystemHealth health={healthQuery.data} isLoading={healthQuery.isLoading} />
  )
})
