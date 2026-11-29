import { defineConfig } from '@soybeanjs/eslint-config-vue';

export default defineConfig({
  'vue/component-name-in-template-casing': [
    'warn',
    'PascalCase',
    {
      registeredComponentsOnly: false,
      ignores: ['/^icon-/']
    }
  ]
}).then(configs => [
  ...configs,
  {
    languageOptions: {
      globals: {
        Api: 'readonly'
      }
    },
    ignores: ['public/**', 'dist/**', 'mockServiceWorker.js']
  }
]);
