import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';

import { PaymentsAccount } from '@core/api';
import { accountKindIcon, PaymentAccountStore } from '@shared/payments/payment-account-store.service';

/**
 * Logo tile of a bank or card. The logo is fetched with auth through the store
 * (cached per version); falls back to a bank/card icon when there is none.
 */
@Component({
  selector: 'app-account-logo',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './account-logo.component.html',
})
export class AccountLogoComponent {
  private readonly store = inject(PaymentAccountStore);

  readonly account = input<PaymentsAccount | undefined>();
  /** Tailwind size classes of the tile. */
  readonly size = input('w-8 h-8');

  protected readonly src = signal<string | null>(null);
  protected readonly kindIcon = accountKindIcon;

  constructor() {
    effect((onCleanup) => {
      const a = this.account();
      this.src.set(null);
      if (!a?.id || !a.hasLogo) {
        return;
      }
      const sub = this.store.logoUrl(a.id, a.updatedAt).subscribe({
        next: (url) => this.src.set(url),
        error: () => this.src.set(null),
      });
      onCleanup(() => sub.unsubscribe());
    });
  }
}
