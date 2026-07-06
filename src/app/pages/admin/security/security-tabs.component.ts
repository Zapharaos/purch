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
  template: `
    <nav class="inline-flex p-1 rounded-lg bg-surface-100 dark:bg-surface-800 gap-1">
      @if (auth.hasPermission(rolesList)) {
        <a
          routerLink="/admin/security/roles"
          routerLinkActive="!bg-surface-0 dark:!bg-surface-700 !text-surface-900 dark:!text-surface-0 shadow-sm"
          class="inline-flex items-center h-8 px-3 rounded-md text-sm font-medium text-surface-500 dark:text-surface-400 hover:text-surface-700 dark:hover:text-surface-200 transition-colors">
          {{ 'admin.security.tabs.roles' | translate }}
        </a>
      }
      @if (auth.hasPermission(permsList)) {
        <a
          routerLink="/admin/security/permissions"
          routerLinkActive="!bg-surface-0 dark:!bg-surface-700 !text-surface-900 dark:!text-surface-0 shadow-sm"
          class="inline-flex items-center h-8 px-3 rounded-md text-sm font-medium text-surface-500 dark:text-surface-400 hover:text-surface-700 dark:hover:text-surface-200 transition-colors">
          {{ 'admin.security.tabs.permissions' | translate }}
        </a>
      }
    </nav>
  `,
})
export class SecurityTabsComponent {
  protected readonly auth = inject(AuthService);
  protected readonly rolesList = PERM.roles.list;
  protected readonly permsList = PERM.permissions.list;
}
