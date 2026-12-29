import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { PERM } from '@core/admin';
import { AuthService } from '@core/auth';

/**
 * Roles/Permissions segmented switcher, embedded directly in each list's header
 * row (acts as the section title) so there's no orphaned sub-nav or duplicate
 * heading. Mirrors flav-ui's `SecurityTabsComponent`.
 */
@Component({
  selector: 'app-security-tabs',
  imports: [RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './security-tabs.component.html',
})
export class SecurityTabsComponent {
  protected readonly auth = inject(AuthService);
  protected readonly rolesList = PERM.roles.list;
  protected readonly permsList = PERM.permissions.list;
  protected readonly auditRead = PERM.audit.read;
}
