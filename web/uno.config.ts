import { defineConfig, transformerDirectives, transformerVariantGroup, presetWind3 } from 'unocss';
import { presetSoybeanAdmin } from '@sa/uno-preset';
import { themeVars } from './src/theme/vars';

export default defineConfig({
  content: {
    pipeline: {
      exclude: ['node_modules', 'dist']
    }
  },
  theme: {
    ...themeVars,
    fontSize: {
      'icon-xs': '0.875rem',
      'icon-small': '1rem',
      icon: '1.125rem',
      'icon-large': '1.5rem',
      'icon-xl': '2rem'
    }
  },
  shortcuts: {
    /**
     * @deprecated 12px 圆角与 themeRadius(8px) 不一致，存量页面改造完成后移除。
     * 页面卡片外壳统一用 xl-workbench / xl-section-card。
     */
    'card-wrapper': 'rd-8px shadow-sm',
    // 弱化文字只有这两档，禁止再写 opacity-40~70 的散值（docs/ui-guidelines.md 2.1）
    'text-secondary': 'text-[rgba(var(--base-text-color),0.65)]',
    'text-tertiary': 'text-[rgba(var(--base-text-color),0.42)]'
  },
  transformers: [transformerDirectives(), transformerVariantGroup()],
  presets: [presetWind3({ dark: 'class' }), presetSoybeanAdmin()]
});
