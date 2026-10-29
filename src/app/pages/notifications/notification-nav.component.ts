import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { NotificationBadgeService } from '@core/notifications';

/**
 * Link to the notifications page with the unread badge. `variant="nav"` is a
 * full-width sidebar / burger-menu item; `variant="icon"` a compact bell for the
 * mobile topbar. Both read the shared NotificationBadgeService count.
 */
@Component({
  selector: 'app-notification-nav',
  imports: [RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notification-nav.component.html',
})
export class NotificationNavComponent {
  protected readonly unread = inject(NotificationBadgeService).unread;

  readonly variant = input<'nav' | 'icon'>('nav');
}
