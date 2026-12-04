import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { AuthService } from '@core/auth';
import { CommandPaletteService } from '@core/search';
import { AmountPrivacyService } from '@shared/money/amount-privacy.service';
import { NotificationNavComponent } from '@pages/notifications/notification-nav.component';
import { CommandPaletteComponent } from '@shared/components/command-palette/command-palette.component';
import { UserAvatarComponent } from '@shared/components/user-avatar/user-avatar.component';

import { BottomNavComponent } from './bottom-nav.component';
import { MobileMenuComponent } from './mobile-menu.component';
import {
  BOTTOM_NAV,
  MAIN_GROUPS,
  NAV_LINK_ACTIVE_CLASS,
  NAV_LINK_CLASS,
} from './shell-nav';

@Component({
  selector: 'app-shell',
  imports: [
    RouterOutlet,
    RouterLink,
    RouterLinkActive,
    TranslatePipe,
    CommandPaletteComponent,
    NotificationNavComponent,
    UserAvatarComponent,
    BottomNavComponent,
    MobileMenuComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './shell.component.html',
})
export class ShellComponent {
  private readonly auth = inject(AuthService);
  protected readonly palette = inject(CommandPaletteService);
  protected readonly privacy = inject(AmountPrivacyService);

  protected readonly mainGroups = MAIN_GROUPS;
  protected readonly linkClass = NAV_LINK_CLASS;
  protected readonly activeClass = NAV_LINK_ACTIVE_CLASS;
  protected readonly bottomNav = computed(() =>
    BOTTOM_NAV.filter((item) => !item.adminOnly || this.auth.isAdmin()),
  );
  protected readonly user = this.auth.currentUser;
  protected readonly avatarVersion = this.auth.avatarVersion;

}
