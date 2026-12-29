import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

import { PERM } from '@core/admin';
import { AuthService } from '@core/auth';
import { ScrollActiveTabDirective } from '@shared/utils/scroll-active-tab.directive';

interface AdminLink {
  path: string;
  label: string;
  icon: string;
  /** Needed to see the link; none for the overview, whose blocks have their own. */
  permission?: string;
}

const GROUPS: { label: string; links: AdminLink[] }[] = [
  {
    label: 'admin.nav.general',
    links: [{ path: '/admin', label: 'admin.overview.title', icon: 'pi-th-large' }],
  },
  {
    label: 'admin.nav.access',
    links: [
      { path: '/admin/users', label: 'admin.users.title', icon: 'pi-users', permission: PERM.users.list },
      { path: '/admin/security/roles', label: 'admin.roles.title', icon: 'pi-key', permission: PERM.roles.list },
      { path: '/admin/security/permissions', label: 'admin.permissions.title', icon: 'pi-lock', permission: PERM.permissions.list },
      { path: '/admin/sso', label: 'admin.sso.title', icon: 'pi-sign-in', permission: PERM.settings.read },
    ],
  },
  {
    label: 'admin.nav.data',
    links: [{ path: '/admin/references', label: 'admin.references.title', icon: 'pi-tags', permission: PERM.references.list }],
  },
  {
    label: 'admin.nav.system',
    links: [{ path: '/admin/security/audit', label: 'admin.audit.title', icon: 'pi-history', permission: PERM.audit.read }],
  },
];

/** Admin shell: page header, grouped side navigation (a scrollable row on small screens) and the outlet. */
@Component({
  selector: 'app-admin-layout',
  imports: [ScrollActiveTabDirective, RouterOutlet, RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './admin-layout.component.html',
})
export class AdminLayoutComponent {
  private readonly auth = inject(AuthService);

  protected readonly groups = computed(() =>
    GROUPS.map((group) => ({
      ...group,
      links: group.links.filter((l) => !l.permission || this.auth.hasPermission(l.permission)),
    })).filter((group) => group.links.length),
  );
}
