import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, viewChild } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormBuilder, FormsModule, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { catchError, EMPTY } from 'rxjs';
import { InputText } from 'primeng/inputtext';
import { Password } from 'primeng/password';
import { ButtonModule } from 'primeng/button';
import { Card } from 'primeng/card';

import { ApiError, AuthService, safeReturnUrl } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LanguageSelectorComponent } from '@shared/components/language-selector/language-selector.component';
import { TwoFactorCodeComponent } from '@shared/components/two-factor-code/two-factor-code.component';

@Component({
  selector: 'app-login',
  imports: [
    FormsModule,
    ReactiveFormsModule,
    RouterLink,
    TranslatePipe,
    InputText,
    Password,
    ButtonModule,
    Card,
    LanguageSelectorComponent,
    TwoFactorCodeComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './login.component.html',
})
export class LoginComponent {
  private readonly fb = inject(FormBuilder);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);

  /** Bound from the `?reason=` query param via withComponentInputBinding. */
  readonly reason = input<string>();
  /** `?returnUrl=` set by the auth guard: where to go once logged in. */
  readonly returnUrl = input<string>();

  /** Without an answer, only the password login is offered. */
  protected readonly config = toSignal(this.auth.config().pipe(catchError(() => EMPTY)));
  /** Set while the second factor is required. */
  protected readonly challenge = this.auth.challenge;
  protected readonly field = viewChild(TwoFactorCodeComponent);
  protected readonly code = signal('');
  protected readonly codeError = signal(false);
  protected readonly subtitle = computed(() => {
    if (!this.challenge()) {
      return 'auth.login.subtitle';
    }
    return this.field()?.recovery() ? 'auth.twoFactor.recoveryDescription' : 'auth.twoFactor.description';
  });
  protected readonly loading = signal(false);
  protected readonly formError = signal<string | null>(null);

  protected readonly form = this.fb.nonNullable.group({
    // Login only needs a non-empty identifier; the backend validates credentials,
    // so we intentionally do not enforce email format here.
    email: ['', [Validators.required]],
    password: ['', [Validators.required]],
  });

  constructor() {
    effect(() => {
      if (this.reason() === 'session-expired') {
        this.formError.set(this.translate.instant('auth.login.sessionExpired'));
      }
    });
  }

  protected isInvalid(control: 'email' | 'password'): boolean {
    const c = this.form.controls[control];
    return c.invalid && (c.touched || c.dirty);
  }

  protected submit(): void {
    if (this.form.invalid || this.loading()) {
      this.form.markAllAsTouched();
      return;
    }
    this.loading.set(true);
    this.formError.set(null);
    const { email, password } = this.form.getRawValue();

    this.auth.login(email, password).subscribe({
      next: (done) => this.onLogin(done),
      error: (err: ApiError) => {
        this.loading.set(false);
        this.formError.set(this.mapLoginError(err));
      },
    });
  }

  protected verify(): void {
    const code = this.code();
    if (!code || this.loading()) {
      return;
    }
    this.loading.set(true);
    this.formError.set(null);
    this.codeError.set(false);
    this.auth.verifyTwoFactor(code).subscribe({
      next: (done) => this.onLogin(done),
      error: (err: ApiError) => {
        this.loading.set(false);
        this.code.set('');
        if (err.code === 'two-factor-code-invalid') {
          this.codeError.set(true);
          return;
        }
        if (err.status === 401) {
          this.backToLogin();
        }
        this.formError.set(apiErrorMessage(this.translate, err));
      },
    });
  }

  protected backToLogin(): void {
    this.challenge.set(null);
    this.code.set('');
    this.codeError.set(false);
    this.formError.set(null);
    this.form.controls.password.reset();
  }

  private onLogin(done: boolean): void {
    this.loading.set(false);
    if (done) {
      void this.router.navigateByUrl(safeReturnUrl(this.returnUrl()));
    }
  }

  protected startSso(provider: string): void {
    this.auth.startSso(provider);
  }

  private mapLoginError(err: ApiError): string {
    if (err.status === 401) {
      return this.translate.instant('auth.login.invalidCredentials');
    }
    if (err.status === 429) {
      return this.translate.instant('auth.login.locked', {
        seconds: Math.ceil(err.retryAfter ?? 0),
      });
    }
    return apiErrorMessage(this.translate, err);
  }
}
