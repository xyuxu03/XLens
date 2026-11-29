import { cn } from '@/lib/utils'

type SettingsSectionProps = React.ComponentProps<'section'> & {
  title: React.ReactNode
  description?: React.ReactNode
  actions?: React.ReactNode
  children: React.ReactNode
}

/** 设置页统一区块：标题 + 说明 + 右侧操作 + 内容 */
export function SettingsSection({
  title,
  description,
  actions,
  children,
  className,
  ...props
}: SettingsSectionProps) {
  return (
    <section className={cn('flex flex-col gap-4', className)} {...props}>
      <div className='flex flex-wrap items-start justify-between gap-3'>
        <div className='space-y-1'>
          <h2 className='text-lg leading-tight font-semibold'>{title}</h2>
          {description != null && (
            <p className='max-w-3xl text-sm text-muted-foreground'>
              {description}
            </p>
          )}
        </div>
        {actions && (
          <div className='flex flex-wrap items-center gap-2'>{actions}</div>
        )}
      </div>
      {children}
    </section>
  )
}
