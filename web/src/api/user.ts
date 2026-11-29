import { request } from './http'

/** List accounts (system_admin only) — bare array. */
export function fetchListUsers() {
  return request<Api.User.User[]>({ url: '/users' })
}

export function fetchCreateUser(data: Api.User.CreateUserRequest) {
  return request<Api.User.User>({ url: '/users', method: 'post', data })
}

/** Patch password / role / disabled (backend applies one field per call). */
export function fetchPatchUser(id: string, data: Api.User.PatchUserRequest) {
  return request<null>({ url: `/users/${id}`, method: 'patch', data })
}
