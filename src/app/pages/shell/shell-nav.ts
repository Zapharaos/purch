export interface NavItem {
  path: string;
  icon: string;
  labelKey: string;
  /** Shorter label used in the mobile bottom tab bar. Falls back to labelKey. */
  shortLabelKey?: string;
  adminOnly?: boolean;
}

export interface NavGroup {
  labelKey: string;
  items: readonly NavItem[];
}

/** Primary app features, grouped by domain (top of the sidebar). */
export const MAIN_GROUPS: readonly NavGroup[] = [
  {
    labelKey: 'nav.group.home',
    items: [
      {
        path: '/app/dashboard',
        icon: 'pi pi-home',
        labelKey: 'nav.dashboard',
        shortLabelKey: 'nav.short.dashboard',
      },
    ],
  },
  {
    labelKey: 'nav.group.manage',
    items: [
      { path: '/app/purchases', icon: 'pi pi-shopping-bag', labelKey: 'nav.purchases' },
      { path: '/app/notebooks', icon: 'pi pi-book', labelKey: 'nav.notebooks' },
      { path: '/app/wishlists', icon: 'pi pi-gift', labelKey: 'nav.wishlists' },
      {
        path: '/app/subscriptions',
        icon: 'pi pi-sync',
        labelKey: 'nav.subscriptions',
        shortLabelKey: 'nav.short.subscriptions',
      },
      { path: '/app/documents', icon: 'pi pi-folder-open', labelKey: 'nav.documents' },
      {
        path: '/app/capture',
        icon: 'pi pi-camera',
        labelKey: 'nav.capture',
        shortLabelKey: 'nav.short.capture',
      },
      { path: '/app/household', icon: 'pi pi-users', labelKey: 'nav.household' },
      {
        path: '/app/references',
        icon: 'pi pi-tags',
        labelKey: 'nav.references',
        shortLabelKey: 'nav.short.references',
      },
    ],
  },
  {
    labelKey: 'nav.group.insights',
    items: [{ path: '/app/analytics', icon: 'pi pi-chart-bar', labelKey: 'nav.analytics' }],
  },
];

/** Administration & settings, pinned just above the profile footer. */
export const BOTTOM_NAV: readonly NavItem[] = [
  { path: '/admin', icon: 'pi pi-shield', labelKey: 'nav.admin', adminOnly: true },
  { path: '/app/settings', icon: 'pi pi-cog', labelKey: 'nav.settings' },
];

/**
 * The four features surfaced directly in the mobile bottom tab bar. Everything
 * else is reachable through the burger menu. Paths must exist in MAIN_GROUPS.
 */
export const MOBILE_PRIMARY_PATHS: readonly string[] = [
  '/app/dashboard',
  '/app/purchases',
  '/app/capture',
  '/app/analytics',
];
