import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { fetchBulkDeleteAssets, queryKeys } from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { BulkActionBar } from '@/components/shared'

type AssetBulkBarProps = {
  selected: Api.Asset.Asset[]
  filteredCount: number
  canCruise?: boolean
  onRiskCruise?: () => void
  onClearSelection: () => void
}

/** 资产跨页选择：批量删除（关系边一并删除） */
export function AssetBulkBar({
  selected,
  filteredCount,
  canCruise,
  onRiskCruise,
  onClearSelection,
}: AssetBulkBarProps) {
  const queryClient = useQueryClient()
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)

  async function handleDelete() {
    setDeleting(true)
    try {
      const result = await fetchBulkDeleteAssets(
        selected.map((asset) => asset.id)
      )
      toast.success(`已删除 ${result.deleted ?? selected.length} 条资产`)
      onClearSelection()
      await queryClient.invalidateQueries({ queryKey: queryKeys.assets.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '批量删除失败'))
    } finally {
      setDeleting(false)
      setConfirmOpen(false)
    }
  }

  return (
    <>
      <BulkActionBar
        selectedCount={selected.length}
        onClearSelection={onClearSelection}
        notice={`当前选择仅覆盖已加载的行，操作只作用于选中项（共 ${filteredCount} 条）`}
      >
        {canCruise && onRiskCruise ? (
          <Button
            type='button'
            variant='default'
            size='sm'
            onClick={onRiskCruise}
          >
            风险巡航
          </Button>
        ) : null}
        <Button
          type='button'
          variant='destructive'
          size='sm'
          disabled={deleting}
          onClick={() => setConfirmOpen(true)}
        >
          批量删除
        </Button>
      </BulkActionBar>

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title='批量删除资产'
        desc={`删除选中的 ${selected.length} 条资产及其关系边？该操作不可恢复。`}
        confirmText='全部删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void handleDelete()}
      />
    </>
  )
}
