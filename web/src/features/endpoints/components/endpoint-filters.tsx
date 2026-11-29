import { useEffect, useState } from 'react'
import { DownloadIcon, RefreshCwIcon, SparklesIcon, XIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { METHOD_OPTIONS, SOURCE_OPTIONS } from '../utils'

const ALL = '__all__'

export type EndpointFilterValues = {
  projectId: string
  q: string
  method: string
  source: string
  status: string
  /** '' | 'true' | 'false' */
  auth: string
}

type EndpointFiltersProps = {
  projects: Api.Project.Project[]
  values: EndpointFilterValues
  isFetching?: boolean
  exporting?: boolean
  onChange: (patch: Partial<EndpointFilterValues>) => void
  onReset: () => void
  onRefresh: () => void
  onExport: () => void
  onAI: () => void
}

/** 端点筛选：项目、搜索（防抖）、方法、来源、状态码、认证 */
export function EndpointFilters({
  projects,
  values,
  isFetching,
  exporting,
  onChange,
  onReset,
  onRefresh,
  onExport,
  onAI,
}: EndpointFiltersProps) {
  const [search, setSearch] = useState(values.q)
  const [prevQ, setPrevQ] = useState(values.q)

  if (values.q !== prevQ) {
    setPrevQ(values.q)
    setSearch(values.q)
  }

  useEffect(() => {
    if (search === values.q) return
    const timer = setTimeout(() => onChange({ q: search }), 350)
    return () => clearTimeout(timer)
  }, [search, values.q, onChange])

  const hasFilters = Boolean(
    values.projectId ||
    values.q ||
    values.method ||
    values.source ||
    values.status ||
    values.auth
  )

  return (
    <div className='flex flex-wrap items-center gap-2'>
      <Select
        value={values.projectId || ALL}
        onValueChange={(value) =>
          onChange({ projectId: value === ALL ? '' : value })
        }
      >
        <SelectTrigger size='sm' className='w-44' aria-label='按项目筛选'>
          <SelectValue placeholder='全部项目' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>全部项目</SelectItem>
          {projects.map((project) => (
            <SelectItem key={project.id} value={project.id}>
              {project.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>

      <Input
        value={search}
        onChange={(event) => setSearch(event.target.value)}
        placeholder='搜索 URL / 路径 / 参数'
        aria-label='搜索端点'
        className='h-9 w-full max-w-72'
      />

      <Select
        value={values.method || ALL}
        onValueChange={(value) =>
          onChange({ method: value === ALL ? '' : value })
        }
      >
        <SelectTrigger size='sm' className='w-28' aria-label='按方法筛选'>
          <SelectValue placeholder='方法' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>全部方法</SelectItem>
          {METHOD_OPTIONS.map((method) => (
            <SelectItem key={method} value={method}>
              {method}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>

      <Select
        value={values.source || ALL}
        onValueChange={(value) =>
          onChange({ source: value === ALL ? '' : value })
        }
      >
        <SelectTrigger size='sm' className='w-36' aria-label='按来源筛选'>
          <SelectValue placeholder='来源' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>全部来源</SelectItem>
          {SOURCE_OPTIONS.map((option) => (
            <SelectItem key={option.value} value={option.value}>
              {option.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>

      <Input
        value={values.status}
        onChange={(event) => onChange({ status: event.target.value })}
        placeholder='状态码'
        aria-label='状态码'
        inputMode='numeric'
        className='h-9 w-24'
      />

      <Select
        value={values.auth || ALL}
        onValueChange={(value) =>
          onChange({
            auth: (value === ALL ? '' : value) as '' | 'true' | 'false',
          })
        }
      >
        <SelectTrigger size='sm' className='w-28' aria-label='按认证筛选'>
          <SelectValue placeholder='认证' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>全部认证</SelectItem>
          <SelectItem value='true'>需认证</SelectItem>
          <SelectItem value='false'>公开</SelectItem>
        </SelectContent>
      </Select>

      {hasFilters ? (
        <Button type='button' variant='ghost' size='sm' onClick={onReset}>
          <XIcon />
          重置
        </Button>
      ) : null}

      <div className='ms-auto flex items-center gap-2'>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={onExport}
          disabled={exporting}
        >
          <DownloadIcon />
          {exporting ? '导出中…' : '导出 CSV'}
        </Button>
        <Button type='button' variant='outline' size='sm' onClick={onAI}>
          <SparklesIcon />
          AI 分析
        </Button>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          onClick={onRefresh}
          disabled={isFetching}
        >
          <RefreshCwIcon className={isFetching ? 'animate-spin' : ''} />
          刷新
        </Button>
      </div>
    </div>
  )
}
