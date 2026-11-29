import { request } from '../request';

/** list users (GET /users → bare array) */
export function fetchListUsers() {
  return request<Api.User.User[]>({ url: '/users' });
}

/** create user (POST /users) */
export function fetchCreateUser(data: Api.User.CreateUserRequest) {
  return request<Api.User.User>({ url: '/users', method: 'post', data });
}

/** patch user: password / role / disabled (PATCH /users/:id) */
export function fetchPatchUser(id: string, data: Api.User.PatchUserRequest) {
  return request<unknown>({ url: `/users/${id}`, method: 'patch', data });
}
