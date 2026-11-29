import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  fetchCreateNucleiTemplate,
  fetchNucleiTemplateSource,
  fetchUpdateNucleiTemplate,
  queryKeys,
} from '@/api'
import { LoaderCircleIcon, SaveIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { DetailSheet } from '@/components/shared'
import { NEW_TEMPLATE_YAML } from '../utils'

type TemplateSourceSheetProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** null 表示新建 */
  template: Api.Rules.Template | null
  canWrite: boolean
}

/** Nuclei 模板源码查看 / 编辑 / 新建 */
export function TemplateSourceSheet({
  open,
  onOpenChange,
  template,
  canWrite,
}: TemplateSourceSheetProps) {
  const queryClient = useQueryClient()
  const isNew = template === null
  const [path, setPath] = useState(
    template?.path ?? 'custom/xlens-custom-template.yaml'
  )
  const [source, setSource] = useState(NEW_TEMPLATE_YAML)
  const [prevKey, setPrevKey] = useState(`${open}:${template?.path ?? 'new'}`)
  const [saving, setSaving] = useState(false)

  const key = `${open}:${template?.path ?? 'new'}`
  if (key !== prevKey) {
    setPrevKey(key)
    if (open) {
      setPath(template?.path ?? 'custom/xlens-custom-template.yaml')
      setSource(template ? '' : NEW_TEMPLATE_YAML)
    }
  }

  const sourceQuery = useQuery({
    queryKey: ['rules', 'template-source', template?.path],
    queryFn: () => fetchNucleiTemplateSource(template!.path),
    enabled: open && !isNew && Boolean(template?.path),
  })

  // 加载完成后回填源码（受控 textarea 首次为空时同步）
  const loadedSource = sourceQuery.data?.source
  if (loadedSource !== undefined && !source && !isNew) {
    setSource(loadedSource)
  }

  const editable = canWrite && (isNew || Boolean(sourceQuery.data?.managed))

  async function save() {
    if (!path.trim() || !source.trim()) {
      toast.error('路径和源码不能为空')
      return
    }
    setSaving(true)
    try {
      if (isNew) {
        await fetchCreateNucleiTemplate({ path: path.trim(), source })
      } else {
        await fetchUpdateNucleiTemplate({ path: path.trim(), source })
      }
      toast.success('模板已保存并刷新索引')
      onOpenChange(false)
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '保存模板失败'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <DetailSheet
      open={open}
      onOpenChange={onOpenChange}
      title={
        isNew
          ? '新建 Nuclei 模板'
          : `${editable ? '编辑' : '查看'} ${template?.id ?? ''}`
      }
      description={
        isNew ? '保存到受管 custom/ 目录，并自动重建模板索引。' : template?.path
      }
      width='2xl'
      footer={
        editable ? (
          <div className='flex justify-end gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => onOpenChange(false)}
            >
              取消
            </Button>
            <Button
              type='button'
              size='sm'
              onClick={() => void save()}
              disabled={saving}
            >
              {saving ? (
                <LoaderCircleIcon className='animate-spin' />
              ) : (
                <SaveIcon />
              )}
              保存
            </Button>
          </div>
        ) : null
      }
    >
      <div className='flex flex-col gap-3'>
        {!isNew ? (
          <div className='flex flex-wrap items-center gap-2'>
            <Badge variant='outline' className='font-mono text-xs'>
              {template?.severity}
            </Badge>
            <Badge variant='secondary' className='text-xs'>
              {template?.origin === 'custom' ? '自建/移植' : '官方模板'}
            </Badge>
            <Badge variant='outline' className='text-xs'>
              {template?.enabled ? '已启用' : '已禁用'}
            </Badge>
            <Badge variant='outline' className='text-xs'>
              {template?.managed ? '受管' : '只读'}
            </Badge>
          </div>
        ) : null}

        <div className='flex flex-col gap-1.5'>
          <Label htmlFor='template-path'>相对路径</Label>
          <Input
            id='template-path'
            value={path}
            onChange={(event) => setPath(event.target.value)}
            disabled={!editable}
            className='font-mono text-xs'
          />
        </div>

        {sourceQuery.isLoading ? (
          <p className='text-sm text-muted-foreground'>正在加载源码…</p>
        ) : (
          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='template-source'>YAML 源码</Label>
            <Textarea
              id='template-source'
              value={source}
              onChange={(event) => setSource(event.target.value)}
              readOnly={!editable}
              rows={22}
              className='font-mono text-xs'
              spellCheck={false}
            />
          </div>
        )}
      </div>
    </DetailSheet>
  )
}
