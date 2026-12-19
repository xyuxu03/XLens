import { useEffect, useState } from 'react'

/** 统一防抖时长：输入停止 300ms 后才提交筛选 */
export const DEFAULT_DEBOUNCE_MS = 300

/**
 * 防抖值：`value` 停止变化 `delay` 毫秒后才更新返回值。
 *
 * 清空（空字符串）时立即同步，避免用户清空搜索框后还要等待防抖。
 * 组件卸载时会清理定时器。
 */
export function useDebouncedValue<T>(value: T, delay = DEFAULT_DEBOUNCE_MS): T {
  const [debounced, setDebounced] = useState(value)

  useEffect(() => {
    if (Object.is(value, debounced)) return
    const timer = setTimeout(() => setDebounced(value), delay)
    return () => clearTimeout(timer)
  }, [value, delay, debounced])

  return debounced
}
