import { reactive, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import type { LocationQueryRaw } from 'vue-router';

/**
 * URL query is the shareable source of truth for list/detail views.
 *
 * State that belongs in the address bar (entity id, active tab, filters) is
 * encoded here; transient UI state (dialogs, selections, hover) stays local.
 * The composable intentionally keeps the codecs tiny and pure so the mapping
 * can be unit tested without mounting a component.
 */
export interface RouteQueryCodec<T> {
  parse: (value: unknown) => T;
  serialize: (value: T) => string | undefined;
}

type QueryRecord = Record<string, unknown>;
type CodecMap<T> = { [K in keyof T]: RouteQueryCodec<T[K]> };

function firstValue(value: unknown): string {
  if (Array.isArray(value)) return String(value[0] ?? '');
  return value == null ? '' : String(value);
}

/** A plain string query value; empty string means "remove the parameter". */
export function stringQuery(fallback = ''): RouteQueryCodec<string> {
  return {
    parse: value => firstValue(value) || fallback,
    serialize: value => value || undefined
  };
}

/** A query value constrained to a known set (tabs, status enums, …). */
export function enumQuery<T extends string>(allowed: readonly T[], fallback: T): RouteQueryCodec<T> {
  return {
    parse: value => {
      const raw = firstValue(value);
      return allowed.includes(raw as T) ? (raw as T) : fallback;
    },
    // Keep non-empty tabs visible in the URL even when they equal the fallback:
    // a deep link to the default tab must survive a page refresh.
    serialize: value => (value ? value : undefined)
  };
}

/** A comma-separated multi-value query (severity, status codes, …). */
export function csvQuery(fallback: readonly string[] = [], allowed?: readonly string[]): RouteQueryCodec<string[]> {
  const normalize = (values: readonly string[]) => {
    const unique = [...new Set(values.map(value => value.trim()).filter(Boolean))];
    return allowed ? unique.filter(value => allowed.includes(value)) : unique;
  };
  return {
    parse: value => {
      const raw = firstValue(value);
      if (!raw) return [...fallback];
      return normalize(raw.split(','));
    },
    serialize: value => {
      const normalized = normalize(value);
      return normalized.length ? normalized.join(',') : undefined;
    }
  };
}

export function readRouteQueryState<T extends Record<string, unknown>>(
  codecs: CodecMap<T>,
  query: QueryRecord
): T {
  const state = {} as T;
  for (const key of Object.keys(codecs) as (keyof T & string)[]) {
    state[key] = codecs[key].parse(query[key]);
  }
  return state;
}

/**
 * Build the next URL query, preserving unknown parameters and removing managed
 * parameters whose value is empty/default.
 */
export function mergeRouteQuery<T extends Record<string, unknown>>(
  codecs: CodecMap<T>,
  state: T,
  current: QueryRecord
): LocationQueryRaw {
  const next: QueryRecord = { ...current };
  for (const key of Object.keys(codecs) as (keyof T & string)[]) {
    const serialized = codecs[key].serialize(state[key]);
    if (serialized === undefined) delete next[key];
    else next[key] = serialized;
  }
  return next as LocationQueryRaw;
}

function stableValue(value: unknown): unknown {
  if (Array.isArray(value)) {
    const values = value.map(stableValue);
    return values.length === 1 ? values[0] : values;
  }
  return value == null ? '' : String(value);
}

/** Order-independent query comparison used to avoid redundant navigations. */
export function routeQueriesEqual(a: QueryRecord, b: QueryRecord): boolean {
  const normalize = (query: QueryRecord) =>
    JSON.stringify(
      Object.keys(query)
        .filter(key => query[key] !== undefined)
        .sort()
        .map(key => [key, stableValue(query[key])])
    );
  return normalize(a) === normalize(b);
}

export interface UseRouteQueryStateOptions {
  /** `replace` (default) keeps filter changes out of browser history. */
  mode?: 'push' | 'replace';
  /** Disable URL writes while still reading the initial query (embedded views). */
  enabled?: boolean;
}

/**
 * Two-way binding between a reactive state object and the current route query.
 *
 * - local changes update the URL with `router.replace`
 * - browser back/forward and deep links update the state
 * - a keep-alive view never reacts to, or navigates for, another route
 */
export function useRouteQueryState<T extends Record<string, unknown>>(
  codecs: CodecMap<T>,
  options: UseRouteQueryStateOptions = {}
): T {
  const route = useRoute();
  const router = useRouter();
  const routeName = route.name;
  const enabled = options.enabled ?? true;
  const keys = Object.keys(codecs) as (keyof T & string)[];

  const state = reactive(readRouteQueryState(codecs, route.query as QueryRecord)) as T;

  function applyFromRoute() {
    const next = readRouteQueryState(codecs, route.query as QueryRecord);
    for (const key of keys) {
      if (codecs[key].serialize(state[key]) === codecs[key].serialize(next[key])) continue;
      (state as Record<string, unknown>)[key] = next[key];
    }
  }

  watch(
    () => route.fullPath,
    () => {
      if (!enabled || route.name !== routeName) return;
      applyFromRoute();
    },
    { flush: 'post' }
  );

  watch(
    () => keys.map(key => codecs[key].serialize(state[key])),
    () => {
      if (!enabled || route.name !== routeName) return;
      const nextQuery = mergeRouteQuery(codecs, state, route.query as QueryRecord);
      if (routeQueriesEqual(nextQuery, route.query as QueryRecord)) return;
      const navigate = options.mode === 'push' ? router.push : router.replace;
      void navigate({ query: nextQuery });
    },
    { deep: true, flush: 'post' }
  );

  return state;
}
