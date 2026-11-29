import { toast } from 'sonner'

export function getErrorMessage(
  error: unknown,
  fallback = '操作失败，请稍后重试'
) {
  return error instanceof Error && error.message ? error.message : fallback
}

export function handleServerError(error: unknown) {
  if (import.meta.env.DEV) {
    // eslint-disable-next-line no-console
    console.error(error)
  }
  toast.error(getErrorMessage(error))
}
