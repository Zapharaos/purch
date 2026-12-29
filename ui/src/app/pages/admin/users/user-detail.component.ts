import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { InputText } from 'primeng/inputtext';
import { Password } from 'primeng/password';
import { ButtonModule } from 'primeng/button';
import { TableModule } from 'primeng/table';

import { RolesRole, UsersUser, UsersUserSession } from '@core/api';
import { AdminApiService, PERM } from '@core/admin';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { countryName, flagUrl } from '@shared/utils/country';
import { parseUserAgent } from '@shared/utils/user-agent';

@Component({
  selector: 'app-admin-user-detail',
  imports: [LocalDatePipe, RouterLink, ReactiveFormsModule, TranslatePipe, InputText, Password, ButtonModule, TableModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './user-detail.component.html',
})
export class UserDetailComponent implements OnInit {
  private readonly api = inject(AdminApiService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  readonly id = input.required<string>();

  protected readonly canUpdate = this.auth.hasPermission(PERM.users.update);
  protected readonly canDelete = this.auth.hasPermission(PERM.users.delete);
  protected readonly canPassword = this.auth.hasPermission(PERM.users.password);
  protected readonly canAudit = this.auth.hasPermission(PERM.audit.read);
  protected readonly canRolesList = this.auth.hasPermission(PERM.users.rolesList);
  protected readonly canRolesUpdate = this.auth.hasPermission(PERM.users.rolesUpdate);

  protected readonly allRoles = signal<RolesRole[]>([]);
  protected readonly selectedRoleIds = signal<Set<string>>(new Set());
  protected readonly sessions = signal<UsersUserSession[]>([]);

  /** Whether the user has a second factor. */
  protected readonly twoFactor = signal(false);

  /** Whether an administrator refuses every access to the account. */
  protected readonly blocked = signal(false);

  protected readonly savingInfo = signal(false);
  protected readonly savingRoles = signal(false);
  protected readonly resettingPw = signal(false);
  protected readonly revokingJti = signal<string | null>(null);
  protected readonly revokingAll = signal(false);
  protected readonly disablingTwoFactor = signal(false);
  protected readonly blocking = signal(false);
  protected readonly deleting = signal(false);

  protected readonly isSelf = computed(() => this.auth.currentUser()?.id === this.id());

  /** One's own password is changed from the profile, except with SSO: an administrator adds a local one here. */
  protected readonly canResetPassword = computed(() => this.canPassword && (!this.isSelf() || this.auth.isSso()));

  protected readonly infoForm = new FormGroup({
    email: new FormControl('', { nonNullable: true, validators: [Validators.required, Validators.email] }),
    firstName: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    lastName: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
  });

  protected readonly passwordForm = new FormGroup({
    password: new FormControl('', { nonNullable: true, validators: [Validators.required, Validators.minLength(8)] }),
  });

  ngOnInit(): void {
    const id = this.id();
    this.api.getUser(id).subscribe((user) => this.patchInfo(user));
    this.loadSessions();
    if (this.canPassword && !this.isSelf()) {
      this.api.getUserTwoFactor(id).subscribe({
        next: (status) => this.twoFactor.set(!!status.enabled),
        error: () => undefined,
      });
    }
    if (this.canRolesList) {
      this.api.listRoles().subscribe((roles) => this.allRoles.set(roles));
      this.api.getUserRoles(id).subscribe((roles) =>
        this.selectedRoleIds.set(new Set(roles.map((r) => r.id).filter((x): x is string => !!x))),
      );
    }
  }

  protected toggleRole(role: RolesRole): void {
    if (!role.id) return;
    const next = new Set(this.selectedRoleIds());
    next.has(role.id) ? next.delete(role.id) : next.add(role.id);
    this.selectedRoleIds.set(next);
  }

  protected flag(s: UsersUserSession): string | null {
    return flagUrl(s.countryCode);
  }
  protected country(s: UsersUserSession): string {
    return countryName(s.countryCode, this.translate.currentLang || 'fr') || this.translate.instant('admin.users.unknown');
  }
  protected device(s: UsersUserSession): string {
    const { browser, os } = parseUserAgent(s.userAgent);
    return [browser, os].filter(Boolean).join(' · ') || this.translate.instant('admin.users.unknown');
  }

  protected saveInfo(): void {
    if (this.infoForm.invalid || this.savingInfo()) return;
    this.savingInfo.set(true);
    this.api.updateUser(this.id(), this.infoForm.getRawValue()).subscribe({
      next: (user) => {
        this.savingInfo.set(false);
        this.infoForm.markAsPristine();
        this.patchInfo(user);
        this.toast('success', 'admin.users.updated');
      },
      error: (err: ApiError) => { this.savingInfo.set(false); this.error(err); },
    });
  }

  protected saveRoles(): void {
    this.savingRoles.set(true);
    this.api.setUserRoles(this.id(), [...this.selectedRoleIds()]).subscribe({
      next: () => { this.savingRoles.set(false); this.toast('success', 'admin.users.rolesSaved'); },
      error: (err: ApiError) => { this.savingRoles.set(false); this.error(err); },
    });
  }

  protected resetPassword(): void {
    if (this.passwordForm.invalid || this.resettingPw()) return;
    this.resettingPw.set(true);
    this.api.resetPassword(this.id(), this.passwordForm.getRawValue().password).subscribe({
      next: () => { this.resettingPw.set(false); this.passwordForm.reset(); this.toast('success', 'admin.users.passwordReset'); this.loadSessions(); },
      error: (err: ApiError) => { this.resettingPw.set(false); this.error(err); },
    });
  }

  protected revokeSession(jti: string): void {
    this.revokingJti.set(jti);
    this.api.revokeUserSession(this.id(), jti).subscribe({
      next: () => { this.revokingJti.set(null); this.toast('success', 'admin.users.sessionRevoked'); this.loadSessions(); },
      error: (err: ApiError) => { this.revokingJti.set(null); this.error(err); },
    });
  }

  protected confirmRevokeAll(): void {
    this.confirmation.confirm({
      header: this.translate.instant('admin.users.revokeAll'),
      message: this.translate.instant('admin.users.revokeAllConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptLabel: this.translate.instant('admin.users.revokeAll'),
      rejectLabel: this.translate.instant('admin.common.cancel'),
      accept: () => {
        this.revokingAll.set(true);
        this.api.revokeAllUserSessions(this.id()).subscribe({
          next: () => { this.revokingAll.set(false); this.toast('success', 'admin.users.allSessionsRevoked'); this.loadSessions(); },
          error: (err: ApiError) => { this.revokingAll.set(false); this.error(err); },
        });
      },
    });
  }

  protected confirmDisableTwoFactor(): void {
    this.confirmation.confirm({
      header: this.translate.instant('admin.users.twoFactor.disable'),
      message: this.translate.instant('admin.users.twoFactor.confirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('admin.users.twoFactor.disable'),
      rejectLabel: this.translate.instant('admin.common.cancel'),
      accept: () => {
        this.disablingTwoFactor.set(true);
        this.api.disableUserTwoFactor(this.id()).subscribe({
          next: () => {
            this.disablingTwoFactor.set(false);
            this.twoFactor.set(false);
            this.toast('success', 'admin.users.twoFactor.disabled');
          },
          error: (err: ApiError) => {
            this.disablingTwoFactor.set(false);
            this.error(err);
          },
        });
      },
    });
  }

  protected confirmBlock(): void {
    this.confirmation.confirm({
      header: this.translate.instant('admin.users.block.block'),
      message: this.translate.instant('admin.users.block.confirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('admin.users.block.block'),
      rejectLabel: this.translate.instant('admin.common.cancel'),
      accept: () => this.setBlocked(true),
    });
  }

  protected setBlocked(blocked: boolean): void {
    this.blocking.set(true);
    (blocked ? this.api.blockUser(this.id()) : this.api.unblockUser(this.id())).subscribe({
      next: () => {
        this.blocking.set(false);
        this.blocked.set(blocked);
        this.toast('success', blocked ? 'admin.users.block.blocked' : 'admin.users.block.unblocked');
        this.loadSessions();
      },
      error: (err: ApiError) => { this.blocking.set(false); this.error(err); },
    });
  }

  protected confirmDelete(): void {
    this.confirmation.confirm({
      header: this.translate.instant('admin.users.deleteConfirmHeader'),
      message: this.translate.instant('admin.users.deleteConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('admin.common.delete'),
      rejectLabel: this.translate.instant('admin.common.cancel'),
      accept: () => {
        this.deleting.set(true);
        this.api.deleteUser(this.id()).subscribe({
          next: () => { this.toast('info', 'admin.users.deleted'); void this.router.navigate(['/admin/users']); },
          error: (err: ApiError) => { this.deleting.set(false); this.error(err); },
        });
      },
    });
  }

  private patchInfo(user: UsersUser): void {
    this.infoForm.setValue({ email: user.email ?? '', firstName: user.firstName ?? '', lastName: user.lastName ?? '' });
    this.infoForm.markAsPristine();
    this.blocked.set(!!user.blockedAt);
  }

  private loadSessions(): void {
    // The API returns null (not []) for a user without sessions.
    this.api.getUserSessions(this.id()).subscribe((s) => this.sessions.set(s ?? []));
  }

  private toast(severity: 'success' | 'info', key: string): void {
    this.messages.add({ severity, summary: this.translate.instant(severity === 'success' ? 'toast.success' : 'toast.info'), detail: this.translate.instant(key) });
  }

  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: apiErrorMessage(this.translate, err) });
  }
}
