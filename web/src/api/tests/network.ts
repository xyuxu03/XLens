import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { http } from '../http'

export interface MockReply {
  status?: number
  data?: unknown
  headers?: Record<string, string>
}

export type MockHandler = (
  config: InternalAxiosRequestConfig
) => MockReply | Promise<MockReply>

let originalAdapter: typeof http.defaults.adapter

/**
 * Replace the axios adapter for contract tests. This stubs the network, not
 * the API functions, so URL/method/params and response unwrapping still run
 * through the real interceptors.
 */
function recordedConfig(
  config: InternalAxiosRequestConfig
): InternalAxiosRequestConfig {
  const contentType = String(
    (config.headers as { get?: (key: string) => unknown }).get?.(
      'Content-Type'
    ) ?? ''
  )
  let data = config.data

  // Axios serializes JSON bodies before the adapter. Record the logical
  // payload so contract assertions stay readable.
  if (typeof data === 'string' && contentType.includes('application/json')) {
    try {
      data = JSON.parse(data)
    } catch {
      // Keep the raw string when it is not valid JSON.
    }
  }

  return { ...config, data }
}

export function useNetworkMock(handler: MockHandler) {
  originalAdapter = http.defaults.adapter
  const calls: InternalAxiosRequestConfig[] = []

  http.defaults.adapter = async (config) => {
    calls.push(recordedConfig(config))
    const reply = await handler(config)
    const status = reply.status ?? 200
    const response = {
      data: reply.data,
      status,
      statusText: status >= 400 ? 'Error' : 'OK',
      headers: reply.headers ?? {},
      config,
      request: {},
    }

    if (status < 200 || status >= 300) {
      throw new AxiosError(
        `Request failed with status code ${status}`,
        status >= 500 ? 'ERR_BAD_RESPONSE' : 'ERR_BAD_REQUEST',
        config,
        {},
        response
      )
    }

    return response
  }

  return calls
}

export function restoreNetworkMock() {
  http.defaults.adapter = originalAdapter
}

export function headerOf(
  config: InternalAxiosRequestConfig,
  name: string
): string | null {
  const headers = config.headers as {
    get?: (key: string) => unknown
  }
  return (headers.get?.(name) as string | undefined) ?? null
}
