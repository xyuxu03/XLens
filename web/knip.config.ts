import type { KnipConfig } from 'knip'

const config: KnipConfig = {
  ignore: [
    'src/components/ui/**',
    // Ambient global `Api` namespace declarations: included via tsconfig and
    // referenced by ~150 files without imports, so knip cannot see the usage.
    'src/api/types/**',
    'src/tanstack-table.d.ts',
  ],
  ignoreDependencies: [
    // Imported only by shadcn primitives under src/components/ui/**, which is
    // excluded from analysis above.
    'input-otp',
    'react-day-picker',
  ],
  // The console intentionally re-exports its public component/hook/API surface
  // (including compatibility helpers and forward-looking primitives); keep
  // knip focused on unused files and dependencies.
  rules: {
    exports: 'off',
    types: 'off',
    nsExports: 'off',
    nsTypes: 'off',
  },
}

export default config