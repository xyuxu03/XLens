import { localStg } from '@/utils/storage';

function key() {
  return `xlens.menu.order.${localStg.get('lastLoginUserId') || 'default'}`;
}

export function getMenuOrder(): string[] {
  try {
    const value = JSON.parse(localStorage.getItem(key()) || '[]');
    return Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];
  } catch {
    return [];
  }
}

export function setMenuOrder(order: string[]) {
  localStorage.setItem(key(), JSON.stringify(order));
}

export function resetMenuOrder() {
  localStorage.removeItem(key());
}

export function sortByMenuPreference<T extends { name: string }>(items: T[]): T[] {
  const preference = getMenuOrder();
  if (!preference.length) return items;
  const orderOf = (item: T) => Number((item as { meta?: { order?: number | null } }).meta?.order) || 0;
  return [...items].sort((left, right) => {
    const a = preference.indexOf(left.name);
    const b = preference.indexOf(right.name);
    if (a >= 0 && b >= 0) return a - b;
    if (a >= 0) return -1;
    if (b >= 0) return 1;
    return orderOf(left) - orderOf(right);
  });
}
