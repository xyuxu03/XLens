import { request } from '../request';

export function fetchAIConfig() {
  return request<Api.AI.PublicConfig>({ url: '/ai/config' });
}

export function updateAIConfig(data: Api.AI.Config) {
  return request<Api.AI.PublicConfig>({ url: '/ai/config', method: 'put', data });
}

export function testAIConfig() {
  return request<Api.AI.TestResult>({ url: '/ai/config/test', method: 'post' });
}

export function createAIRun(assetId: string) {
  return request<Api.AI.AnalyzeResult>({ url: '/ai/runs', method: 'post', data: { asset_id: assetId } });
}

export function fetchAIRuns(params?: { project_id?: string; asset_id?: string; limit?: number; offset?: number }) {
  return request<Api.AI.Run[]>({ url: '/ai/runs', params });
}

export function fetchAIRun(id: string) {
  return request<Api.AI.Run>({ url: `/ai/runs/${id}` });
}

export function fetchAIInsights(params?: { project_id?: string; asset_id?: string; limit?: number; offset?: number }) {
  return request<Api.AI.Insight[]>({ url: '/ai/insights', params });
}

export function fetchAIInsight(id: string) {
  return request<Api.AI.Insight>({ url: `/ai/insights/${id}` });
}

export function createAIAssistRun(assetId: string) {
  return request<Api.AI.AssistRunResult>({ url: '/ai/assist/runs', method: 'post', data: { asset_id: assetId } });
}

export function cancelAIRun(id: string) {
  return request<Api.AI.Run>({ url: `/ai/runs/${id}/cancel`, method: 'post' });
}

export function fetchAIActions(params?: {
  run_id?: string;
  project_id?: string;
  status?: Api.AI.ActionStatus;
  limit?: number;
  offset?: number;
}) {
  return request<Api.AI.Action[]>({ url: '/ai/actions', params });
}

export function decideAIAction(id: string, approved: boolean) {
  return request<Api.AI.AssistRunResult>({
    url: `/ai/actions/${id}/${approved ? 'approve' : 'reject'}`,
    method: 'post'
  });
}

export function stopAIAction(id: string) {
  return request<Api.AI.Action>({ url: `/ai/actions/${id}/stop`, method: 'post' });
}
