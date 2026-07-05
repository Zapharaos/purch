import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { InputText } from 'primeng/inputtext';
import { ButtonModule } from 'primeng/button';

import { UsersUserUpdateSelf } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage, errorMessage } from '@core/i18n/error-message';
import { applyServerFieldError } from '@shared/utils/server-errors';

@Component({
  selector: 'app-account',
  imports: [ReactiveFormsModule, TranslatePipe, InputText, ButtonModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="flex flex-col gap-6">
      <!-- Personal information -->
      <section
        class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
        <div class="flex flex-wrap items-start justify-between gap-3 mb-6">
          <div class="flex flex-col gap-0.5">
            <h2 class="text-base font-semibold m-0">{{ 'profile.personalInfo' | translate }}</h2>
            <p class="text-xs text-surface-500 dark:text-surface-400 m-0">
              {{ 'profile.personalInfoDesc' | translate }}
            </p>
          </div>
          @if (roles().length) {
            <div class="flex flex-wrap gap-1.5">
              @for (role of roles(); track role) {
                <span
                  class="px-2 py-0.5 rounded-full text-xs bg-primary-50 dark:bg-primary-500/10 text-primary-600 dark:text-primary-400">
                  {{ role }}
                </span>
              }
            </div>
          }
        </div>

        <form [formGroup]="form" (ngSubmit)="save()" class="flex flex-col gap-5">
          <div class="flex flex-col gap-1.5">
            <label for="email" class="text-xs font-medium uppercase tracking-wide text-surface-500">
              {{ 'profile.email' | translate }}
            </label>
            <input
              pInputText
              id="email"
              type="email"
              formControlName="email"
              class="w-full"
              [readonly]="emailReadonly()"
              [class.opacity-60]="emailReadonly()" />
            @if (emailReadonly()) {
              <small class="text-surface-500 dark:text-surface-400">
                {{ 'profile.emailSsoReadonly' | translate }}
              </small>
            } @else if (isInvalid('email')) {
              <small class="text-red-500">{{ emailError() }}</small>
            }
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-5">
            <div class="flex flex-col gap-1.5">
              <label for="firstName" class="text-xs font-medium uppercase tracking-wide text-surface-500">
                {{ 'profile.firstName' | translate }}
              </label>
              <input pInputText id="firstName" formControlName="firstName" class="w-full" />
              @if (isInvalid('firstName')) {
                <small class="text-red-500">{{ 'validation.required' | translate }}</small>
              }
            </div>
            <div class="flex flex-col gap-1.5">
              <label for="lastName" class="text-xs font-medium uppercase tracking-wide text-surface-500">
                {{ 'profile.lastName' | translate }}
              </label>
              <input pInputText id="lastName" formControlName="lastName" class="w-full" />
              @if (isInvalid('lastName')) {
                <small class="text-red-500">{{ 'validation.required' | translate }}</small>
              }
            </div>
          </div>

          <div class="flex justify-end pt-1">
            <p-button
              type="submit"
              size="small"
              [label]="'profile.save' | translate"
              [loading]="saving()"
              [disabled]="saving() || form.pristine" />
          </div>
        </form>
      </section>

      <!-- Current session -->
      <section
        class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div class="flex flex-col gap-0.5">
          <h2 class="text-base font-semibold m-0">{{ 'profile.sessionCard' | translate }}</h2>
          <p class="text-xs text-surface-500 dark:text-surface-400 m-0">
            {{ 'profile.logoutDesc' | translate }}
          </p>
        </div>
        <p-button
          size="small"
          severity="secondary"
          [outlined]="true"
          icon="pi pi-sign-out"
          [label]="'profile.logout' | translate"
          [loading]="loggingOut()"
          (onClick)="logout()" />
      </section>

      <!-- Danger zone -->
      <section
        class="rounded-xl border border-red-200 dark:border-red-900/50 bg-red-50/40 dark:bg-red-950/20 p-6 sm:p-8 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div class="flex flex-col gap-0.5">
          <h2 class="text-base font-semibold m-0 text-red-700 dark:text-red-400">
            {{ 'profile.dangerZone' | translate }}
          </h2>
          <p class="text-xs text-red-600/80 dark:text-red-400/70 m-0">
            {{ 'profile.deleteConfirm' | translate }}
          </p>
        </div>
        <p-button
          size="small"
          severity="danger"
          icon="pi pi-trash"
          [label]="'profile.deleteAccount' | translate"
          [loading]="deleting()"
          (onClick)="confirmDelete()" />
      </section>
    </div>
  `,
})
export class AccountComponent {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  protected readonly saving = signal(false);
  protected readonly deleting = signal(false);
  protected readonly loggingOut = signal(false);
  protected readonly roles = signal<string[]>([]);
  /** Email is read-only for SSO users (proactively via isSso, or after a sso-email-read-only error). */
  protected readonly emailReadonly = signal(this.auth.isSso());

  private originalEmail = '';

  protected readonly form = new FormGroup({
    email: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.email],
    }),
    firstName: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    lastName: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
  });

  constructor() {
    const user = this.auth.currentUser();
    if (user) {
      this.originalEmail = user.email ?? '';
      this.form.setValue({
        email: user.email ?? '',
        firstName: user.firstName ?? '',
        lastName: user.lastName ?? '',
      });
      this.roles.set((user.roles ?? []).map((r) => r.name ?? '').filter((n) => n.length > 0));
    }
  }

  protected isInvalid(control: 'email' | 'firstName' | 'lastName'): boolean {
    const c = this.form.controls[control];
    return c.invalid && (c.touched || c.dirty);
  }

  protected emailError(): string {
    const c = this.form.controls.email;
    if (c.hasError('server')) {
      return c.getError('server') as string;
    }
    if (c.hasError('required')) {
      return this.translate.instant('validation.required');
    }
    return this.translate.instant('validation.email');
  }

  protected save(): void {
    if (this.form.invalid || this.saving()) {
      this.form.markAllAsTouched();
      return;
    }
    this.saving.set(true);
    const raw = this.form.getRawValue();
    const update: UsersUserUpdateSelf = {
      firstName: raw.firstName,
      lastName: raw.lastName,
    };
    // Never send the email for SSO users — their email is managed by the IdP.
    if (!this.emailReadonly()) {
      update.email = raw.email;
    }

    this.auth.updateProfile(update).subscribe({
      next: () => {
        this.saving.set(false);
        this.originalEmail = raw.email;
        this.form.markAsPristine();
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('profile.updated'),
        });
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        // SSO users cannot change their email: lock the field and revert.
        if (err.code === 'sso-email-read-only') {
          this.emailReadonly.set(true);
          this.form.controls.email.setValue(this.originalEmail);
          this.messages.add({
            severity: 'warn',
            summary: this.translate.instant('toast.info'),
            detail: errorMessage(this.translate, err.code),
          });
          return;
        }
        if (!applyServerFieldError(this.form, err, this.translate)) {
          this.messages.add({
            severity: 'error',
            summary: this.translate.instant('toast.error'),
            detail: apiErrorMessage(this.translate, err),
          });
        }
      },
    });
  }

  protected logout(): void {
    if (this.loggingOut()) {
      return;
    }
    this.loggingOut.set(true);
    this.auth.logout().subscribe({
      next: () => this.leave('shell.loggedOut'),
      error: () => this.leave('shell.loggedOut'),
    });
  }

  protected confirmDelete(): void {
    this.confirmation.confirm({
      header: this.translate.instant('profile.deleteConfirmHeader'),
      message: this.translate.instant('profile.deleteConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => this.deleteAccount(),
    });
  }

  private deleteAccount(): void {
    this.deleting.set(true);
    this.auth.deleteAccount().subscribe({
      next: () => this.leave('profile.deleted'),
      error: () => this.leave('profile.deleted'),
    });
  }

  private leave(detailKey: string): void {
    this.messages.add({
      severity: 'info',
      summary: this.translate.instant('toast.info'),
      detail: this.translate.instant(detailKey),
    });
    void this.router.navigateByUrl('/login');
  }
}
