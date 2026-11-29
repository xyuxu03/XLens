/**
 * 扫描策略的图标与类别色。类别色用于区分不同策略（非语义色），
 * 全站只有这一份定义（原 tasks / task-new 各有一份相同副本，已合并）。
 */
export interface StrategyMeta {
  icon: string;
  color: string;
}

export const STRATEGY_META: Record<string, StrategyMeta> = {
  subdomain: { icon: 'mdi:domain', color: '#3b82f6' },
  web: { icon: 'mdi:web', color: '#6366f1' },
  network: { icon: 'mdi:ip-network', color: '#16a34a' },
  full: { icon: 'mdi:radar', color: '#d97706' },
  tls: { icon: 'mdi:shield-key', color: '#0ea5e9' },
  vuln: { icon: 'mdi:shield-alert', color: '#dc2626' }
};

export function strategyMetaOf(name: string): StrategyMeta {
  return STRATEGY_META[name] || { icon: 'mdi:radar', color: '#64748b' };
}
