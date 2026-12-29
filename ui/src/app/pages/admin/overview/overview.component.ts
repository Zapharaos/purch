import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { Skeleton } from 'primeng/skeleton';
import { Tag } from 'primeng/tag';
import { ToggleSwitch } from 'primeng/toggleswitch';
import { catchError, forkJoin, Observable, of } from 'rxjs';

import {
  EventsAuthEvent,
  HandlersAuthConfigResponse,
  ReferencesService,
  SettingsService,
  SsoSettingsView,
  UsersUser,
} from '@core/api';
import { AdminApiService, PERM } from '@core/admin';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { UserAvatarComponent } from '@shared/components/user-avatar/user-avatar.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { SHARED_REFERENCE_KINDS } from '@shared/vocab/vocab';

import { auditFailed, auditSeverity } from '../security/audit-events';

interface AdminTile {
  label: string;
  route: string;
  icon: string;
  value: number;
  hint: string;
  hintParams?: Record<string, number>;
}

const DAY = 24 * 3600 * 1000;

/** Admin landing page: each block is shown only with its permission, and hidden when its call fails. */
@Component({
  selector: 'app-admin-overview',
  imports: [LocalDatePipe, FormsModule, RouterLink, TranslatePipe, Skeleton, Tag, ToggleSwitch, UserAvatarComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './overview.component.html',
})
export class AdminOverviewComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly api = inject(AdminApiService);
  private readonly references = inject(ReferencesService);
  private readonly settingsApi = inject(SettingsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  protected readonly canUpdateSettings = this.auth.hasPermission(PERM.settings.update);

  protected readonly loading = signal(true);
  protected readonly tiles = signal<AdminTile[]>([]);
  protected readonly events = signal<EventsAuthEvent[] | null>(null);
  protected readonly suspicious = signal(0);
  protected readonly newUsers = signal<UsersUser[] | null>(null);
  protected readonly authConfig = signal<HandlersAuthConfigResponse | null>(null);
  protected readonly sso = signal<SsoSettingsView | null>(null);

  protected readonly severity = auditSeverity;
  protected readonly failed = auditFailed;

  ngOnInit(): void {
    const load = <T>(permission: string, call: () => Observable<T>): Observable<T | null> =>
      this.auth.hasPermission(permission) ? call().pipe(catchError(() => of(null))) : of(null);
    const weekAgo = new Date(Date.now() - 7 * DAY).toISOString();
    const monthAgo = Date.now() - 30 * DAY;

    load(PERM.settings.read, () => this.auth.config()).subscribe((c) => this.authConfig.set(c));
    load(PERM.settings.read, () => this.settingsApi.getSSOSettings()).subscribe((s) => this.sso.set(s));
    load(PERM.audit.read, () =>
      this.api.listAuthEvents({ page: 1, pageSize: 8 }),
    ).subscribe((page) => this.events.set(page && (page.items ?? [])));
    load(PERM.audit.read, () =>
      this.api.listSuspiciousLogins({ from: weekAgo, page: 1, pageSize: 1 }),
    ).subscribe((page) => this.suspicious.set(page?.total ?? 0));

    forkJoin({
      users: load(PERM.users.list, () => this.api.listUsers()),
      roles: load(PERM.roles.list, () => this.api.listRoles()),
      permissions: load(PERM.permissions.list, () => this.api.listPermissions()),
      references: load(PERM.references.list, () =>
        forkJoin(SHARED_REFERENCE_KINDS.map((kind) => this.references.adminListSharedReferences(kind))),
      ),
    }).subscribe(({ users, roles, permissions, references }) => {
      const manage = 'admin.overview.tiles.manage';
      const tiles: AdminTile[] = [];
      if (users) {
        const recent = users
          .filter((u) => u.createdAt && Date.parse(u.createdAt) >= monthAgo)
          .sort((a, b) => Date.parse(b.createdAt!) - Date.parse(a.createdAt!));
        this.newUsers.set(recent.slice(0, 5));
        tiles.push({ label: 'admin.users.title', route: '/admin/users', icon: 'pi-users', value: users.length, hint: 'admin.overview.tiles.usersHint', hintParams: { count: recent.length } });
      }
      if (roles) {
        tiles.push({ label: 'admin.roles.title', route: '/admin/security/roles', icon: 'pi-key', value: roles.length, hint: manage });
      }
      if (permissions) {
        tiles.push({ label: 'admin.permissions.title', route: '/admin/security/permissions', icon: 'pi-lock', value: permissions.length, hint: manage });
      }
      if (references) {
        tiles.push({ label: 'admin.references.title', route: '/admin/references', icon: 'pi-tags', value: references.flat().length, hint: manage });
      }
      this.tiles.set(tiles);
      this.loading.set(false);
    });
  }

  protected setSignup(enabled: boolean): void {
    this.authConfig.update((c) => c && { ...c, signupEnabled: enabled });
    this.settingsApi.updateSignupSettings({ enabled }).subscribe({
      next: () =>
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('admin.overview.signup.saved'),
        }),
      error: (err: ApiError) => {
        this.authConfig.update((c) => c && { ...c, signupEnabled: !enabled });
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail: apiErrorMessage(this.translate, err),
        });
      },
    });
  }
}
