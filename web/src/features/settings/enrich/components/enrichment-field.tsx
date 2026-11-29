import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

type EnrichmentFieldProps = {
  id: string
  label: string
  description: string
  configured: boolean
  value: string
  placeholder: string
  disabled?: boolean
  clearing?: boolean
  onChange: (value: string) => void
  onClear: () => void
}

/** 单个凭证输入：状态徽标 + 密码输入 + 已配置时的清除按钮。 */
export function EnrichmentField({
  id,
  label,
  description,
  configured,
  value,
  placeholder,
  disabled = false,
  clearing = false,
  onChange,
  onClear,
}: EnrichmentFieldProps) {
  return (
    <div className='flex flex-col gap-3 rounded-lg border p-4'>
      <div className='flex items-start justify-between gap-3'>
        <div className='space-y-1'>
          <Label htmlFor={id}>{label}</Label>
          <p className='text-xs text-muted-foreground'>{description}</p>
        </div>
        <Badge variant={configured ? 'default' : 'outline'}>
          {configured ? '已配置' : '未配置'}
        </Badge>
      </div>

      <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
        <Input
          id={id}
          type='password'
          value={value}
          onChange={(event) => onChange(event.target.value)}
          placeholder={configured ? '已配置，留空保留当前值' : placeholder}
          disabled={disabled || clearing}
          autoComplete='new-password'
        />
        {configured ? (
          <Button
            type='button'
            variant='outline'
            size='sm'
            className='sm:shrink-0'
            disabled={disabled || clearing}
            onClick={onClear}
          >
            {clearing ? '清除中…' : '清除'}
          </Button>
        ) : null}
      </div>
    </div>
  )
}
