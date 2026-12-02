import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { TranslatePipe } from '@ngx-translate/core';

import { MoneyPipe } from './money.pipe';

/**
 * Amount display for multi-currency: when a base-currency amount is known and the
 * original currency differs, the base amount is primary (prefixed with "≈" when it
 * is an FX estimate) and the original amount follows in small grey ("paid in").
 * Otherwise the original amount alone is shown.
 *
 * Usage: `<app-fx-money [cents]="p.priceCents" [currency]="p.currency" [baseCents]="p.priceBaseCents" [baseCurrency]="p.baseCurrency" [estimate]="!p.priceBaseManual" />`
 */
@Component({
  selector: 'app-fx-money',
  imports: [MoneyPipe, TranslatePipe],
  templateUrl: './fx-money.component.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FxMoneyComponent {
  readonly cents = input<number | null | undefined>();
  readonly currency = input<string | null | undefined>();
  readonly baseCents = input<number | null | undefined>();
  readonly baseCurrency = input<string | null | undefined>();
  /** The base amount is an FX estimate (vs the amount actually charged). */
  readonly estimate = input(true);
  /** Put the original amount on its own line (KPI tiles). */
  readonly stacked = input(false);
  /** Hide the original amount (e.g. already shown once in a header badge). */
  readonly hideOriginal = input(false);

  protected readonly converted = computed(
    () => this.baseCents() != null && !!this.baseCurrency() && this.baseCurrency() !== this.currency(),
  );
}
