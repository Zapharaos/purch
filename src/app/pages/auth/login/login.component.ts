import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { InputText } from 'primeng/inputtext';
import { Password } from 'primeng/password';
import { ButtonModule } from 'primeng/button';
import { Card } from 'primeng/card';

import { ApiError, AuthService } from '@core/auth';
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
  template: `
    <div class="min-h-screen flex items-center justify-center p-4 relative">
      <div class="absolute top-4 right-4">
        <app-language-selector />
      </div>
      <p-card styleClass="w-full max-w-md">
        <div class="flex flex-col gap-1 mb-6">
          <h1 class="text-2xl font-semibold m-0">{{ 'auth.login.title' | translate }}</h1>
          <p class="text-surface-500 dark:text-surface-400 m-0">
            {{ 'auth.login.subtitle' | translate }}
          </p>
        </div>

        @if (formError()) {
          <div
            role="alert"
            class="mb-4 rounded-md bg-red-50 dark:bg-red-950/40 text-red-700 dark:text-red-300 px-3 py-2 text-sm">
            {{ formError() }}
          </div>
        }

        <form [formGroup]="form" (ngSubmit)="submit()" class="flex flex-col gap-4">
          <div class="flex flex-col gap-1">
            <label for="email" class="text-sm font-medium">{{ 'auth.login.email' | translate }}</label>
            <input
              pInputText
              id="email"
              type="email"
              autocomplete="email"
              formControlName="email"
              class="w-full"
              [attr.aria-invalid]="isInvalid('email')" />
            @if (isInvalid('email')) {
              <small class="text-red-500">{{ 'validation.required' | translate }}</small>
            }
          </div>

          <div class="flex flex-col gap-1">
            <label for="password" class="text-sm font-medium">
              {{ 'auth.login.password' | translate }}
            </label>
            <p-password
              inputId="password"
              formControlName="password"
              [feedback]="false"
              [toggleMask]="true"
              autocomplete="current-password"
              styleClass="w-full"
              [inputStyleClass]="'w-full'" />
            @if (isInvalid('password')) {
              <small class="text-red-500">{{ 'validation.required' | translate }}</small>
            }
          </div>

          <p-button
            type="submit"
            [label]="'auth.login.submit' | translate"
            [loading]="loading()"
            [disabled]="loading()"
            styleClass="w-full" />
        </form>

        @if (providers.length) {
          <div class="flex items-center gap-3 my-5">
            <span class="flex-1 h-px bg-surface-200 dark:bg-surface-700"></span>
            <span class="text-xs uppercase text-surface-400">
              {{ 'auth.login.ssoDivider' | translate }}
            </span>
            <span class="flex-1 h-px bg-surface-200 dark:bg-surface-700"></span>
          </div>
          <div class="flex flex-col gap-2">
            @for (provider of providers; track provider.id) {
              <p-button
                type="button"
                severity="secondary"
                [outlined]="true"
                styleClass="w-full"
                [label]="'auth.login.ssoButton' | translate: { provider: provider.label }"
                (onClick)="startSso(provider.id)" />
            }
          </div>
        }

        <p class="text-sm text-center mt-6 m-0">
          {{ 'auth.login.noAccount' | translate }}
          <a routerLink="/register" class="text-primary-500 hover:underline font-medium">
            {{ 'auth.login.register' | translate }}
          </a>
        </p>
      </p-card>
    </div>
  `,
})
export class LoginComponent {
  private readonly fb = inject(FormBuilder);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);

  /** Bound from the `?reason=` query param via withComponentInputBinding. */
  readonly reason = input<string>();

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
      next: () => void this.router.navigateByUrl('/app/profile'),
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
