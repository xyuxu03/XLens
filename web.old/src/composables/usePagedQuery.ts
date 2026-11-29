import { ref, watch, type Ref } from 'vue';
import { useDebounceFn } from '@vueuse/core';

export interface PagedEnvelope<T> {
  items: T[];
  total: number;
}

interface FetchResult<T> {
  data?: PagedEnvelope<T> | null;
  error?: unknown;
}

interface Options<T, F extends object> {
  /** query executor; must resolve with the {items,total} envelope */
  fetcher: (query: { limit: number; offset: number } & F) => Promise<FetchResult<T>>;
  /** reactive filters; any deep change resets to page 1 and reloads */
  filters: Ref<F>;
  pageSize?: number;
  pageSizes?: number[];
  immediate?: boolean;
  /** debounce (ms) on filter changes, for text-input driven queries */
  filterDebounce?: number;
}

/**
 * Shared server-driven pagination used by every list view (ARL-style IA).
 *
 * - deep filter watch resets paging; page changes only refetch
 * - request sequence guard: a slow previous response can never overwrite a
 *   newer one (the legacy views had this race on quick filter changes)
 */
export function usePagedQuery<T, F extends object>(options: Options<T, F>) {
  const items = ref<T[]>([]) as Ref<T[]>;
  const total = ref(0);
  const page = ref(1);
  const pageSize = ref(options.pageSize ?? 50);
  const pageSizes = options.pageSizes ?? [20, 50, 100, 200];
  const loading = ref(false);
  const loaded = ref(false);
  let seq = 0;

  async function load() {
    const current = ++seq;
    loading.value = true;
    const query = {
      ...options.filters.value,
      limit: pageSize.value,
      offset: (page.value - 1) * pageSize.value
    } as { limit: number; offset: number } & F;
    const { data, error } = await options.fetcher(query);
    if (current !== seq) return;
    if (!error && data) {
      items.value = data.items ?? [];
      total.value = data.total ?? 0;
    } else if (error) {
      items.value = [];
      total.value = 0;
    }
    loading.value = false;
    loaded.value = true;
  }

  /** reset to page 1 (used by filter changes and manual refresh) */
  function reload() {
    if (page.value !== 1) {
      page.value = 1;
      return; // page watcher triggers the load
    }
    void load();
  }

  const onFiltersChange = options.filterDebounce ? useDebounceFn(reload, options.filterDebounce) : reload;
  watch(options.filters, onFiltersChange, { deep: true });
  watch(page, () => {
    void load();
  });
  watch(pageSize, () => {
    reload();
  });

  if (options.immediate !== false) void load();

  return { items, total, page, pageSize, pageSizes, loading, loaded, load, reload };
}
