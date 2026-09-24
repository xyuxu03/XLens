import { addAPIProvider, addCollection, type IconifyJSON } from '@iconify/vue';
// Build-time bundle of the icons actually used in the codebase. Bundling only
// the referenced glyphs keeps the single binary lean while making icons work
// under the strict CSP and on air-gapped deployments.
import offlineIcons from 'virtual:xlens-icons';

/** Setup iconify: register the offline icon bundle so <Icon> never hits the CDN. */
export function setupIconifyOffline() {
  // Register every bundled collection up front. Once registered, the
  // @iconify/vue <Icon> component resolves `prefix:name` locally and skips the
  // API entirely — no network request, no CSP violation.
  for (const collection of offlineIcons as IconifyJSON[]) {
    addCollection(collection);
  }

  // Optional: a self-hosted Iconify API for collections that are not bundled
  // (none in production, but kept for dev flexibility).
  const { VITE_ICONIFY_URL } = import.meta.env;
  if (VITE_ICONIFY_URL) {
    addAPIProvider('', { resources: [VITE_ICONIFY_URL] });
  }
}
