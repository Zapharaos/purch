import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { Password } from 'primeng/password';
import { ButtonModule } from 'primeng/button';

import { HandlersChangePasswordRequest, TwoFactorService } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { passwordMatch } from '@shared/validators/auth-validators';
import { applyServerFieldError } from '@shared/utils/server-errors';
import { TwoFactorCodeComponent } from '@shared/components/two-factor-code/two-factor-code.component';

import { SecurityPageHeaderComponent } from './security-page-header.component';

@Component({
  selector: 'app-change-password',
  imports: [
    ReactiveFormsModule,
    TranslatePipe,
    Password,
    ButtonModule,
    SecurityPageHeaderComponent,
    TwoFactorCodeComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './change-password.component.html',
})
export class ChangePasswordComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly twoFactorApi = inject(TwoFactorService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  protected readonly loading = signal(false);
  protected readonly formError = signal<string | null>(null);
  protected readonly twoFactor = signal(false);
  protected readonly code = signal('');
  protected readonly codeError = signal(false);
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

  ngOnInit(): void {
    // On failure the server still asks for the code: the field then appears.
    this.twoFactorApi.getTwoFactorStatus().subscribe({
      next: (status) => this.twoFactor.set(!!status.enabled),
      error: () => undefined,
    });
  }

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
    this.codeError.set(false);
    const body: HandlersChangePasswordRequest = { ...this.form.getRawValue(), code: this.code() };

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
        this.code.set('');
        if (err.code === 'two-factor-code-required') {
          this.twoFactor.set(true);
          return;
        }
        if (err.code === 'two-factor-code-invalid') {
          this.codeError.set(true);
          return;
        }
        if (!applyServerFieldError(this.form, err, this.translate)) {
          this.formError.set(apiErrorMessage(this.translate, err));
        }
      },
    });
  }
}
