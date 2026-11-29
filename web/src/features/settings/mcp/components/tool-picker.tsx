import { useMemo, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

type ToolPickerProps = {
  /** 输入框与复选框 id 前缀，页面内需唯一 */
  id: string
  tools: Api.MCP.ToolPolicy[]
  value: string[]
  onChange: (next: string[]) => void
  disabled?: boolean
}

/**
 * Token 的可调用工具多选：可搜索的复选框列表（含全选/清空）。
 * 选择结果按工具目录顺序归一化，避免顺序抖动。
 */
export function ToolPicker({
  id,
  tools,
  value,
  onChange,
  disabled = false,
}: ToolPickerProps) {
  const [keyword, setKeyword] = useState('')

  const selected = useMemo(() => new Set(value), [value])
  const filtered = useMemo(() => {
    const text = keyword.trim().toLowerCase()
    if (!text) return tools
    return tools.filter((tool) =>
      `${tool.name} ${tool.description}`.toLowerCase().includes(text)
    )
  }, [tools, keyword])

  function toggle(name: string, checked: boolean) {
    const next = new Set(selected)
    if (checked) next.add(name)
    else next.delete(name)
    onChange(
      tools.filter((tool) => next.has(tool.name)).map((tool) => tool.name)
    )
  }

  return (
    <div className='flex flex-col gap-2'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <Label htmlFor={`${id}-search`}>可调用工具</Label>
        <div className='flex items-center gap-1'>
          <span className='text-xs text-muted-foreground tabular-nums'>
            已选 {value.length} / {tools.length}
          </span>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='h-7 px-1.5 text-xs'
            disabled={disabled || tools.length === 0}
            onClick={() => onChange(tools.map((tool) => tool.name))}
          >
            全选
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='h-7 px-1.5 text-xs'
            disabled={disabled || value.length === 0}
            onClick={() => onChange([])}
          >
            清空
          </Button>
        </div>
      </div>

      <Input
        id={`${id}-search`}
        value={keyword}
        onChange={(event) => setKeyword(event.target.value)}
        placeholder='搜索工具名称 / 说明'
        aria-label='搜索可调用工具'
        className='h-9'
        disabled={disabled}
      />

      <div
        className='max-h-56 overflow-y-auto rounded-md border p-1'
        role='group'
        aria-label='可调用工具列表'
      >
        {filtered.length === 0 ? (
          <p className='px-2 py-6 text-center text-xs text-muted-foreground'>
            {tools.length === 0 ? '工具目录尚未加载' : '没有匹配的工具'}
          </p>
        ) : (
          <ul className='flex flex-col'>
            {filtered.map((tool) => (
              <li
                key={tool.name}
                className='flex items-start gap-2 rounded-sm px-2 py-1.5 hover:bg-accent'
              >
                <Checkbox
                  id={`${id}-${tool.name}`}
                  checked={selected.has(tool.name)}
                  disabled={disabled}
                  onCheckedChange={(checked) =>
                    toggle(tool.name, checked === true)
                  }
                  className='mt-0.5'
                />
                <label
                  htmlFor={`${id}-${tool.name}`}
                  className='min-w-0 flex-1 cursor-pointer'
                >
                  <span className='flex flex-wrap items-center gap-1.5'>
                    <span className='font-mono text-xs font-medium break-all'>
                      {tool.name}
                    </span>
                    <Badge
                      variant={tool.read_only ? 'secondary' : 'default'}
                      className='text-[10px]'
                    >
                      {tool.read_only ? '读' : '写'}
                    </Badge>
                  </span>
                  <span className='mt-0.5 block text-xs text-muted-foreground'>
                    {tool.description}
                  </span>
                </label>
              </li>
            ))}
          </ul>
        )}
      </div>

      <p className='text-xs text-muted-foreground'>
        未勾选任何工具时该 Token
        无法调用任何工具；关闭工具限制表示可调用全部已启用工具。
      </p>
    </div>
  )
}
