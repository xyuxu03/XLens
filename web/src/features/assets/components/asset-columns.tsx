import { type ColumnDef } from '@tanstack/react-table'
import { CopyIcon, MoreHorizontalIcon } from 'lucide-react'
import { formatFromNow } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { SeverityBadge } from '@/components/shared'
import { type AssetDimension } from '../utils'

export type AssetColumnContext = {
  onDetail: (asset: Api.Asset.Asset) => void
  onCopy: (asset: Api.Asset.Asset) => void
}

function attrChips(asset: Api.Asset.Asset, keys: string[]) {
  const entries = keys
    .filter(
      (key) => asset.attrs?.[key] !== undefined && asset.attrs?.[key] !== ''
    )
    .map((key) => `${key}: ${String(asset.attrs![key])}`)
  if (!entries.length) return <span className='text-muted-foreground'>—</span>
  return (
    <div
      className='flex flex-nowrap gap-1 overflow-hidden'
      title={entries.join(', ')}
    >
      {entries.slice(0, 4).map((entry) => (
        <Badge
          key={entry}
          variant='secondary'
          className='max-w-40 truncate font-mono text-xs font-normal'
        >
          {entry}
        </Badge>
      ))}
    </div>
  )
}

function valueCell(asset: Api.Asset.Asset, context: AssetColumnContext) {
  return (
    <button
      type='button'
      onClick={() => context.onDetail(asset)}
      className='block max-w-96 truncate text-start font-mono text-xs text-primary hover:underline'
      title={asset.value}
    >
      {asset.value}
    </button>
  )
}

function actionsCell(asset: Api.Asset.Asset, context: AssetColumnContext) {
  return (
    <div className='flex items-center justify-end gap-1'>
      <Button
        type='button'
        variant='link'
        size='sm'
        className='h-8 px-1'
        onClick={() => context.onDetail(asset)}
      >
        详情
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type='button'
            variant='ghost'
            size='icon'
            className='size-8'
            aria-label={`更多资产操作：${asset.value}`}
          >
            <MoreHorizontalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align='end' className='w-36'>
          <DropdownMenuItem onSelect={() => context.onDetail(asset)}>
            查看详情
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => context.onCopy(asset)}>
            <CopyIcon />
            复制资产值
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

const lastSeenColumn: ColumnDef<Api.Asset.Asset> = {
  accessorKey: 'last_seen',
  header: '最近发现',
  enableSorting: false,
  cell: ({ row }) => (
    <span
      className='text-xs whitespace-nowrap text-muted-foreground'
      title={row.original.last_seen}
    >
      {formatFromNow(row.original.last_seen)}
    </span>
  ),
  meta: { className: 'w-28' },
}

const actionsColumn = (
  context: AssetColumnContext
): ColumnDef<Api.Asset.Asset> => ({
  id: 'actions',
  header: () => <span className='sr-only'>操作</span>,
  enableSorting: false,
  enableHiding: false,
  cell: ({ row }) => actionsCell(row.original, context),
  meta: { className: 'w-28' },
})

/** 可写角色使用的选择列 */
export const assetSelectColumn: ColumnDef<Api.Asset.Asset> = {
  id: 'select',
  header: ({ table }) => (
    <Checkbox
      checked={
        table.getIsAllPageRowsSelected() ||
        (table.getIsSomePageRowsSelected() && 'indeterminate')
      }
      onCheckedChange={(value) => table.toggleAllPageRowsSelected(!!value)}
      aria-label='全选本页'
      className='translate-y-0.5'
    />
  ),
  cell: ({ row }) => (
    <Checkbox
      checked={row.getIsSelected()}
      onCheckedChange={(value) => row.toggleSelected(!!value)}
      aria-label={`选择资产 ${row.original.value}`}
      className='translate-y-0.5'
    />
  ),
  enableSorting: false,
  enableHiding: false,
}

/** 按维度 preset 生成列定义 */
export function buildAssetColumns(
  dimension: AssetDimension,
  context: AssetColumnContext
): ColumnDef<Api.Asset.Asset>[] {
  if (dimension.preset === 'vulnerability') {
    return [
      {
        id: 'name',
        header: '漏洞名称',
        enableSorting: false,
        cell: ({ row }) => {
          const asset = row.original
          const name = String(asset.attrs?.name ?? asset.value)
          const templateId = asset.attrs?.template_id
            ? String(asset.attrs.template_id)
            : ''
          const cve = asset.attrs?.cve ? String(asset.attrs.cve) : ''
          return (
            <div className='flex min-w-0 flex-col gap-0.5'>
              <button
                type='button'
                onClick={() => context.onDetail(asset)}
                className='truncate text-start text-sm font-medium text-primary hover:underline'
                title={name}
              >
                {name}
              </button>
              <span className='flex gap-2 text-xs text-muted-foreground'>
                {templateId ? (
                  <span className='font-mono'>{templateId}</span>
                ) : null}
                {cve ? (
                  <span className='font-mono text-destructive'>{cve}</span>
                ) : null}
              </span>
            </div>
          )
        },
      },
      {
        id: 'severity',
        header: '严重度',
        enableSorting: false,
        cell: ({ row }) => (
          <SeverityBadge
            severity={String(row.original.attrs?.severity ?? '')}
          />
        ),
        meta: { className: 'w-24' },
      },
      {
        id: 'target',
        header: '目标',
        enableSorting: false,
        cell: ({ row }) => (
          <span
            className='block max-w-80 truncate font-mono text-xs text-muted-foreground'
            title={String(
              row.original.attrs?.matched_url ??
                row.original.value.split('@')[1] ??
                row.original.value
            )}
          >
            {String(
              row.original.attrs?.matched_url ??
                row.original.value.split('@')[1] ??
                row.original.value
            )}
          </span>
        ),
      },
      {
        id: 'cvss',
        header: 'CVSS',
        enableSorting: false,
        cell: ({ row }) =>
          row.original.attrs?.cvss ? (
            <span className='font-mono text-xs tabular-nums'>
              {String(row.original.attrs.cvss)}
            </span>
          ) : (
            <span className='text-muted-foreground'>—</span>
          ),
        meta: { className: 'w-16' },
      },
      lastSeenColumn,
      actionsColumn(context),
    ]
  }

  if (dimension.preset === 'site') {
    return [
      {
        accessorKey: 'value',
        header: dimension.key === 'url' ? 'URL' : '站点',
        enableSorting: false,
        cell: ({ row }) => valueCell(row.original, context),
      },
      {
        id: 'title',
        header: '标题 / 状态',
        enableSorting: false,
        cell: ({ row }) => {
          const title = row.original.attrs?.title
            ? String(row.original.attrs.title)
            : ''
          const status =
            row.original.attrs?.status_code ?? row.original.attrs?.status
          return (
            <div className='flex max-w-80 items-center gap-2'>
              {status ? (
                <Badge variant='outline' className='font-mono text-xs'>
                  {String(status)}
                </Badge>
              ) : null}
              <span className='truncate text-sm' title={title}>
                {title || '—'}
              </span>
            </div>
          )
        },
      },
      {
        id: 'tech',
        header: '指纹',
        enableSorting: false,
        cell: ({ row }) => {
          const tech =
            row.original.attrs?.technologies ??
            row.original.attrs?.tech ??
            row.original.attrs?.webserver
          const list = Array.isArray(tech) ? tech : tech ? [tech] : []
          if (!list.length)
            return <span className='text-muted-foreground'>—</span>
          return (
            <div
              className='flex flex-nowrap gap-1 overflow-hidden'
              title={list.join(', ')}
            >
              {list.slice(0, 4).map((item) => (
                <Badge
                  key={String(item)}
                  variant='secondary'
                  className='font-mono text-xs font-normal'
                >
                  {String(item)}
                </Badge>
              ))}
            </div>
          )
        },
      },
      lastSeenColumn,
      actionsColumn(context),
    ]
  }

  if (dimension.preset === 'subdomain') {
    return [
      {
        accessorKey: 'value',
        header: '域名',
        enableSorting: false,
        cell: ({ row }) => valueCell(row.original, context),
      },
      {
        accessorKey: 'type',
        header: '类型',
        enableSorting: false,
        cell: ({ row }) => (
          <Badge variant='outline' className='font-mono text-xs'>
            {row.original.type}
          </Badge>
        ),
        meta: { className: 'w-24' },
      },
      {
        id: 'attrs',
        header: '解析 / 属性',
        enableSorting: false,
        cell: ({ row }) =>
          attrChips(row.original, ['ips', 'ip', 'cname', 'record_type']),
      },
      lastSeenColumn,
      actionsColumn(context),
    ]
  }

  if (dimension.preset === 'endpoint') {
    return [
      {
        accessorKey: 'value',
        header: '端点',
        enableSorting: false,
        cell: ({ row }) => valueCell(row.original, context),
      },
      {
        id: 'attrs',
        header: '属性',
        enableSorting: false,
        cell: ({ row }) =>
          attrChips(row.original, [
            'method',
            'status_code',
            'auth_required',
            'params',
          ]),
      },
      lastSeenColumn,
      actionsColumn(context),
    ]
  }

  return [
    {
      accessorKey: 'value',
      header: '值',
      enableSorting: false,
      cell: ({ row }) => valueCell(row.original, context),
    },
    {
      id: 'attrs',
      header: '属性',
      enableSorting: false,
      cell: ({ row }) =>
        attrChips(
          row.original,
          row.original.attrs ? Object.keys(row.original.attrs).slice(0, 4) : []
        ),
    },
    lastSeenColumn,
    actionsColumn(context),
  ]
}
