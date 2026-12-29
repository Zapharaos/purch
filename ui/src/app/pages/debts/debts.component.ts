import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { InputTextModule } from 'primeng/inputtext';

import { PaymentsReimbursement, PaymentsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { MoneyPipe } from '@shared/money/money.pipe';
import { daysUntil, toCalendarDate, today } from '@shared/utils/calendar-date';

interface CurrencyTotal {
  currency: string;
  cents: number;
}

interface DebtorGroup {
  debtor: string;
  rows: PaymentsReimbursement[];
  totals: CurrencyTotal[];
  overdue: number;
  /** Days since the oldest open debt was recorded. */
  oldestDays: number;
}

/** Sum amounts per currency, largest first. */
function totalsOf(rows: PaymentsReimbursement[]): CurrencyTotal[] {
  const m = new Map<string, number>();
  for (const r of rows) {
    const c = r.purchaseCurrency || 'EUR';
    m.set(c, (m.get(c) ?? 0) + (r.amountCents ?? 0));
  }
  return [...m].map(([currency, cents]) => ({ currency, cents })).sort((a, b) => b.cents - a.cents);
}

/**
 * Who owes the user what: every reimbursement not yet received, grouped by
 * person, with overdue ones highlighted and a one-click "received".
 */
@Component({
  selector: 'app-debts',
  imports: [FormsModule, RouterLink, TranslatePipe, ButtonModule, Checkbox, InputTextModule, MoneyPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './debts.component.html',
})
export class DebtsComponent {
  private readonly api = inject(PaymentsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirm = inject(ConfirmationService);

  protected readonly loading = signal(true);
  protected readonly rows = signal<PaymentsReimbursement[]>([]);
  protected readonly search = signal('');
  protected readonly overdueOnly = signal(false);
  protected readonly busy = signal<Set<string>>(new Set());

  protected readonly visible = computed(() => {
    const q = this.search().trim().toLowerCase();
    return this.rows().filter(
      (r) =>
        (!this.overdueOnly() || this.isOverdue(r)) &&
        (!q || (r.debtor ?? '').toLowerCase().includes(q) || (r.purchaseLabel ?? '').toLowerCase().includes(q)),
    );
  });

  protected readonly groups = computed<DebtorGroup[]>(() => {
    const m = new Map<string, PaymentsReimbursement[]>();
    for (const r of this.visible()) {
      const key = (r.debtor ?? '').trim();
      const k = [...m.keys()].find((x) => x.toLowerCase() === key.toLowerCase()) ?? key;
      m.set(k, [...(m.get(k) ?? []), r]);
    }
    return [...m]
      .map(([debtor, rows]) => ({
        debtor,
        rows,
        totals: totalsOf(rows),
        overdue: rows.filter((r) => this.isOverdue(r)).length,
        oldestDays: Math.max(0, ...rows.map((r) => -(daysUntil(r.createdAt?.slice(0, 10)) ?? 0))),
      }))
      .sort((a, b) => (b.totals[0]?.cents ?? 0) - (a.totals[0]?.cents ?? 0));
  });

  protected readonly totals = computed(() => totalsOf(this.rows()));
  protected readonly overdueTotals = computed(() => totalsOf(this.rows().filter((r) => this.isOverdue(r))));
  protected readonly debtorCount = computed(() => new Set(this.rows().map((r) => (r.debtor ?? '').toLowerCase())).size);

  constructor() {
    // Deep-link from the global search: /app/debts?q=<debtor>.
    inject(ActivatedRoute)
      .queryParamMap.pipe(takeUntilDestroyed())
      .subscribe((p) => {
        const q = p.get('q');
        if (q !== null) {
          this.search.set(q);
        }
      });
    this.load();
  }

  protected isOverdue(r: PaymentsReimbursement): boolean {
    const d = daysUntil(r.expectedAt);
    return d != null && d < 0;
  }

  protected daysLate(r: PaymentsReimbursement): number {
    return -(daysUntil(r.expectedAt) ?? 0);
  }

  protected receive(r: PaymentsReimbursement): void {
    this.markReceived([r]);
  }

  protected receiveAll(g: DebtorGroup): void {
    this.confirm.confirm({
      header: this.translate.instant('debts.receiveAllTitle'),
      message: this.translate.instant('debts.receiveAllConfirm', { debtor: g.debtor, count: g.rows.length }),
      accept: () => this.markReceived(g.rows),
    });
  }

  private markReceived(list: PaymentsReimbursement[]): void {
    const ids = list.map((r) => r.id ?? '');
    this.busy.update((s) => new Set([...s, ...ids]));
    const receivedAt = toCalendarDate(today());
    let left = list.length;
    let failed = false;
    for (const r of list) {
      this.api.patchPurchaseReimbursement(r.purchaseId ?? '', r.id ?? '', { received: true, receivedAt }).subscribe({
        next: () => this.rows.update((rows) => rows.filter((x) => x.id !== r.id)),
        error: (err: ApiError) => {
          if (!failed) {
            failed = true;
            this.error(err);
          }
          this.done(r.id, --left === 0);
        },
        complete: () => this.done(r.id, --left === 0 && !failed),
      });
    }
  }

  private done(id: string | undefined, toast: boolean): void {
    this.busy.update((s) => {
      const n = new Set(s);
      n.delete(id ?? '');
      return n;
    });
    if (toast) {
      this.messages.add({
        severity: 'success',
        summary: this.translate.instant('toast.success'),
        detail: this.translate.instant('debts.received'),
      });
    }
  }

  private load(): void {
    this.api.listPendingReimbursements().subscribe({
      next: (rows) => {
        this.rows.set(rows ?? []);
        this.loading.set(false);
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.error(err);
      },
    });
  }

  private error(err: ApiError): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: apiErrorMessage(this.translate, err),
    });
  }
}
