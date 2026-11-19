/** Default theme settings */
export const themeSettings: App.Theme.ThemeSetting = {
  themeScheme: 'light',
  grayscale: false,
  colourWeakness: false,
  recommendColor: false,
  themeColor: '#4f46e5',
  themeRadius: 8,
  otherColor: {
    info: '#2080f0',
    success: '#16a34a',
    warning: '#d97706',
    error: '#dc2626'
  },
  isInfoFollowPrimary: true,
  layout: {
    mode: 'vertical',
    scrollMode: 'content'
  },
  page: {
    animate: true,
    animateMode: 'fade-slide'
  },
  header: {
    height: 50,
    breadcrumb: {
      visible: true,
      showIcon: true
    },
    multilingual: {
      visible: true
    },
    globalSearch: {
      visible: true
    }
  },
  tab: {
    visible: true,
    cache: true,
    height: 36,
    mode: 'chrome',
    closeTabByMiddleClick: false
  },
  fixedHeaderAndTab: true,
  sider: {
    inverted: false,
    width: 200,
    collapsedWidth: 64,
    mixWidth: 90,
    mixCollapsedWidth: 64,
    mixChildMenuWidth: 200,
    autoSelectFirstMenu: false
  },
  footer: {
    visible: false,
    fixed: false,
    height: 48,
    right: true
  },
  watermark: {
    visible: false,
    text: 'XLens',
    enableUserName: false,
    enableTime: false,
    timeFormat: 'YYYY-MM-DD HH:mm'
  },
  tokens: {
    light: {
      colors: {
        container: 'rgb(255, 255, 255)',
        layout: 'rgb(245, 247, 249)',
        inverted: 'rgb(255, 255, 255)',
        'base-text': 'rgb(24, 32, 48)'
      },
      boxShadow: {
        header: '0 1px 2px rgb(0 21 41 / 0.06)',
        sider: '2px 0 8px 0 rgb(29 35 41 / 0.04)',
        tab: '0 1px 2px rgb(0 21 41 / 0.06)'
      }
    },
    dark: {
      colors: {
        container: 'rgb(24, 29, 40)',
        layout: 'rgb(14, 18, 27)',
        'base-text': 'rgb(222, 228, 238)'
      }
    }
  }
};

/**
 * Override theme settings
 *
 * If publish new version, use `overrideThemeSettings` to override certain theme settings
 */
export const overrideThemeSettings: Partial<App.Theme.ThemeSetting> = {
  // 桌面工作区保持 ScopeSentry 式的紧凑浅色骨架；覆盖旧缓存中的大尺寸设置。
  themeRadius: 8,
  header: {
    height: 50,
    breadcrumb: {
      visible: true,
      showIcon: true
    },
    multilingual: {
      visible: true
    },
    globalSearch: {
      visible: true
    }
  },
  tab: {
    visible: true,
    cache: true,
    height: 36,
    mode: 'chrome',
    closeTabByMiddleClick: false
  },
  sider: {
    inverted: false,
    width: 200,
    collapsedWidth: 64,
    mixWidth: 90,
    mixCollapsedWidth: 64,
    mixChildMenuWidth: 200,
    autoSelectFirstMenu: false
  }
};
