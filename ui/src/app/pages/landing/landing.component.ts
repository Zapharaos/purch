import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { catchError, EMPTY } from 'rxjs';

import { AuthService } from '@core/auth';
import { LanguageService } from '@core/i18n/language.service';
import { LanguageSelectorComponent } from '@shared/components/language-selector/language-selector.component';

@Component({
  selector: 'app-landing',
  imports: [RouterLink, TranslatePipe, LanguageSelectorComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './landing.component.html',
  styles: `
    .settle {
      display: inline-block;
      animation: settle 0.45s cubic-bezier(0.16, 1, 0.3, 1);
    }
    @keyframes settle {
      from {
        transform: translateY(-0.18em);
        filter: blur(6px);
      }
    }
    @media (prefers-reduced-motion: reduce) {
      .settle {
        animation: none;
      }
    }
  `,
})
export class LandingComponent {
  protected readonly lang = inject(LanguageService).current;
  /** Without an answer, the signup is offered: the register page says when it is closed. */
  private readonly config = toSignal(inject(AuthService).config().pipe(catchError(() => EMPTY)));
  protected readonly signup = computed(() => this.config()?.signupEnabled !== false);

  /** The example of the headline: what came back is deducted from the price, as in the app. */
  protected readonly priceCents = 42900;
  protected readonly returns = signal([
    { key: 'cashback', cents: 2145, on: true },
    { key: 'refund', cents: 3000, on: true },
    { key: 'resale', cents: 12000, on: false },
  ]);
  protected readonly netCents = computed(() =>
    this.returns().reduce((net, line) => (line.on ? net - line.cents : net), this.priceCents),
  );

  protected readonly steps = ['buy', 'return', 'money', 'warranty', 'resale'];
  protected readonly features = [
    'subscriptions',
    'payments',
    'analytics',
    'notebooks',
    'wishlists',
    'household',
    'agents',
    'phone',
  ];

  protected toggle(key: string): void {
    this.returns.update((lines) => lines.map((l) => (l.key === key ? { ...l, on: !l.on } : l)));
  }

  /** Not `formatMoney`: "hide amounts" is about the user's own amounts, not this example. */
  protected euros(cents: number): string {
    return new Intl.NumberFormat(this.lang(), { style: 'currency', currency: 'EUR' }).format(cents / 100);
  }
}
