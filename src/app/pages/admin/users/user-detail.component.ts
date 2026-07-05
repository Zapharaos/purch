import { DatePipe } from '@angular/common';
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
import { countryName, flagUrl } from '@shared/utils/country';
import { parseUserAgent } from '@shared/utils/user-agent';

@Component({
  selector: 'app-admin-user-detail',
  imports: [DatePipe, RouterLink, ReactiveFormsModule, TranslatePipe, InputText, Password, ButtonModule, TableModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="flex flex-col gap-6">
      <a routerLink="/admin/users" class="inline-flex items-center gap-1.5 text-sm text-surface-500 hover:text-primary-500 w-fit">
        <i class="pi pi-arrow-left text-xs"></i>{{ 'admin.common.back' | translate }}
      </a>

      <!-- General info -->
      <section class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
        <div class="flex flex-col gap-0.5 mb-5">
          <h2 class="text-base font-semibold m-0">{{ 'admin.users.generalInfo' | translate }}</h2>
          <p class="text-xs text-surface-500 m-0">{{ 'admin.users.generalInfoDesc' | translate }}</p>
        </div>
        <form [formGroup]="infoForm" (ngSubmit)="saveInfo()" class="flex flex-col gap-5">
          <div class="flex flex-col gap-1.5">
            <label for="email" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.users.email' | translate }}</label>
            <input pInputText id="email" type="email" formControlName="email" class="w-full" [readonly]="!canUpdate" />
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-5">
            <div class="flex flex-col gap-1.5">
              <label for="firstName" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.users.firstName' | translate }}</label>
              <input pInputText id="firstName" formControlName="firstName" class="w-full" [readonly]="!canUpdate" />
            </div>
            <div class="flex flex-col gap-1.5">
              <label for="lastName" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.users.lastName' | translate }}</label>
              <input pInputText id="lastName" formControlName="lastName" class="w-full" [readonly]="!canUpdate" />
            </div>
          </div>
          @if (canUpdate) {
            <div class="flex justify-end">
              <p-button type="submit" size="small" [label]="'admin.common.save' | translate" [loading]="savingInfo()" [disabled]="savingInfo() || infoForm.invalid || infoForm.pristine" />
            </div>
          }
        </form>
      </section>

      <!-- Roles -->
      @if (canRolesList) {
        <section class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
          <div class="flex flex-col gap-0.5 mb-5">
            <h2 class="text-base font-semibold m-0">{{ 'admin.users.roles' | translate }}</h2>
            <p class="text-xs text-surface-500 m-0">{{ 'admin.users.rolesDesc' | translate }}</p>
          </div>
          <div class="flex flex-col gap-2.5">
            @for (role of allRoles(); track role.id) {
              <label class="flex items-center gap-2.5 cursor-pointer select-none">
                <input type="checkbox" class="h-4 w-4 rounded accent-primary-500"
                  [checked]="selectedRoleIds().has(role.id!)" [disabled]="!canRolesUpdate" (change)="toggleRole(role)" />
                <span class="text-sm">{{ role.name }}</span>
                @if (role.isAddedByDefault) {
                  <span class="text-[11px] px-1.5 py-0.5 rounded bg-surface-100 dark:bg-surface-800 text-surface-500">{{ 'admin.roles.default' | translate }}</span>
                }
              </label>
            }
          </div>
          @if (canRolesUpdate) {
            <div class="flex justify-end mt-5">
              <p-button size="small" [label]="'admin.common.save' | translate" [loading]="savingRoles()" [disabled]="savingRoles()" (onClick)="saveRoles()" />
            </div>
          }
        </section>
      }

      <!-- Reset password -->
      @if (canPassword) {
        <section class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
          <div class="flex flex-col gap-0.5 mb-5">
            <h2 class="text-base font-semibold m-0">{{ 'admin.users.resetPassword' | translate }}</h2>
            <p class="text-xs text-surface-500 m-0">{{ 'admin.users.resetPasswordDesc' | translate }}</p>
          </div>
          <form [formGroup]="passwordForm" (ngSubmit)="resetPassword()" class="flex flex-col sm:flex-row sm:items-end gap-4 max-w-lg">
            <div class="flex flex-col gap-1.5 flex-1">
              <label for="newPassword" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.users.newPassword' | translate }}</label>
              <p-password inputId="newPassword" formControlName="password" [feedback]="false" [toggleMask]="true" styleClass="w-full" [inputStyleClass]="'w-full'" />
            </div>
            <p-button type="submit" size="small" severity="warn" [label]="'admin.users.resetPassword' | translate" [loading]="resettingPw()" [disabled]="resettingPw() || passwordForm.invalid" />
          </form>
        </section>
      }

      <!-- Sessions -->
      <section class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
        <div class="flex flex-wrap items-center justify-between gap-3 mb-5">
          <div class="flex flex-col gap-0.5">
            <h2 class="text-base font-semibold m-0">{{ 'admin.users.sessions' | translate }}</h2>
            <p class="text-xs text-surface-500 m-0">{{ 'admin.users.sessionsDesc' | translate }}</p>
          </div>
          @if (sessions().length) {
            <p-button size="small" severity="danger" [outlined]="true" icon="pi pi-ban" [label]="'admin.users.revokeAll' | translate" [loading]="revokingAll()" (onClick)="confirmRevokeAll()" />
          }
        </div>
        <p-table [value]="sessions()" [tableStyle]="{ 'min-width': '40rem' }">
          <ng-template pTemplate="header">
            <tr>
              <th>{{ 'admin.users.country' | translate }}</th>
              <th>{{ 'admin.users.device' | translate }}</th>
              <th>{{ 'admin.users.lastSeen' | translate }}</th>
              <th>{{ 'admin.users.sessionStatus' | translate }}</th>
              <th></th>
            </tr>
          </ng-template>
          <ng-template pTemplate="body" let-s>
            <tr [class.opacity-50]="!!s.revokedAt">
              <td class="flex items-center gap-2">
                @if (flag(s)) { <img [src]="flag(s)" width="20" height="15" alt="" class="rounded-sm" /> }
                {{ country(s) }}
              </td>
              <td class="text-surface-600 dark:text-surface-300">{{ device(s) }}</td>
              <td class="text-surface-500">{{ s.lastSeenAt | date: 'short' }}</td>
              <td>
                @if (s.revokedAt) {
                  <span class="text-xs px-2 py-0.5 rounded-full bg-surface-100 dark:bg-surface-800 text-surface-500">{{ 'admin.users.revoked' | translate }}</span>
                } @else if (s.isCurrent) {
                  <span class="text-xs px-2 py-0.5 rounded-full bg-green-100 dark:bg-green-500/15 text-green-700 dark:text-green-400">{{ 'admin.users.current' | translate }}</span>
                } @else {
                  <span class="text-xs text-surface-400">{{ 'admin.users.active' | translate }}</span>
                }
              </td>
              <td class="text-right">
                @if (!s.revokedAt) {
                  <p-button size="small" severity="danger" [text]="true" icon="pi pi-times" [label]="'admin.users.revoke' | translate" [loading]="revokingJti() === s.jti" (onClick)="revokeSession(s.jti)" />
                }
              </td>
            </tr>
          </ng-template>
          <ng-template pTemplate="emptymessage">
            <tr><td colspan="5" class="text-center text-surface-500 py-6">{{ 'admin.users.noSessions' | translate }}</td></tr>
          </ng-template>
        </p-table>
      </section>

      <!-- Danger zone -->
      @if (canDelete) {
        <section class="rounded-xl border border-red-200 dark:border-red-900/50 bg-red-50/40 dark:bg-red-950/20 p-6 sm:p-8 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
          <div class="flex flex-col gap-0.5">
            <h2 class="text-base font-semibold m-0 text-red-700 dark:text-red-400">{{ 'admin.users.delete' | translate }}</h2>
            <p class="text-xs text-red-600/80 dark:text-red-400/70 m-0">
              {{ (isSelf() ? 'admin.users.cannotDeleteSelf' : 'admin.users.deleteDesc') | translate }}
            </p>
          </div>
          <p-button size="small" severity="danger" icon="pi pi-trash" [label]="'admin.users.delete' | translate" [loading]="deleting()" [disabled]="isSelf()" (onClick)="confirmDelete()" />
        </section>
      }
    </div>
  `,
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
  protected readonly canRolesList = this.auth.hasPermission(PERM.users.rolesList);
  protected readonly canRolesUpdate = this.auth.hasPermission(PERM.users.rolesUpdate);

  protected readonly allRoles = signal<RolesRole[]>([]);
  protected readonly selectedRoleIds = signal<Set<string>>(new Set());
  protected readonly sessions = signal<UsersUserSession[]>([]);

  protected readonly savingInfo = signal(false);
  protected readonly savingRoles = signal(false);
  protected readonly resettingPw = signal(false);
  protected readonly revokingJti = signal<string | null>(null);
  protected readonly revokingAll = signal(false);
  protected readonly deleting = signal(false);

  protected readonly isSelf = computed(() => this.auth.currentUser()?.id === this.id());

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
  }

  private loadSessions(): void {
    this.api.getUserSessions(this.id()).subscribe((s) => this.sessions.set(s));
  }

  private toast(severity: 'success' | 'info', key: string): void {
    this.messages.add({ severity, summary: this.translate.instant(severity === 'success' ? 'toast.success' : 'toast.info'), detail: this.translate.instant(key) });
  }

  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: err.code || this.translate.instant('errors.generic') });
  }
}
