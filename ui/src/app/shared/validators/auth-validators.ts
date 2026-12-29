import { AbstractControl, FormGroup, ValidationErrors, ValidatorFn } from '@angular/forms';

/**
 * Group-level validator: flags `passwordMismatch` when the two named controls
 * differ. Kept at group level so it never clobbers the controls' own errors.
 */
export function passwordMatch(passwordKey: string, confirmKey: string): ValidatorFn {
  return (group: AbstractControl): ValidationErrors | null => {
    const form = group as FormGroup;
    const password = form.get(passwordKey)?.value;
    const confirmation = form.get(confirmKey)?.value;
    if (!confirmation) {
      return null;
    }
    return password === confirmation ? null : { passwordMismatch: true };
  };
}
