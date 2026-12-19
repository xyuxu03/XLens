import { memo } from 'react'
import { useDebouncedSearch } from '@/hooks/use-debounced-search'
import { Input } from '@/components/ui/input'

type DebouncedSearchInputProps = {
  /** 外部受控值（URL / 路由 search） */
  value: string
  /** 防抖后提交；Enter / 清空会立即提交 */
  onChange: (value: string) => void
  placeholder?: string
  ariaLabel?: string
  id?: string
  className?: string
  delay?: number
}

/**
 * 表格搜索输入框：把输入状态封装在组件内部，
 * 用户连续输入时只重渲染输入框本身，不会带着整张表重绘。
 */
export const DebouncedSearchInput = memo(function DebouncedSearchInput({
  value,
  onChange,
  placeholder,
  ariaLabel,
  id,
  className,
  delay,
}: DebouncedSearchInputProps) {
  const search = useDebouncedSearch(value, onChange, delay)

  return (
    <Input
      {...search.inputProps}
      id={id}
      placeholder={placeholder}
      aria-label={ariaLabel}
      className={className}
    />
  )
})
