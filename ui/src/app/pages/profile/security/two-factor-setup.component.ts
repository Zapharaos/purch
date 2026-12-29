import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, FormsModule, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Password } from 'primeng/password';
import { Skeleton } from 'primeng/skeleton';
import { Step, StepList, Stepper } from 'primeng/stepper';

import { TwofactorSetup, TwoFactorService } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { TwoFactorCodeComponent } from '@shared/components/two-factor-code/two-factor-code.component';
import { copyToClipboard } from '@shared/utils/clipboard';
import { applyServerFieldError } from '@shared/utils/server-errors';

import { RecoveryCodesComponent } from './recovery-codes.component';
import { SecurityPageHeaderComponent } from './security-page-header.component';

/**
 * Enable two-factor authentication: enter the current password (not for SSO accounts), link the
 * authenticator app (QR code, then a first code), then show the recovery codes once. The QR code comes from the Purch backend:
 * nothing is sent to a third party.
 */
@Component({
  selector: 'app-two-factor-setup',
  imports: [
    FormsModule,
    ReactiveFormsModule,
    TranslatePipe,
    ButtonModule,
    Password,
    Skeleton,
    Stepper,
    StepList,
    Step,
    TwoFactorCodeComponent,
    RecoveryCodesComponent,
    SecurityPageHeaderComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './two-factor-setup.component.html',
})
export class TwoFactorSetupComponent implements OnInit {
  private readonly api = inject(TwoFactorService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  protected readonly isSso = this.auth.isSso;
  protected readonly form = new FormGroup({
    currentPassword: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
  });
  protected readonly passwordError = signal<string | null>(null);
  protected readonly busy = signal(false);
  protected readonly setup = signal<TwofactorSetup | null>(null);
  protected readonly recoveryCodes = signal<string[] | null>(null);
  protected readonly code = signal('');
  protected readonly codeError = signal(false);

  ngOnInit(): void {
    if (this.isSso()) {
      this.begin();
    }
  }

  /** Asks for a new secret each time: an abandoned setup stays unused. */
  protected begin(): void {
    if (this.busy()) {
      return;
    }
    if (!this.isSso() && !this.form.getRawValue().currentPassword) {
      this.passwordError.set(this.translate.instant('validation.required'));
      return;
    }
    this.busy.set(true);
    this.passwordError.set(null);
    this.api.beginTwoFactorSetup(this.form.getRawValue()).subscribe({
      next: (setup) => {
        this.busy.set(false);
        this.setup.set(setup);
      },
      error: (err: ApiError) => {
        this.busy.set(false);
        if (applyServerFieldError(this.form, err, this.translate)) {
          this.passwordError.set(this.form.controls.currentPassword.getError('server'));
          return;
        }
        this.toast('error', apiErrorMessage(this.translate, err));
        this.leave();
      },
    });
  }

  protected confirm(): void {
    const code = this.code();
    if (!code || this.busy()) {
      return;
    }
    this.busy.set(true);
    this.codeError.set(false);
    this.api.confirmTwoFactorSetup({ code }).subscribe({
      next: (res) => {
        this.busy.set(false);
        this.recoveryCodes.set(res.recoveryCodes ?? []);
        this.toast('success', this.translate.instant('profile.twoFactor.messages.enabled'));
      },
      error: (err: ApiError) => {
        this.busy.set(false);
        this.code.set('');
        if (err.code === 'two-factor-code-invalid') {
          this.codeError.set(true);
        } else {
          this.toast('error', apiErrorMessage(this.translate, err));
        }
      },
    });
  }

  protected leave(): void {
    void this.router.navigateByUrl('/app/profile/security');
  }

  /** "JBSW Y3DP ..." is easier to type in an authenticator app. */
  protected groupSecret(secret = ''): string {
    return secret.replace(/(.{4})/g, '$1 ').trim();
  }

  protected copySecret(secret = ''): void {
    void copyToClipboard(secret, this.messages, this.translate);
  }

  private toast(severity: 'success' | 'error', detail: string): void {
    this.messages.add({ severity, summary: this.translate.instant('toast.' + severity), detail });
  }
}
