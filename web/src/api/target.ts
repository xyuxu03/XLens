import { request } from './http'

/** Parse + normalize targets for preview (scans carry targets inline). */
export function fetchParseTargets(targets: string[]) {
  return request<Api.Target.ParsePreview>({
    url: '/targets/parse',
    method: 'post',
    data: { targets },
  })
}
