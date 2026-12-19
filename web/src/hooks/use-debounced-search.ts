import {
  type ChangeEvent,
  type CompositionEvent,
  type KeyboardEvent,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react'
import { DEFAULT_DEBOUNCE_MS } from './use-debounced-value'

type InputChangeHandler = (event: ChangeEvent<HTMLInputElement>) => void
type InputKeyDownHandler = (event: KeyboardEvent<HTMLInputElement>) => void
type InputCompositionHandler = (
  event: CompositionEvent<HTMLInputElement>
) => void

export type DebouncedSearchBindings = {
  /** 输入框当前值（输入法组合期间也会实时更新） */
  value: string
  /** 直接写入输入框值，不会立即提交 */
  setValue: (next: string) => void
  /** 立即提交（Enter、下拉切换等），不等待防抖 */
  commit: (next?: string) => void
  /** 立即清空并提交 */
  reset: () => void
  /** 是否处于输入法组合状态 */
  composing: boolean
  /** 可直接展开到 `<Input />` 上的属性 */
  inputProps: {
    value: string
    onChange: InputChangeHandler
    onKeyDown: InputKeyDownHandler
    onCompositionStart: InputCompositionHandler
    onCompositionEnd: InputCompositionHandler
  }
}

/**
 * 受控搜索框：输入防抖提交，Enter 立即提交，清空立即提交。
 *
 * 中文输入法组合期间不触发搜索，组合结束后再按正常防抖提交。
 * 外部 value（重置、深链、URL 同步）变化时会回填输入框。
 */
export function useDebouncedSearch(
  value: string,
  onChange: (value: string) => void,
  delay = DEFAULT_DEBOUNCE_MS
): DebouncedSearchBindings {
  const [input, setInput] = useState(value)
  const [composing, setComposing] = useState(false)
  const [prevValue, setPrevValue] = useState(value)
  const onChangeRef = useRef(onChange)
  const inputRef = useRef(input)
  const composingRef = useRef(false)

  // 外部值变化时在渲染期同步输入框，避免级联 effect
  if (value !== prevValue) {
    setPrevValue(value)
    setInput(value)
  }

  useEffect(() => {
    onChangeRef.current = onChange
  }, [onChange])

  useEffect(() => {
    inputRef.current = input
  }, [input])

  useEffect(() => {
    if (composing) return
    if (input === value) return
    const timer = setTimeout(() => onChangeRef.current(input), delay)
    return () => clearTimeout(timer)
  }, [input, value, delay, composing])

  const commit = useCallback((next?: string) => {
    const target = next ?? inputRef.current
    setInput(target)
    onChangeRef.current(target)
  }, [])

  const reset = useCallback(() => {
    commit('')
  }, [commit])

  const handleChange = useCallback((event: ChangeEvent<HTMLInputElement>) => {
    const next = event.target.value
    setInput(next)
    // 清空立即提交；输入法组合期间不触发中间搜索
    if (!next && !composingRef.current) {
      onChangeRef.current('')
    }
  }, [])

  const handleKeyDown = useCallback(
    (event: KeyboardEvent<HTMLInputElement>) => {
      if (event.key !== 'Enter' || event.shiftKey) return
      // 输入法确认候选词时也会触发 Enter，不能当作提交
      if (composingRef.current || event.nativeEvent.isComposing) return
      event.preventDefault()
      onChangeRef.current(event.currentTarget.value)
    },
    []
  )

  const handleCompositionStart = useCallback(
    (_event: CompositionEvent<HTMLInputElement>) => {
      composingRef.current = true
      setComposing(true)
    },
    []
  )

  const handleCompositionEnd = useCallback(
    (_event: CompositionEvent<HTMLInputElement>) => {
      composingRef.current = false
      setComposing(false)
    },
    []
  )

  return {
    value: input,
    setValue: setInput,
    commit,
    reset,
    composing,
    inputProps: {
      value: input,
      onChange: handleChange,
      onKeyDown: handleKeyDown,
      onCompositionStart: handleCompositionStart,
      onCompositionEnd: handleCompositionEnd,
    },
  }
}
