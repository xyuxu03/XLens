import { useState } from 'react'
import { DownloadIcon, LoaderCircleIcon } from 'lucide-react'
import { toast } from 'sonner'
import { downloadBlob } from '@/lib/download'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  fetchAssetsExport,
  type AssetsExportFormat,
  type AssetsExportParams,
} from '../../api/assets-export'

type AssetsExportButtonProps = {
  params: AssetsExportParams
  /** 下载文件名（不含扩展名）；默认 xlens-assets */
  basename?: string
  disabled?: boolean
}

const FORMATS: AssetsExportFormat[] = ['csv', 'xlsx', 'json']
const FORMAT_LABELS: Record<AssetsExportFormat, string> = {
  csv: 'CSV',
  xlsx: 'Excel',
  json: 'JSON',
}

/**
 * 当前过滤条件 → GET /assets/export 浏览器下载。
 *
 * 永不包含 include_secrets：控制台导出走服务端默认脱敏，与只读接口
 * 的口径一致；也没有“另存明文”入口（那是 system_admin 专门的运维
 * 路径，不进前端）。
 */
export function AssetsExportButton({
  params,
  basename = 'xlens-assets',
  disabled = false,
}: AssetsExportButtonProps) {
  const [format, setFormat] = useState<AssetsExportFormat>('csv')
  const [busy, setBusy] = useState(false)

  async function download() {
    setBusy(true)
    try {
      const blob = await fetchAssetsExport(params, format)
      downloadBlob(blob, `${basename}-${Date.now()}.${format}`)
      toast.success(`已导出 ${FORMAT_LABELS[format]}`)
    } catch (error) {
      toast.error(getErrorMessage(error, '导出失败'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className='flex items-center gap-2'>
      <Select
        value={format}
        onValueChange={(value) => setFormat(value as AssetsExportFormat)}
      >
        <SelectTrigger className='h-9 w-25' aria-label='导出格式'>
          <SelectValue />
        </SelectTrigger>
        <SelectContent align='end'>
          {FORMATS.map((item) => (
            <SelectItem key={item} value={item}>
              {FORMAT_LABELS[item]}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Button
        type='button'
        variant='outline'
        size='sm'
        className='h-9'
        disabled={disabled || busy}
        onClick={() => void download()}
      >
        {busy ? (
          <LoaderCircleIcon className='animate-spin' aria-hidden='true' />
        ) : (
          <DownloadIcon aria-hidden='true' />
        )}
        导出
      </Button>
    </div>
  )
}
