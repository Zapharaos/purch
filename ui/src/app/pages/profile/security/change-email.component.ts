import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { Password } from 'primeng/password';

import { TwoFactorService } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { TwoFactorCodeComponent } from '@shared/components/two-factor-code/two-factor-code.component';
import { applyServerFieldError } from '@shared/utils/server-errors';

import { SecurityPageHeaderComponent } from './security-page-header.component';

/** Change the email: the current password, and the second factor when enabled, are required. */
@Component({
  selector: 'app-change-email',
  imports: [
    ReactiveFormsModule,
    TranslatePipe,
    ButtonModule,
    InputText,
    Password,
    SecurityPageHeaderComponent,
    TwoFactorCodeComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './change-email.component.html',
})
export class ChangeEmailComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly twoFactorApi = inject(TwoFactorService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  protected readonly user = this.auth.currentUser;
  protected readonly isSso = this.auth.isSso;
  protected readonly loading = signal(false);
  protected readonly formError = signal<string | null>(null);
  protected readonly twoFactor = signal(false);
  protected readonly code = signal('');
  protected readonly codeError = signal(false);

  protected readonly form = new FormGroup({
    email: new FormControl('', {
      nonNullable: true,
      validators: [Validators.required, Validators.email],
    }),
    currentPassword: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
  });

  ngOnInit(): void {
    // On failure the server still asks for the code: the field then appears.
    this.twoFactorApi.getTwoFactorStatus().subscribe({
      next: (status) => this.twoFactor.set(!!status.enabled),
      error: () => undefined,
    });
  }

  /** Message of an invalid control, once touched. */
  protected error(control: 'email' | 'currentPassword'): string | null {
    const c = this.form.controls[control];
    if (!c.invalid || !(c.touched || c.dirty)) {
      return null;
    }
    return (
      c.getError('server') ??
      this.translate.instant(c.hasError('email') ? 'validation.email' : 'validation.required')
    );
  }

  protected submit(): void {
    if (this.form.invalid || this.loading()) {
      this.form.markAllAsTouched();
      return;
    }
    this.loading.set(true);
    this.formError.set(null);
    this.codeError.set(false);
    this.auth.changeEmail({ ...this.form.getRawValue(), code: this.code() }).subscribe({
      next: () => {
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('profile.security.email.changed'),
        });
        void this.router.navigateByUrl('/app/profile/security');
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.code.set('');
        if (err.code === 'two-factor-code-required') {
          this.twoFactor.set(true);
        } else if (err.code === 'two-factor-code-invalid') {
          this.codeError.set(true);
        } else if (!applyServerFieldError(this.form, err, this.translate)) {
          this.formError.set(apiErrorMessage(this.translate, err));
        }
      },
    });
  }
}
