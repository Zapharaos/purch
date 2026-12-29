import { ChangeDetectionStrategy, Component, computed, inject, model } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { Drawer } from 'primeng/drawer';

import { AuthService } from '@core/auth';
import { NotificationNavComponent } from '@pages/notifications/notification-nav.component';
import { UserAvatarComponent } from '@shared/components/user-avatar/user-avatar.component';

import {
  BOTTOM_NAV,
  MAIN_GROUPS,
  NAV_LINK_ACTIVE_CLASS,
  NAV_LINK_CLASS,
} from './shell-nav';

/**
 * Phone menu, opened from the bottom bar: a right drawer that mirrors the desktop
 * sidebar (grouped nav, notifications, settings/admin and profile footer).
 */
@Component({
  selector: 'app-mobile-menu',
  imports: [
    RouterLink,
    RouterLinkActive,
    TranslatePipe,
    Drawer,
    NotificationNavComponent,
    UserAvatarComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mobile-menu.component.html',
})
export class MobileMenuComponent {
  private readonly auth = inject(AuthService);

  protected readonly mainGroups = MAIN_GROUPS;
  protected readonly linkClass = NAV_LINK_CLASS;
  protected readonly activeClass = NAV_LINK_ACTIVE_CLASS;
  protected readonly bottomNav = computed(() =>
    BOTTOM_NAV.filter((item) => !item.adminOnly || this.auth.isAdmin()),
  );
  protected readonly user = this.auth.currentUser;
  protected readonly avatarVersion = this.auth.avatarVersion;

  readonly open = model(false);
}
