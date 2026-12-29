import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { PERM } from '@core/admin';
import { AuthService } from '@core/auth';

@Component({
  selector: 'app-admin-layout',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './admin-layout.component.html',
})
export class AdminLayoutComponent {
  protected readonly auth = inject(AuthService);
  protected readonly usersPerms = [PERM.users.list, PERM.users.read];
  protected readonly securityPerms = [PERM.roles.list, PERM.permissions.list, PERM.audit.read];
  protected readonly settingsRead = PERM.settings.read;
  protected readonly referencesPerms = [PERM.references.list];
}
