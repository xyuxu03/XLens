import type { WatchSource } from 'vue';
import { computed, ref, watch } from 'vue';

/**
 * 客户端分页 composable：封装 page/pageSize/paged/total + 搜索/过滤变化时重置回第 1 页。
 * 收敛各表格页重复的 slice + watch 样板，统一 el-pagination 标准 props。
 *
 * @param source 已过滤的完整列表 getter（分页前数据）
 * @param opts.pageSize 默认页大小（20）
 * @param opts.pageSizes 页大小可选项（[20,50,100]）
 * @param opts.resetOn 重置 page 的触发源；默认监听 source 结果变化，
 *                     可传搜索 ref 数组（如 [search, statusFilter]）保持与原 watch 等价语义
 */
export function useTablePage<T>(
  source: () => T[],
  opts?: {
    pageSize?: number
    pageSizes?: number[]
    resetOn?: WatchSource<unknown> | WatchSource<unknown>[]
  },
) {
  const page = ref(1)
  const pageSize = ref(opts?.pageSize ?? 20)
  const pageSizes = opts?.pageSizes ?? [20, 50, 100]

  const paged = computed(() => {
    const start = (page.value - 1) * pageSize.value
    return source().slice(start, start + pageSize.value)
  })
  const total = computed(() => source().length)

  // 搜索/过滤条件变化时回到第 1 页（与各页原 watch 语义一致）
  watch(opts?.resetOn ?? source, () => {
    page.value = 1
  })

  return { page, pageSize, paged, total, pageSizes }
}
