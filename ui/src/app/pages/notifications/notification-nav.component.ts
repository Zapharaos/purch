import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { NotificationBadgeService } from '@core/notifications';

/**
 * Sidebar and phone menu link to the notifications page, with the unread badge.
 */
@Component({
  selector: 'app-notification-nav',
  imports: [RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notification-nav.component.html',
})
export class NotificationNavComponent {
  protected readonly unread = inject(NotificationBadgeService).unread;
}
