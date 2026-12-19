import { Link } from '@tanstack/react-router'
import { MoreHorizontal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

/**
 * 行操作的回调集合。列表页持有这些回调（导航、对话框开关），列定义只负责
 * 渲染，不直接触碰路由或 mutation 逻辑。
 *
 * `Api` 是 api/types 下的全局命名空间，无需 import。
 */
export type ProjectRowContext = {
  /** viewer 无写操作 */
  canWrite: boolean
  /** 分组统计失败/未加载时显示“暂不可用”而不是 0 */
  scanStatsUnavailable?: boolean
  /** 每项目任务数（id → total） */
  scanTotals: Record<string, number>
  /** egress_policy 的人类可读标签 */
  proxyLabel: (project: Api.Project.Project) => string
  onScan: (project: Api.Project.Project) => void
  onEditScope: (project: Api.Project.Project) => void
  onSettings: (project: Api.Project.Project) => void
  onMonitor: (project: Api.Project.Project) => void
  onDelete: (project: Api.Project.Project) => void
}

export function ProjectsRowActions({
  project,
  context,
}: {
  project: Api.Project.Project
  context: ProjectRowContext
}) {
  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger asChild>
        <Button
          variant='ghost'
          size='icon'
          className='size-8'
          aria-label={`更多项目操作：${project.name}`}
        >
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align='end' className='w-40'>
        <DropdownMenuItem asChild>
          <Link
            to='/projects/$projectId'
            params={{ projectId: String(project.seq) }}
            viewTransition
          >
            查看详情
          </Link>
        </DropdownMenuItem>
        {context.canWrite && (
          <>
            <DropdownMenuItem onClick={() => context.onScan(project)}>
              发起扫描
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => context.onEditScope(project)}>
              编辑范围与集团
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => context.onSettings(project)}>
              项目设置
            </DropdownMenuItem>
          </>
        )}
        <DropdownMenuItem onClick={() => context.onMonitor(project)}>
          持续监控
        </DropdownMenuItem>
        {context.canWrite && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              variant='destructive'
              onClick={() => context.onDelete(project)}
            >
              删除项目
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
