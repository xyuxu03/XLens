import { Fragment, type ReactNode } from 'react'
import type { Virtualizer } from '@tanstack/react-virtual'

export type VirtualTableBodyProps = {
  /** 当前页行数 */
  rowCount: number
  /** 与滚动容器绑定的虚拟器实例 */
  virtualizer: Virtualizer<HTMLDivElement, Element>
  /**
   * 渲染一行。必须把 `measureElement` 挂到 `<tr ref>` 上，
   * 并透传 `data-index`，否则动态行高无法测量。
   */
  renderRow: (
    index: number,
    measureElement: (element: Element | null) => void
  ) => ReactNode
  className?: string
}

/**
 * 虚拟化 `<tbody>`：用上下两个占位行撑开滚动高度，只渲染视口附近的行。
 * 调用方需使用 `useVirtualList` 并把同一个滚动容器交给虚拟器。
 */
export function VirtualTableBody({
  rowCount,
  virtualizer,
  renderRow,
  className,
}: VirtualTableBodyProps) {
  if (rowCount <= 0) return null

  const items = virtualizer.getVirtualItems()
  const paddingTop = items.length ? items[0]!.start : 0
  const paddingBottom = items.length
    ? virtualizer.getTotalSize() - items[items.length - 1]!.end
    : 0

  return (
    <tbody className={className}>
      {paddingTop > 0 ? (
        <tr aria-hidden='true' style={{ height: paddingTop }} />
      ) : null}
      {items.map((item) => (
        <Fragment key={item.key}>
          {renderRow(item.index, virtualizer.measureElement)}
        </Fragment>
      ))}
      {paddingBottom > 0 ? (
        <tr aria-hidden='true' style={{ height: paddingBottom }} />
      ) : null}
    </tbody>
  )
}
