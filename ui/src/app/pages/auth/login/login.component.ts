import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { InputText } from 'primeng/inputtext';
import { Password } from 'primeng/password';
import { ButtonModule } from 'primeng/button';
import { Card } from 'primeng/card';

import { ApiError, AuthService, safeReturnUrl } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LanguageSelectorComponent } from '@shared/components/language-selector/language-selector.component';

interface SsoProvider {
  id: string;
  label: string;
}

const SSO_PROVIDERS: readonly SsoProvider[] = [{ id: 'authelia', label: 'Authelia' }];

@Component({
  selector: 'app-login',
  imports: [
    ReactiveFormsModule,
    RouterLink,
    TranslatePipe,
    InputText,
    Password,
    ButtonModule,
    Card,
    LanguageSelectorComponent,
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

  protected readonly providers = SSO_PROVIDERS;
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
      next: () => void this.router.navigateByUrl(safeReturnUrl(this.returnUrl())),
      error: (err: ApiError) => {
        this.loading.set(false);
        this.formError.set(this.mapLoginError(err));
      },
    });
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
