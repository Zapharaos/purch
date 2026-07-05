import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { InputText } from 'primeng/inputtext';
import { Password } from 'primeng/password';
import { ButtonModule } from 'primeng/button';
import { Card } from 'primeng/card';

import { UsersUserFormRegister } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { passwordMatch } from '@shared/validators/auth-validators';
import { applyServerFieldError } from '@shared/utils/server-errors';
import { LanguageSelectorComponent } from '@shared/components/language-selector/language-selector.component';

@Component({
  selector: 'app-register',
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
      <p-card styleClass="w-full max-w-lg">
        <div class="flex flex-col gap-1 mb-6">
          <h1 class="text-2xl font-semibold m-0">{{ 'auth.register.title' | translate }}</h1>
          <p class="text-surface-500 dark:text-surface-400 m-0">
            {{ 'auth.register.subtitle' | translate }}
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
            <label for="email" class="text-sm font-medium">
              {{ 'auth.register.email' | translate }}
            </label>
            <input pInputText id="email" type="email" autocomplete="email" formControlName="email" class="w-full" />
            @if (isInvalid('email')) {
              <small class="text-red-500">{{ fieldError('email') }}</small>
            }
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div class="flex flex-col gap-1">
              <label for="firstName" class="text-sm font-medium">
                {{ 'auth.register.firstName' | translate }}
              </label>
              <input pInputText id="firstName" formControlName="firstName" class="w-full" />
              @if (isInvalid('firstName')) {
                <small class="text-red-500">{{ fieldError('firstName') }}</small>
              }
            </div>
            <div class="flex flex-col gap-1">
              <label for="lastName" class="text-sm font-medium">
                {{ 'auth.register.lastName' | translate }}
              </label>
              <input pInputText id="lastName" formControlName="lastName" class="w-full" />
              @if (isInvalid('lastName')) {
                <small class="text-red-500">{{ fieldError('lastName') }}</small>
              }
            </div>
          </div>

          <div class="flex flex-col gap-1">
            <label for="password" class="text-sm font-medium">
              {{ 'auth.register.password' | translate }}
            </label>
            <p-password
              inputId="password"
              formControlName="password"
              [toggleMask]="true"
              autocomplete="new-password"
              styleClass="w-full"
              [inputStyleClass]="'w-full'" />
            @if (isInvalid('password')) {
              <small class="text-red-500">{{ fieldError('password') }}</small>
            }
          </div>

          <div class="flex flex-col gap-1">
            <label for="confirmation" class="text-sm font-medium">
              {{ 'auth.register.confirmation' | translate }}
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

          <p-button
            type="submit"
            [label]="'auth.register.submit' | translate"
            [loading]="loading()"
            [disabled]="loading()"
            styleClass="w-full" />
        </form>

        <p class="text-sm text-center mt-6 m-0">
          {{ 'auth.register.haveAccount' | translate }}
          <a routerLink="/login" class="text-primary-500 hover:underline font-medium">
            {{ 'auth.register.login' | translate }}
          </a>
        </p>
      </p-card>
    </div>
  `,
})
export class RegisterComponent {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  protected readonly loading = signal(false);
  protected readonly formError = signal<string | null>(null);

  protected readonly form = new FormGroup(
    {
      email: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, Validators.email],
      }),
      firstName: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
      lastName: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
      password: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, Validators.minLength(8), Validators.maxLength(64)],
      }),
      confirmation: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    },
    { validators: passwordMatch('password', 'confirmation') },
  );

  protected isInvalid(
    control: 'email' | 'firstName' | 'lastName' | 'password' | 'confirmation',
  ): boolean {
    const c = this.form.controls[control];
    return c.invalid && (c.touched || c.dirty);
  }

  protected confirmationInvalid(): boolean {
    const c = this.form.controls.confirmation;
    const touched = c.touched || c.dirty;
    return touched && (c.invalid || this.form.hasError('passwordMismatch'));
  }

  protected fieldError(control: 'email' | 'firstName' | 'lastName' | 'password'): string {
    const c = this.form.controls[control];
    if (c.hasError('server')) {
      return c.getError('server') as string;
    }
    if (c.hasError('required')) {
      return this.translate.instant('validation.required');
    }
    if (control === 'email' && c.hasError('email')) {
      return this.translate.instant('validation.email');
    }
    if (control === 'password' && (c.hasError('minlength') || c.hasError('maxlength'))) {
      return this.translate.instant('validation.passwordLength');
    }
    return this.translate.instant('errors.generic');
  }

  protected submit(): void {
    if (this.form.invalid || this.loading()) {
      this.form.markAllAsTouched();
      return;
    }
    this.loading.set(true);
    this.formError.set(null);
    const raw = this.form.getRawValue();

    const payload: UsersUserFormRegister = {
      email: raw.email,
      firstName: raw.firstName,
      lastName: raw.lastName,
      password: raw.password,
      confirmation: raw.confirmation,
    };

    this.auth.register(payload).subscribe({
      next: () => {
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('auth.register.success'),
        });
        void this.router.navigateByUrl('/login');
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.handleError(err);
      },
    });
  }

  private handleError(err: ApiError): void {
    if (err.status === 404) {
      this.formError.set(this.translate.instant('auth.register.closed'));
      return;
    }
    if (!applyServerFieldError(this.form, err, this.translate)) {
      this.formError.set(apiErrorMessage(this.translate, err));
    }
  }
}
