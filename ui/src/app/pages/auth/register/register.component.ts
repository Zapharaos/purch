import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { catchError, EMPTY } from 'rxjs';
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
  templateUrl: './register.component.html',
})
export class RegisterComponent {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  protected readonly config = toSignal(this.auth.config().pipe(catchError(() => EMPTY)));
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
