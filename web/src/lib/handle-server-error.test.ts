import { AxiosError } from 'axios'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { isRequestCanceled } from '@/api/errors'
import { getErrorMessage, handleServerError } from './handle-server-error'

const toastError = vi.hoisted(() => vi.fn())

vi.mock('sonner', () => ({
  toast: {
    error: toastError,
  },
}))

beforeEach(() => {
  vi.mocked(toastError).mockClear()
})

describe('getErrorMessage', () => {
  it('uses the message of an Error instance', () => {
    expect(getErrorMessage(new Error('network down'))).toBe('network down')
  })

  it('falls back for values that are not Error instances', () => {
    const fallback = '操作失败，请稍后重试'

    expect(getErrorMessage('boom')).toBe(fallback)
    expect(getErrorMessage({ status: 500 })).toBe(fallback)
    expect(getErrorMessage(null)).toBe(fallback)
    expect(getErrorMessage(undefined)).toBe(fallback)
  })

  it('falls back when an Error has an empty message', () => {
    expect(getErrorMessage(new Error(''))).toBe('操作失败，请稍后重试')
  })

  it('supports a custom fallback message', () => {
    expect(getErrorMessage(new Error(''), '自定义失败')).toBe('自定义失败')
    expect(getErrorMessage(null, '自定义失败')).toBe('自定义失败')
    expect(getErrorMessage(new Error('real'), '自定义失败')).toBe('real')
  })

  it('surfaces the message of Axios errors', () => {
    expect(
      getErrorMessage(new AxiosError('Request failed with status code 500'))
    ).toBe('Request failed with status code 500')
  })
})

describe('isRequestCanceled', () => {
  it('recognizes axios cancellations and abort errors', () => {
    expect(isRequestCanceled(new AxiosError('canceled', 'ERR_CANCELED'))).toBe(
      true
    )
    expect(isRequestCanceled({ name: 'CanceledError' })).toBe(true)
    expect(isRequestCanceled({ name: 'AbortError' })).toBe(true)
    expect(isRequestCanceled(new Error('boom'))).toBe(false)
    expect(isRequestCanceled(null)).toBe(false)
  })
})

describe('handleServerError', () => {
  it('never toasts canceled requests', () => {
    handleServerError(new AxiosError('canceled', 'ERR_CANCELED'))

    expect(toastError).not.toHaveBeenCalled()
  })

  it('toasts the message of an Error instance', () => {
    handleServerError(new Error('network down'))

    expect(toastError).toHaveBeenCalledOnce()
    expect(toastError).toHaveBeenCalledWith('network down')
  })

  it('toasts the fallback for values that are not Error instances', () => {
    handleServerError({ status: 204 })
    handleServerError('boom')

    expect(toastError).toHaveBeenCalledTimes(2)
    expect(toastError).toHaveBeenCalledWith('操作失败，请稍后重试')
  })

  it('toasts the Axios error message itself', () => {
    const error = new AxiosError('Bad request')
    error.response = {
      status: 422,
      data: { title: 'Validation failed' },
    } as AxiosError['response']

    handleServerError(error)

    expect(toastError).toHaveBeenCalledWith('Bad request')
  })

  it('logs the error to the console in development', () => {
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {})
    const err = new Error('logged')

    handleServerError(err)

    expect(errorLog).toHaveBeenCalledTimes(1)
    expect(errorLog).toHaveBeenCalledWith(err)

    errorLog.mockRestore()
  })

  it('does not log the error to the console in production', () => {
    vi.stubEnv('DEV', false)

    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {})
    const err = new Error('not logged')

    handleServerError(err)

    expect(errorLog).not.toHaveBeenCalled()

    errorLog.mockRestore()
  })
})
