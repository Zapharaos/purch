import { ChangeDetectionStrategy, Component, computed, effect, inject, input, output, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { DatePicker } from 'primeng/datepicker';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';

import { PaymentsPaymentInput } from '@core/api';
import { DateFormatService } from '@core/i18n/date-format.service';
import { AccountLogoComponent } from '@shared/components/account-logo/account-logo.component';
import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { MoneyPipe } from '@shared/money/money.pipe';
import { accountLabel, defaultChannel, PAYMENT_CHANNELS, PaymentAccountStore } from '@shared/payments/payment-account-store.service';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { fromCalendarDate, toCalendarDate } from '@shared/utils/calendar-date';
import { fromCents, toCents } from './money-forms';

/**
 * Payment form (single debit or plan of instalments), used to create AND edit a
 * payment everywhere: purchase detail, purchase create / edit form. It only
 * emits the payload; the host saves it (API call, or staged until the purchase
 * is saved). Editing a plan edits the whole plan.
 */
@Component({
  selector: 'app-payment-form',
  imports: [FormsModule, TranslatePipe, ButtonModule, DatePicker, InputNumber, InputText, Select, AccountLogoComponent, ReferenceLogoComponent, MoneyPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './payment-form.component.html',
})
export class PaymentFormComponent {
  protected readonly dateFormat = inject(DateFormatService);
  private readonly translate = inject(TranslateService);
  private readonly accountStore = inject(PaymentAccountStore);
  private readonly refs = inject(ReferenceStore);

  readonly currency = input<string | null | undefined>('');
  readonly baseCurrency = input<string | null | undefined>('');
  /** Purchase in another currency than the base one: asks the real debited amount. */
  readonly foreign = input(false);
  /** Base per unit of purchase currency, for the "≈" placeholder of the debited amount. */
  readonly fxRate = input<number | null | undefined>(null);
  /** Initial values (edit) or pre-fill (create). */
  readonly value = input<PaymentsPaymentInput | null>(null);
  /** Edit mode: the submit button reads "Save". */
  readonly editing = input(false);

  readonly save = output<PaymentsPaymentInput>();
  readonly cancel = output<void>();

  protected amount: number | null = null;
  protected date: Date | null = null;
  protected account: string | null = null;
  protected method: string | null = null;
  protected channel: string | null = null;
  protected installments = 1;
  protected interval = 0;
  protected note = '';
  protected base: number | null = null;
  private paid: boolean | undefined;

  protected readonly accountOptions = computed(() => {
    const all = this.accountStore.accounts();
    const current = this.value()?.accountId;
    return all
      .filter((a) => !a.archived || a.id === current)
      .map((a) => ({ label: accountLabel(a, all), value: a.id, account: a }))
      .sort((x, y) => x.label.localeCompare(y.label));
  });
  protected readonly methodOptions = computed(() =>
    this.refs.paymentMethods().map((m) => ({ label: m.name ?? '', value: m.id, ref: m })),
  );
  protected readonly channelOptions = computed(() =>
    PAYMENT_CHANNELS.map((c) => ({ label: this.translate.instant('payments.channel.' + c), value: c })),
  );
  protected readonly intervalOptions = computed(() =>
    [0, 14, 30].map((d) => ({ label: this.translate.instant('purchases.payments.interval.' + d), value: d })),
  );

  constructor() {
    this.accountStore.load();
    this.refs.load();
    effect(() => {
      const v = this.value();
      untracked(() => this.reset(v));
    });
  }

  private reset(v: PaymentsPaymentInput | null): void {
    this.amount = fromCents(v?.amountCents);
    this.date = fromCalendarDate(v?.dueDate);
    this.account = v?.accountId ?? null;
    this.method = v?.methodId ?? null;
    this.channel = v?.channel || null;
    this.installments = v?.installments && v.installments > 1 ? v.installments : 1;
    this.interval = v?.intervalDays ?? 0;
    this.note = v?.note ?? '';
    this.base = fromCents(v?.baseAmountCents);
    this.paid = v?.paid;
  }

  /** Picking an account pre-selects its usual channel (card, direct debit, wallet…). */
  protected onAccountChange(id: string | null): void {
    const acc = this.accountStore.accounts().find((a) => a.id === id);
    this.channel = defaultChannel(acc?.kind) || null;
  }

  protected estimate(): number | null {
    const rate = this.fxRate();
    return this.amount != null && rate ? Math.round(this.amount * 100 * rate) : null;
  }

  protected installmentPreview(): number | null {
    if (this.amount == null || this.installments < 2) {
      return null;
    }
    return Math.floor(Math.round(this.amount * 100) / this.installments);
  }

  protected valid(): boolean {
    return this.amount != null && this.amount > 0;
  }

  protected submit(): void {
    if (!this.valid()) {
      return;
    }
    const plan = this.installments > 1;
    this.save.emit({
      amountCents: toCents(this.amount),
      dueDate: toCalendarDate(this.date),
      accountId: this.account ?? undefined,
      methodId: this.method ?? undefined,
      channel: this.channel ?? undefined,
      installments: plan ? this.installments : undefined,
      intervalDays: plan ? this.interval : undefined,
      note: this.note.trim() || undefined,
      baseAmountCents: !plan && this.foreign() && this.base != null ? toCents(this.base) : undefined,
      paid: this.paid,
    });
  }
}
