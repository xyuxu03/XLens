import { setupMockHandlers } from './handlers';

/** enable MSW in dev when VITE_ENABLE_MOCK=Y */
export async function setupMock() {
  if (!import.meta.env.DEV) return;
  if (import.meta.env.VITE_ENABLE_MOCK !== 'Y') return;

  const { worker } = await import('./browser');
  const handlers = setupMockHandlers();

  await worker.start({
    onUnhandledRequest: 'bypass',
    serviceWorker: {
      url: `${import.meta.env.VITE_BASE_URL}mockServiceWorker.js`
    },
    quiet: true
  });

  worker.use(...handlers);
}
