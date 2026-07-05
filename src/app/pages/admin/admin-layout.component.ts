import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { PERM } from '@core/admin';
import { AuthService } from '@core/auth';

@Component({
  selector: 'app-admin-layout',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="flex flex-col gap-8">
      <header class="flex flex-col gap-1">
        <h1 class="text-xl font-semibold tracking-tight m-0">{{ 'admin.title' | translate }}</h1>
        <p class="text-sm text-surface-500 dark:text-surface-400 m-0">
          {{ 'admin.subtitle' | translate }}
        </p>
      </header>

      <nav class="flex gap-1 border-b border-surface-200 dark:border-surface-800 -mb-px overflow-x-auto">
        @if (auth.hasAnyPermission(usersPerms)) {
          <a
            routerLink="/admin/users"
            routerLinkActive="!border-primary-500 !text-primary-500 font-medium"
            class="px-4 py-2.5 text-sm border-b-2 border-transparent text-surface-500 dark:text-surface-400 hover:text-surface-800 dark:hover:text-surface-200 transition-colors whitespace-nowrap">
            {{ 'admin.tabs.users' | translate }}
          </a>
        }
        @if (auth.hasAnyPermission(securityPerms)) {
          <a
            routerLink="/admin/security"
            routerLinkActive="!border-primary-500 !text-primary-500 font-medium"
            class="px-4 py-2.5 text-sm border-b-2 border-transparent text-surface-500 dark:text-surface-400 hover:text-surface-800 dark:hover:text-surface-200 transition-colors whitespace-nowrap">
            {{ 'admin.tabs.security' | translate }}
          </a>
        }
      </nav>

      <router-outlet />
    </div>
  `,
})
export class AdminLayoutComponent {
  protected readonly auth = inject(AuthService);
  protected readonly usersPerms = [PERM.users.list, PERM.users.read];
  protected readonly securityPerms = [PERM.roles.list, PERM.permissions.list];
}
