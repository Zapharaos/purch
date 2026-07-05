import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { PERM } from '@core/admin';
import { AuthService } from '@core/auth';

@Component({
  selector: 'app-admin-security-layout',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="flex flex-col gap-6">
      <nav class="flex gap-1">
        @if (auth.hasPermission(rolesList)) {
          <a
            routerLink="/admin/security/roles"
            routerLinkActive="!bg-primary-500/10 !text-primary-500 font-medium"
            class="px-3 py-1.5 rounded-lg text-sm text-surface-500 dark:text-surface-400 hover:bg-surface-100 dark:hover:bg-surface-800/60 transition-colors">
            {{ 'admin.security.tabs.roles' | translate }}
          </a>
        }
        @if (auth.hasPermission(permsList)) {
          <a
            routerLink="/admin/security/permissions"
            routerLinkActive="!bg-primary-500/10 !text-primary-500 font-medium"
            class="px-3 py-1.5 rounded-lg text-sm text-surface-500 dark:text-surface-400 hover:bg-surface-100 dark:hover:bg-surface-800/60 transition-colors">
            {{ 'admin.security.tabs.permissions' | translate }}
          </a>
        }
      </nav>

      <router-outlet />
    </div>
  `,
})
export class SecurityLayoutComponent {
  protected readonly auth = inject(AuthService);
  protected readonly rolesList = PERM.roles.list;
  protected readonly permsList = PERM.permissions.list;
}
