import { FormGroup } from '@angular/forms';
import { TranslateService } from '@ngx-translate/core';

import { ApiError } from '@core/auth';
import { errorMessage } from '@core/i18n/error-message';

/** Maps a backend error code to the form control it should be surfaced on. */
const FIELD_BY_CODE: Readonly<Record<string, string>> = {
  'email-required': 'email',
  'email-invalid': 'email',
  'email-already-exists': 'email',
  'firstname-required': 'firstName',
  'lastname-required': 'lastName',
  'password-required': 'password',
  'password-invalid': 'password',
  'confirmation-required': 'confirmation',
  'confirmation-invalid': 'confirmation',
  'current-password-invalid': 'currentPassword',
};

/**
 * Attaches a translated server error to the matching form control.
 * Returns true when it was attached to a field, false when the caller should
 * fall back to a form-level banner.
 */
export function applyServerFieldError(
  form: FormGroup,
  error: ApiError | undefined,
  translate: TranslateService,
): boolean {
  const field = error?.code ? FIELD_BY_CODE[error.code] : undefined;
  const control = field ? form.get(field) : null;
  if (control && error?.code) {
    control.setErrors({ server: errorMessage(translate, error.code) });
    control.markAsTouched();
    return true;
  }
  return false;
}
