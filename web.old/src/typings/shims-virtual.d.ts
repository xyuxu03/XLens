// Build-time offline icon bundle emitted by build/plugins/iconify.ts.
// Default export is the array of IconifyJSON subsets (only the icons actually
// referenced in src/build), which the app registers via addCollection so the
// @iconify/vue <Icon> component resolves without the CDN.
declare module 'virtual:xlens-icons' {
  import type { IconifyJSON } from '@iconify/types';
  const collections: IconifyJSON[];
  export default collections;
}
