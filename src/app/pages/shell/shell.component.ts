import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { AuthService } from '@core/auth';

interface NavItem {
  path: string;
  icon: string;
  labelKey: string;
  adminOnly?: boolean;
}

interface NavGroup {
  labelKey: string;
  items: readonly NavItem[];
}

/** Primary app features, grouped by domain (top of the sidebar). */
const MAIN_GROUPS: readonly NavGroup[] = [
  {
    labelKey: 'nav.group.manage',
    items: [
      { path: '/app/purchases', icon: 'pi pi-shopping-bag', labelKey: 'nav.purchases' },
      { path: '/app/subscriptions', icon: 'pi pi-sync', labelKey: 'nav.subscriptions' },
      { path: '/app/references', icon: 'pi pi-tags', labelKey: 'nav.references' },
    ],
  },
  {
    labelKey: 'nav.group.insights',
    items: [{ path: '/app/analytics', icon: 'pi pi-chart-bar', labelKey: 'nav.analytics' }],
  },
];

/** Administration & settings, pinned just above the profile footer. */
const BOTTOM_NAV: readonly NavItem[] = [
  { path: '/admin', icon: 'pi pi-shield', labelKey: 'nav.admin', adminOnly: true },
  { path: '/app/settings', icon: 'pi pi-cog', labelKey: 'nav.settings' },
];

@Component({
  selector: 'app-shell',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="min-h-screen flex bg-surface-50 dark:bg-surface-950 text-surface-800 dark:text-surface-200">
      <aside
        class="sticky top-0 h-screen flex flex-col w-16 md:w-64 shrink-0 border-r border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40">
        <div class="h-16 flex items-center gap-2 px-4 md:px-6">
          <span class="inline-flex items-center justify-center w-8 h-8 rounded-lg bg-primary-500 text-white font-semibold">
            P
          </span>
          <span class="hidden md:inline font-semibold tracking-tight">
            {{ 'common.appName' | translate }}
          </span>
        </div>

        <nav class="flex-1 px-2 md:px-3 py-4 flex flex-col gap-1 overflow-y-auto">
          @for (group of mainGroups; track group.labelKey) {
            <div class="px-3 pt-4 pb-1 first:pt-0">
              <span
                class="hidden md:block text-[11px] font-semibold uppercase tracking-wider text-surface-400 dark:text-surface-500">
                {{ group.labelKey | translate }}
              </span>
            </div>
            @for (item of group.items; track item.path) {
              <a
                [routerLink]="item.path"
                routerLinkActive="!bg-primary-500/10 !text-primary-500 font-medium"
                class="flex items-center gap-3 h-10 px-3 rounded-lg text-sm text-surface-500 dark:text-surface-400 hover:bg-surface-100 dark:hover:bg-surface-800/50 hover:text-surface-800 dark:hover:text-surface-200 transition-colors">
                <i [class]="item.icon" class="text-base w-5 text-center"></i>
                <span class="hidden md:inline">{{ item.labelKey | translate }}</span>
              </a>
            }
          }
        </nav>

        <nav class="px-2 md:px-3 py-2 flex flex-col gap-1">
          @for (item of bottomNav(); track item.path) {
            <a
              [routerLink]="item.path"
              routerLinkActive="!bg-primary-500/10 !text-primary-500 font-medium"
              class="flex items-center gap-3 h-10 px-3 rounded-lg text-sm text-surface-500 dark:text-surface-400 hover:bg-surface-100 dark:hover:bg-surface-800/50 hover:text-surface-800 dark:hover:text-surface-200 transition-colors">
              <i [class]="item.icon" class="text-base w-5 text-center"></i>
              <span class="hidden md:inline">{{ item.labelKey | translate }}</span>
            </a>
          }
        </nav>

        @if (user(); as u) {
          <a
            routerLink="/app/profile"
            routerLinkActive="!bg-surface-500/15"
            [title]="'nav.profile' | translate"
            class="flex items-center gap-3 p-2 md:p-3 border-t border-surface-200 dark:border-surface-800 hover:bg-surface-500/10 transition-colors">
            <span
              class="inline-flex items-center justify-center w-7 h-7 shrink-0 rounded-full bg-surface-200 dark:bg-surface-700 text-[11px] font-medium uppercase">
              {{ initials(u.firstName, u.lastName) }}
            </span>
            <div class="hidden md:flex flex-col min-w-0 flex-1">
              <span class="text-sm font-medium truncate">{{ u.firstName }} {{ u.lastName }}</span>
              <span class="text-xs text-surface-500 dark:text-surface-400 truncate">{{ u.email }}</span>
            </div>
            <i class="pi pi-chevron-right hidden md:inline !text-[10px] text-surface-400"></i>
          </a>
        }
      </aside>

      <main class="flex-1 min-w-0">
        <div class="w-full max-w-6xl mx-auto px-5 sm:px-10 py-10">
          <router-outlet />
        </div>
      </main>
    </div>
  `,
})
export class ShellComponent {
  private readonly auth = inject(AuthService);

  protected readonly mainGroups = MAIN_GROUPS;
  protected readonly bottomNav = computed(() =>
    BOTTOM_NAV.filter((item) => !item.adminOnly || this.auth.isAdmin()),
  );
  protected readonly user = this.auth.currentUser;

  protected initials(first?: string, last?: string): string {
    return `${first?.[0] ?? ''}${last?.[0] ?? ''}`.toUpperCase() || '·';
  }
}
