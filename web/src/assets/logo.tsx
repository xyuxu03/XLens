import { type ImgHTMLAttributes } from 'react'
import { cn } from '@/lib/utils'

export function Logo({
  className,
  ...props
}: ImgHTMLAttributes<HTMLImageElement>) {
  return (
    <img
      src='/images/xlens-icon.png'
      alt='XLens'
      className={cn(
        'size-6 shrink-0 rounded-sm bg-white object-contain',
        className
      )}
      {...props}
    />
  )
}
