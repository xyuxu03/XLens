import { request } from '../request';

/** list schedules (GET /schedules, ?project_id=) */
export function fetchListSchedules(params?: { project_id?: string }) {
  return request<Api.Schedule.Schedule[]>({ url: '/schedules', params });
}

export function fetchCreateSchedule(data: Api.Schedule.Request) {
  return request<Api.Schedule.Schedule>({ url: '/schedules', method: 'post', data });
}

export function fetchUpdateSchedule(ref: string, data: Api.Schedule.Request) {
  return request<Api.Schedule.Schedule>({ url: `/schedules/${encodeURIComponent(ref)}`, method: 'put', data });
}

export function fetchDeleteSchedule(ref: string) {
  return request<{ deleted: boolean }>({ url: `/schedules/${encodeURIComponent(ref)}`, method: 'delete' });
}

export function fetchSetScheduleEnabled(ref: string, enabled: boolean) {
  return request<Api.Schedule.Schedule>({
    url: `/schedules/${encodeURIComponent(ref)}/${enabled ? 'enable' : 'disable'}`,
    method: 'post'
  });
}

export function fetchRunScheduleNow(ref: string) {
  return request<Api.Schedule.Schedule>({ url: `/schedules/${encodeURIComponent(ref)}/run`, method: 'post' });
}
