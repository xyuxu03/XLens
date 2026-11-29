import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { type ColumnDef } from '@tanstack/react-table'
import {
  fetchDictionarySource,
  fetchExportDictionary,
  fetchSaveDictionary,
  queryKeys,
  uploadDictionary,
} from '@/api'
import {
  DownloadIcon,
  FileEditIcon,
  LoaderCircleIcon,
  RefreshCwIcon,
  UploadIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { DetailSheet } from '@/components/shared'
import { useDictionaries, useDictionaryPreview } from '../query'
import { DICT_NAMES, saveBlob } from '../utils'

type DictionariesTabProps = {
  canWrite: boolean
}

const PAGE_SIZE = 100

export function DictionariesTab({ canWrite }: DictionariesTabProps) {
  const queryClient = useQueryClient()
  const [name, setName] =
    useState<Api.Rules.Dictionary['name']>('subdomain-brute')
  const [searchText, setSearchText] = useState('')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(0)
  const [sourceOpen, setSourceOpen] = useState(false)
  const [sourceText, setSourceText] = useState('')
  const [sourcePrevKey, setSourcePrevKey] = useState('')
  const [saving, setSaving] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [exporting, setExporting] = useState(false)
  const fileRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const timer = setTimeout(() => {
      setSearch(searchText)
      setPage(0)
    }, 300)
    return () => clearTimeout(timer)
  }, [searchText])

  const params = useMemo(
    () => ({
      name,
      search: search.trim() || undefined,
      offset: page * PAGE_SIZE,
      limit: PAGE_SIZE,
    }),
    [name, search, page]
  )
  const dictsQuery = useDictionaries()
  const previewQuery = useDictionaryPreview(params)
  const dicts = dictsQuery.data?.items ?? []
  const words = previewQuery.data?.items ?? []
  const total = previewQuery.data?.total ?? 0
  const current = dicts.find((item) => item.name === name)

  const sourceQuery = useQuery({
    queryKey: ['rules', 'dictionary-source', name],
    queryFn: () => fetchDictionarySource(name),
    enabled: sourceOpen,
  })
  if (sourceOpen && sourceQuery.data && sourcePrevKey !== name) {
    setSourcePrevKey(name)
    setSourceText(sourceQuery.data.content)
  }

  const rows = words.map((word, index) => ({
    index: page * PAGE_SIZE + index + 1,
    word,
  }))

  const columns: ColumnDef<{ index: number; word: string }>[] = [
    {
      id: 'index',
      header: '#',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs text-muted-foreground tabular-nums'>
          {row.original.index}
        </span>
      ),
      meta: { className: 'w-20' },
    },
    {
      id: 'word',
      header: '条目',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-sm'>{row.original.word}</span>
      ),
    },
  ]

  async function saveSource() {
    if (!sourceText.trim()) {
      toast.error('字典内容不能为空')
      return
    }
    setSaving(true)
    try {
      const result = await fetchSaveDictionary(name, sourceText)
      toast.success(`字典已保存，共 ${result.count} 行`)
      setSourceOpen(false)
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '保存字典失败'))
    } finally {
      setSaving(false)
    }
  }

  async function upload(file: File) {
    setUploading(true)
    try {
      const result = await uploadDictionary(name, file)
      toast.success(`字典已上传，${result.count} 行`)
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '上传字典失败'))
    } finally {
      setUploading(false)
    }
  }

  async function exportDict() {
    setExporting(true)
    try {
      const blob = await fetchExportDictionary(name)
      saveBlob(blob, `${name}.txt`)
      toast.success('字典已导出')
    } catch (error) {
      toast.error(getErrorMessage(error, '导出字典失败'))
    } finally {
      setExporting(false)
    }
  }

  return (
    <div className='flex flex-col gap-3'>
      <div className='flex flex-wrap items-center gap-2'>
        <Select
          value={name}
          onValueChange={(value) => {
            setName(value as Api.Rules.Dictionary['name'])
            setPage(0)
            setSearch('')
            setSearchText('')
          }}
        >
          <SelectTrigger size='sm' className='w-48' aria-label='字典'>
            <SelectValue placeholder='选择字典' />
          </SelectTrigger>
          <SelectContent>
            {DICT_NAMES.map((item) => (
              <SelectItem key={item.value} value={item.value}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Input
          value={searchText}
          onChange={(event) => setSearchText(event.target.value)}
          placeholder='搜索词条'
          aria-label='搜索词条'
          className='h-9 w-full max-w-56'
        />
        <div className='flex items-center gap-2 text-xs text-muted-foreground'>
          <span>共 {total.toLocaleString('zh-CN')} 行</span>
          {current?.custom ? (
            <Badge variant='secondary' className='text-xs'>
              自定义
            </Badge>
          ) : null}
        </div>

        <div className='ms-auto flex flex-wrap items-center gap-2'>
          {canWrite ? (
            <>
              <input
                ref={fileRef}
                type='file'
                accept='.txt,text/plain'
                className='hidden'
                onChange={(event) => {
                  const file = event.target.files?.[0]
                  if (file) void upload(file)
                  event.target.value = ''
                }}
              />
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => fileRef.current?.click()}
                disabled={uploading}
              >
                {uploading ? (
                  <LoaderCircleIcon className='animate-spin' />
                ) : (
                  <UploadIcon />
                )}
                上传 TXT
              </Button>
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => setSourceOpen(true)}
              >
                <FileEditIcon />
                编辑内容
              </Button>
            </>
          ) : null}
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void exportDict()}
            disabled={exporting}
          >
            {exporting ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <DownloadIcon />
            )}
            导出
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() => void previewQuery.refetch()}
            disabled={previewQuery.isFetching}
          >
            <RefreshCwIcon
              className={previewQuery.isFetching ? 'animate-spin' : ''}
            />
            刷新
          </Button>
        </div>
      </div>

      <ServerDataTable
        caption='字典预览'
        columns={columns}
        data={rows}
        total={total}
        pagination={{ pageIndex: page, pageSize: PAGE_SIZE }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({ pageIndex: page, pageSize: PAGE_SIZE })
              : updater
          setPage(next.pageIndex)
        }}
        pageSizes={[PAGE_SIZE]}
        isLoading={previewQuery.isLoading}
        isFetching={previewQuery.isFetching}
        error={previewQuery.error instanceof Error ? previewQuery.error : null}
        onRetry={() => void previewQuery.refetch()}
        emptyMessage='字典为空，可上传 TXT 或直接编辑内容'
        getRowId={(row) => String(row.index)}
      />

      <DetailSheet
        open={sourceOpen}
        onOpenChange={setSourceOpen}
        title={`编辑字典 · ${current?.title ?? name}`}
        description='每行一个词条；保存后立即生效。'
        width='2xl'
        footer={
          canWrite ? (
            <div className='flex justify-end gap-2'>
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => setSourceOpen(false)}
                disabled={saving}
              >
                取消
              </Button>
              <Button
                type='button'
                size='sm'
                onClick={() => void saveSource()}
                disabled={saving}
              >
                {saving ? <LoaderCircleIcon className='animate-spin' /> : null}
                保存
              </Button>
            </div>
          ) : null
        }
      >
        {sourceQuery.isLoading ? (
          <p className='text-sm text-muted-foreground'>正在加载字典…</p>
        ) : (
          <Textarea
            value={sourceText}
            onChange={(event) => setSourceText(event.target.value)}
            rows={22}
            className='font-mono text-xs'
            spellCheck={false}
            aria-label='字典内容'
          />
        )}
      </DetailSheet>
    </div>
  )
}
