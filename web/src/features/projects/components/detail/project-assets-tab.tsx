import { Link } from '@tanstack/react-router'
import { ArrowRight, Boxes } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { toStringRoute } from '../../utils'

type ProjectAssetsTabProps = {
  /** 资产中心按项目过滤所需的项目（使用完整 id） */
  project: Api.Project.Project
}

/**
 * 资产 Tab：项目资产统一在资产中心查看，这里提供带 project_id 的真实
 * 跳转，而不是伪造一份资产列表。
 */
export function ProjectAssetsTab({ project }: ProjectAssetsTabProps) {
  const href = `/assets?project_id=${encodeURIComponent(project.id)}`
  return (
    <Card>
      <CardHeader>
        <CardTitle>按项目查看资产</CardTitle>
        <CardDescription>
          该项目发现过的全部资产（域名、IP、端口、URL 等）在资产中心统一
          检索与下钻，支持按当前项目过滤。
        </CardDescription>
      </CardHeader>
      <CardContent>
        <Button asChild variant='outline'>
          <Link to={toStringRoute(href)}>
            <Boxes />
            前往资产中心（已带项目过滤）
            <ArrowRight />
          </Link>
        </Button>
      </CardContent>
    </Card>
  )
}
