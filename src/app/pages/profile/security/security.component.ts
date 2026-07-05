import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { Password } from 'primeng/password';
import { ButtonModule } from 'primeng/button';

import { HandlersChangePasswordRequest } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { passwordMatch } from '@shared/validators/auth-validators';
import { applyServerFieldError } from '@shared/utils/server-errors';

@Component({
  selector: 'app-profile-security',
  imports: [ReactiveFormsModule, TranslatePipe, Password, ButtonModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section
      class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
      <div class="flex flex-col gap-0.5 mb-6">
        <h2 class="text-base font-semibold m-0">{{ 'password.title' | translate }}</h2>
        <p class="text-xs text-surface-500 dark:text-surface-400 m-0">
          {{ 'password.subtitle' | translate }}
        </p>
      </div>

      @if (ssoBlocked()) {
        <div
          class="flex items-start gap-3 rounded-lg bg-surface-100 dark:bg-surface-800/60 px-4 py-3 text-sm max-w-md">
          <i class="pi pi-shield text-primary-500 mt-0.5"></i>
          <div class="flex flex-col gap-0.5">
            <span class="font-medium">{{ 'password.ssoBlockedTitle' | translate }}</span>
            <span class="text-surface-500 dark:text-surface-400">
              {{ 'password.ssoBlockedDesc' | translate }}
            </span>
          </div>
        </div>
      } @else {
        @if (formError()) {
          <div
            role="alert"
            class="mb-5 rounded-lg bg-red-50 dark:bg-red-950/40 text-red-700 dark:text-red-300 px-3 py-2 text-sm">
            {{ formError() }}
          </div>
        }

        <form [formGroup]="form" (ngSubmit)="submit()" class="flex flex-col gap-5 max-w-md">
        <div class="flex flex-col gap-1.5">
          <label for="currentPassword" class="text-xs font-medium uppercase tracking-wide text-surface-500">
            {{ 'password.current' | translate }}
          </label>
          <p-password
            inputId="currentPassword"
            formControlName="currentPassword"
            [feedback]="false"
            [toggleMask]="true"
            autocomplete="current-password"
            styleClass="w-full"
            [inputStyleClass]="'w-full'" />
          @if (isInvalid('currentPassword')) {
            <small class="text-red-500">{{ currentError() }}</small>
          }
        </div>

        <div class="flex flex-col gap-1.5">
          <label for="newPassword" class="text-xs font-medium uppercase tracking-wide text-surface-500">
            {{ 'password.new' | translate }}
          </label>
          <p-password
            inputId="newPassword"
            formControlName="password"
            [toggleMask]="true"
            autocomplete="new-password"
            styleClass="w-full"
            [inputStyleClass]="'w-full'" />
          @if (isInvalid('password')) {
            <small class="text-red-500">
              @if (form.controls.password.hasError('server')) {
                {{ form.controls.password.getError('server') }}
              } @else if (form.controls.password.hasError('required')) {
                {{ 'validation.required' | translate }}
              } @else {
                {{ 'validation.passwordLength' | translate }}
              }
            </small>
          }
        </div>

        <div class="flex flex-col gap-1.5">
          <label for="confirmation" class="text-xs font-medium uppercase tracking-wide text-surface-500">
            {{ 'password.confirmation' | translate }}
          </label>
          <p-password
            inputId="confirmation"
            formControlName="confirmation"
            [feedback]="false"
            [toggleMask]="true"
            autocomplete="new-password"
            styleClass="w-full"
            [inputStyleClass]="'w-full'" />
          @if (confirmationInvalid()) {
            <small class="text-red-500">
              @if (form.controls.confirmation.hasError('server')) {
                {{ form.controls.confirmation.getError('server') }}
              } @else if (form.controls.confirmation.hasError('required')) {
                {{ 'validation.required' | translate }}
              } @else {
                {{ 'validation.passwordMismatch' | translate }}
              }
            </small>
          }
        </div>

          <div class="flex justify-end pt-1">
            <p-button
              type="submit"
              size="small"
              [label]="'password.submit' | translate"
              [loading]="loading()"
              [disabled]="loading()" />
          </div>
        </form>
      }
    </section>
  `,
})
export class ProfileSecurityComponent {
  private readonly auth = inject(AuthService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  protected readonly loading = signal(false);
  protected readonly formError = signal<string | null>(null);
  /** SSO users cannot set a password: hide the form (proactively via isSso, or after the backend rejects it). */
  protected readonly ssoBlocked = signal(this.auth.isSso());

  protected readonly form = new FormGroup(
    {
      currentPassword: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required],
      }),
      password: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, Validators.minLength(8), Validators.maxLength(64)],
      }),
      confirmation: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    },
    { validators: passwordMatch('password', 'confirmation') },
  );

  protected isInvalid(control: 'currentPassword' | 'password'): boolean {
    const c = this.form.controls[control];
    return c.invalid && (c.touched || c.dirty);
  }

  protected confirmationInvalid(): boolean {
    const c = this.form.controls.confirmation;
    return (c.touched || c.dirty) && (c.invalid || this.form.hasError('passwordMismatch'));
  }

  protected currentError(): string {
    const c = this.form.controls.currentPassword;
    if (c.hasError('server')) {
      return c.getError('server') as string;
    }
    return this.translate.instant('validation.required');
  }

  protected submit(): void {
    if (this.form.invalid || this.loading()) {
      this.form.markAllAsTouched();
      return;
    }
    this.loading.set(true);
    this.formError.set(null);
    const body: HandlersChangePasswordRequest = this.form.getRawValue();

    this.auth.changePassword(body).subscribe({
      next: () => {
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('password.success'),
        });
        this.auth.forceLogout();
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        // SSO users have no local password: switch to the informational state.
        if (err.code === 'sso-password-not-allowed') {
          this.ssoBlocked.set(true);
          return;
        }
        if (!applyServerFieldError(this.form, err, this.translate)) {
          this.formError.set(apiErrorMessage(this.translate, err));
        }
      },
    });
  }
}
