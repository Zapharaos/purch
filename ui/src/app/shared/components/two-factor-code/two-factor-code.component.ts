import { ChangeDetectionStrategy, Component, computed, input, model, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe } from '@ngx-translate/core';
import { InputOtp } from 'primeng/inputotp';
import { InputText } from 'primeng/inputtext';

/** Second factor field: the 6 digits of the authenticator app, or a recovery code. */
@Component({
  selector: 'app-two-factor-code',
  imports: [FormsModule, TranslatePipe, InputOtp, InputText],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './two-factor-code.component.html',
})
export class TwoFactorCodeComponent {
  readonly code = model('');
  readonly invalid = input(false);
  readonly allowRecovery = input(true);
  readonly autofocus = input(false);
  /** Emits once the 6 digits are typed. */
  readonly completed = output<void>();

  private readonly recoveryChosen = signal(false);
  readonly recovery = computed(() => this.allowRecovery() && this.recoveryChosen());
  readonly complete = computed(() =>
    this.recovery() ? this.code().length > 0 : /^\d{6}$/.test(this.code()),
  );

  protected onDigits(value: string | null): void {
    if ((value ?? '') === this.code()) {
      return;
    }
    this.code.set(value ?? '');
    if (this.complete()) {
      this.completed.emit();
    }
  }

  protected toggle(): void {
    this.recoveryChosen.update((v) => !v);
    this.code.set('');
  }
}
