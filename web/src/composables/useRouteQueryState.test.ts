import { describe, expect, it, vi } from 'vitest';
import { createApp, defineComponent, nextTick } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import {
  csvQuery,
  enumQuery,
  mergeRouteQuery,
  readRouteQueryState,
  routeQueriesEqual,
  stringQuery,
  useRouteQueryState
} from './useRouteQueryState';

const codecs = {
  tab: enumQuery(['planning', 'monitor'] as const, 'planning'),
  project_id: stringQuery(),
  severity: csvQuery([], ['critical', 'high', 'medium', 'low', 'info'])
};

type State = {
  tab: 'planning' | 'monitor';
  project_id: string;
  severity: string[];
};

describe('route query codecs', () => {
  it('reads scalar, array and default query values', () => {
    expect(
      readRouteQueryState<State>(codecs, {
        tab: ['monitor', 'planning'],
        project_id: ['project-1'],
        severity: 'high, critical,high,unknown'
      })
    ).toEqual({
      tab: 'monitor',
      project_id: 'project-1',
      severity: ['high', 'critical']
    });
  });

  it('falls back for unknown tabs and empty values', () => {
    expect(readRouteQueryState<State>(codecs, { tab: 'unknown', project_id: '', severity: '' })).toEqual({
      tab: 'planning',
      project_id: '',
      severity: []
    });
  });

  it('serializes defaults away while keeping explicit tabs', () => {
    expect(
      mergeRouteQuery<State>(
        codecs,
        { tab: 'planning', project_id: '', severity: [] },
        { tab: 'monitor', project_id: 'old', untouched: 'keep' }
      )
    ).toEqual({ tab: 'planning', untouched: 'keep' });
  });

  it('preserves unrelated query parameters and writes active filters', () => {
    expect(
      mergeRouteQuery<State>(
        codecs,
        { tab: 'monitor', project_id: 'project-2', severity: ['critical', 'high'] },
        { tab: 'planning', page: '2' }
      )
    ).toEqual({
      tab: 'monitor',
      page: '2',
      project_id: 'project-2',
      severity: 'critical,high'
    });
  });

  it('compares queries without depending on key order or array identity', () => {
    expect(routeQueriesEqual({ a: '1', b: ['x', 'y'] }, { b: ['x', 'y'], a: ['1'] })).toBe(true);
    expect(routeQueriesEqual({ a: '1' }, { a: '2' })).toBe(false);
    expect(routeQueriesEqual({ a: undefined }, {})).toBe(true);
  });
});


describe('useRouteQueryState integration', () => {
  it('writes local changes and follows deep links / back-forward', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', name: 'home', component: { template: '<div />' } },
        { path: '/other', name: 'other', component: { template: '<div />' } }
      ]
    });
    await router.push('/?tab=planning');
    await router.isReady();

    let state!: {
      tab: 'planning' | 'monitor';
      project_id: string;
    };
    const App = defineComponent({
      setup() {
        state = useRouteQueryState({
          tab: enumQuery(['planning', 'monitor'] as const, 'planning'),
          project_id: stringQuery()
        });
        return () => null;
      }
    });

    const app = createApp(App);
    app.use(router);
    const el = document.createElement('div');
    app.mount(el);

    state.tab = 'monitor';
    await nextTick();
    await vi.waitFor(() => expect(router.currentRoute.value.query.tab).toBe('monitor'));

    await router.push('/?tab=planning&project_id=project-1');
    await vi.waitFor(() => {
      expect(state.tab).toBe('planning');
      expect(state.project_id).toBe('project-1');
    });

    // A cached view must not rewrite another route's query while inactive.
    await router.push('/other');
    state.tab = 'monitor';
    state.project_id = 'must-not-leak';
    await nextTick();
    expect(router.currentRoute.value.fullPath).toBe('/other');

    // Returning re-applies the deep link.
    await router.push('/?tab=monitor&project_id=project-2');
    await vi.waitFor(() => {
      expect(state.tab).toBe('monitor');
      expect(state.project_id).toBe('project-2');
    });

    app.unmount();
  });
});
