export interface NavItem {
  path: string;
  icon: string;
  labelKey: string;
  /** Shorter label used in the mobile bottom tab bar. Falls back to labelKey. */
  shortLabelKey?: string;
  adminOnly?: boolean;
}

export interface NavGroup {
  /** Section heading. Omitted for the pinned top section (most used entries). */
  labelKey?: string;
  /** Stable id used for tracking. */
  id: string;
  items: readonly NavItem[];
}

/**
 * Quick capture: not in the sidebar (rarely used on desktop) but surfaced in the
 * phone tab bar, the command palette and the Documents page.
 */
export const CAPTURE_ITEM: NavItem = {
  path: '/app/capture',
  icon: 'pi pi-camera',
  labelKey: 'nav.capture',
  shortLabelKey: 'nav.short.capture',
};

/** Primary app features, grouped by intent (top of the sidebar). */
export const MAIN_GROUPS: readonly NavGroup[] = [
  {
    id: 'home',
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
    id: 'spending',
    labelKey: 'nav.group.spending',
    items: [
      { path: '/app/purchases', icon: 'pi pi-shopping-bag', labelKey: 'nav.purchases' },
      {
        path: '/app/subscriptions',
        icon: 'pi pi-sync',
        labelKey: 'nav.subscriptions',
        shortLabelKey: 'nav.short.subscriptions',
      },
      { path: '/app/debts', icon: 'pi pi-users', labelKey: 'nav.debts' },
      { path: '/app/analytics', icon: 'pi pi-chart-bar', labelKey: 'nav.analytics' },
    ],
  },
  {
    id: 'paperwork',
    labelKey: 'nav.group.paperwork',
    items: [{ path: '/app/documents', icon: 'pi pi-inbox', labelKey: 'nav.documents' }],
  },
  {
    id: 'organize',
    labelKey: 'nav.group.organize',
    items: [
      { path: '/app/notebooks', icon: 'pi pi-book', labelKey: 'nav.notebooks' },
      { path: '/app/wishlists', icon: 'pi pi-heart', labelKey: 'nav.wishlists' },
    ],
  },
  {
    id: 'setup',
    labelKey: 'nav.group.setup',
    items: [
      { path: '/app/household', icon: 'pi pi-users', labelKey: 'nav.household' },
      {
        path: '/app/references',
        icon: 'pi pi-tags',
        labelKey: 'nav.references',
        shortLabelKey: 'nav.short.references',
      },
    ],
  },
];

/** Administration & settings, pinned just above the profile footer. */
export const BOTTOM_NAV: readonly NavItem[] = [
  { path: '/admin', icon: 'pi pi-shield', labelKey: 'nav.admin', adminOnly: true },
  { path: '/app/settings', icon: 'pi pi-cog', labelKey: 'nav.settings' },
];

/**
 * The four features surfaced directly in the mobile bottom tab bar. Everything
 * else is reachable through its menu button.
 */
export const MOBILE_PRIMARY_PATHS: readonly string[] = [
  '/app/dashboard',
  '/app/purchases',
  '/app/capture',
  '/app/documents',
];

/** All navigable entries, for lookups. */
export const ALL_NAV_ITEMS: readonly NavItem[] = [CAPTURE_ITEM, ...MAIN_GROUPS.flatMap((g) => g.items)];

/** Shared Tailwind classes so every nav link has the same look and active state. */
export const NAV_LINK_CLASS =
  'relative flex items-center gap-3 h-9 max-md:h-11 px-3 rounded-lg text-sm text-surface-600 dark:text-surface-400 hover:bg-surface-100 dark:hover:bg-surface-800/50 hover:text-surface-900 dark:hover:text-surface-100 transition-colors';
export const NAV_LINK_ACTIVE_CLASS =
  'nav-active !bg-primary-500/10 !text-primary-600 dark:!text-primary-400 font-medium';
