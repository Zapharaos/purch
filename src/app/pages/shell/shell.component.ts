import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { AuthService } from '@core/auth';
import { CommandPaletteService } from '@core/search';
import { CommandPaletteComponent } from '@shared/components/command-palette/command-palette.component';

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
  imports: [RouterOutlet, RouterLink, RouterLinkActive, TranslatePipe, CommandPaletteComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './shell.component.html',
})
export class ShellComponent {
  private readonly auth = inject(AuthService);
  protected readonly palette = inject(CommandPaletteService);

  protected readonly mainGroups = MAIN_GROUPS;
  protected readonly bottomNav = computed(() =>
    BOTTOM_NAV.filter((item) => !item.adminOnly || this.auth.isAdmin()),
  );
  protected readonly user = this.auth.currentUser;

  protected initials(first?: string, last?: string): string {
    return `${first?.[0] ?? ''}${last?.[0] ?? ''}`.toUpperCase() || '·';
  }
}
