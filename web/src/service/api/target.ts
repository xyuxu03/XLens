import { request } from '../request';

/** parse + normalize targets for preview (POST /targets/parse) */
export function fetchParseTargets(targets: string[]) {
  return request<Api.Target.ParsePreview>({ url: '/targets/parse', method: 'post', data: { targets } });
}
