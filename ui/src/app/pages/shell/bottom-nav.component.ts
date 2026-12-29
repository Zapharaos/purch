import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { NotificationBadgeService } from '@core/notifications';
import { CommandPaletteService } from '@core/search';

import { MobileMenuComponent } from './mobile-menu.component';
import { ALL_NAV_ITEMS, MOBILE_PRIMARY_PATHS, NavItem } from './shell-nav';

/**
 * The only navigation bar on a phone: the four primary features, the search and
 * the menu ({@link MobileMenuComponent}) holding everything else, with a dot for the
 * unread notifications. Hidden at `md`+ where the sidebar takes over.
 */
@Component({
  selector: 'app-bottom-nav',
  imports: [MobileMenuComponent, RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './bottom-nav.component.html',
})
export class BottomNavComponent {
  protected readonly palette = inject(CommandPaletteService);
  protected readonly unread = inject(NotificationBadgeService).unread;
  protected readonly menuOpen = signal(false);

  /** The four primary tabs, in the order declared by MOBILE_PRIMARY_PATHS. */
  protected readonly primary: readonly NavItem[] = MOBILE_PRIMARY_PATHS.map(
    (path) => ALL_NAV_ITEMS.find((item) => item.path === path),
  ).filter((item): item is NavItem => item != null);
}
