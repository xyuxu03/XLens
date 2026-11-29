import { request } from './http'

/** List subscribable event types + channel kinds. */
export function fetchNotifyEvents() {
  return request<Api.Notify.EventsResponse>({
    url: '/notifications/events',
  })
}

export function fetchListChannels(params?: { project_id?: string }) {
  return request<Api.Notify.Channel[]>({
    url: '/notifications/channels',
    params,
  })
}

export function fetchCreateChannel(data: Api.Notify.Request) {
  return request<Api.Notify.Channel>({
    url: '/notifications/channels',
    method: 'post',
    data,
  })
}

export function fetchUpdateChannel(ref: string, data: Api.Notify.Request) {
  return request<Api.Notify.Channel>({
    url: `/notifications/channels/${encodeURIComponent(ref)}`,
    method: 'put',
    data,
  })
}

export function fetchDeleteChannel(ref: string) {
  return request<{ deleted: boolean }>({
    url: `/notifications/channels/${encodeURIComponent(ref)}`,
    method: 'delete',
  })
}

export function fetchTestChannel(ref: string) {
  return request<{ sent: boolean }>({
    url: `/notifications/channels/${encodeURIComponent(ref)}/test`,
    method: 'post',
  })
}
