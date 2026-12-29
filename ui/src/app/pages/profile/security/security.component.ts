import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { Skeleton } from 'primeng/skeleton';

import { TwofactorStatus, TwoFactorService } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { TwoFactorCodeComponent } from '@shared/components/two-factor-code/two-factor-code.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';

import { RecoveryCodesComponent } from './recovery-codes.component';

/** Below this number of unused recovery codes, the user is invited to regenerate them. */
const LOW_RECOVERY_CODES = 3;

/**
 * Security tab: one row per setting. Changing the email or the password and enabling
 * two-factor authentication open their own page; disabling it and regenerating the
 * recovery codes only ask for a code, in a dialog.
 */
@Component({
  selector: 'app-profile-security',
  imports: [
    LocalDatePipe,
    FormsModule,
    RouterLink,
    TranslatePipe,
    ButtonModule,
    Dialog,
    Skeleton,
    RecoveryCodesComponent,
    TwoFactorCodeComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './security.component.html',
})
export class ProfileSecurityComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly api = inject(TwoFactorService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  protected readonly rowIcon =
    'hidden sm:inline-flex items-center justify-center w-10 h-10 shrink-0 rounded-lg ' +
    'bg-surface-100 dark:bg-surface-800 text-surface-600 dark:text-surface-300';

  protected readonly user = this.auth.currentUser;
  protected readonly isSso = this.auth.isSso;
  protected readonly loading = signal(true);
  protected readonly busy = signal(false);
  protected readonly status = signal<TwofactorStatus | null>(null);
  protected readonly recoveryCodes = signal<string[] | null>(null);
  protected readonly prompt = signal<'disable' | 'regenerate' | null>(null);
  protected readonly code = signal('');
  protected readonly codeError = signal(false);
  protected readonly lowRecoveryCodes = computed(
    () => (this.status()?.recoveryCodesRemaining ?? 0) <= LOW_RECOVERY_CODES,
  );

  ngOnInit(): void {
    this.load();
  }

  protected openPrompt(action: 'disable' | 'regenerate'): void {
    this.code.set('');
    this.codeError.set(false);
    this.prompt.set(action);
  }

  protected submitPrompt(): void {
    const code = this.code();
    if (!code || this.busy()) {
      return;
    }
    this.busy.set(true);
    this.codeError.set(false);
    const error = (err: ApiError) => {
      this.busy.set(false);
      this.code.set('');
      if (err.code === 'two-factor-code-invalid') {
        this.codeError.set(true);
      } else {
        this.toastError(err);
      }
    };

    if (this.prompt() === 'disable') {
      this.api.disableTwoFactor({ code }).subscribe({
        next: () => {
          this.busy.set(false);
          this.prompt.set(null);
          this.messages.add({
            severity: 'success',
            summary: this.translate.instant('toast.success'),
            detail: this.translate.instant('profile.twoFactor.messages.disabled'),
          });
          this.load();
        },
        error,
      });
    } else {
      this.api.regenerateRecoveryCodes({ code }).subscribe({
        next: (res) => {
          this.busy.set(false);
          this.prompt.set(null);
          this.recoveryCodes.set(res.recoveryCodes ?? []);
        },
        error,
      });
    }
  }

  protected closeRecoveryCodes(): void {
    this.recoveryCodes.set(null);
    this.load();
  }

  private load(): void {
    this.api.getTwoFactorStatus().subscribe({
      next: (status) => {
        this.status.set(status);
        this.loading.set(false);
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.toastError(err);
      },
    });
  }

  private toastError(err: ApiError): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: apiErrorMessage(this.translate, err),
    });
  }
}
