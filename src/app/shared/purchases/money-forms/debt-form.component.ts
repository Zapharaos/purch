import { ChangeDetectionStrategy, Component, effect, inject, input, output, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { DatePicker } from 'primeng/datepicker';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';

import { PaymentsReimbursementInput } from '@core/api';
import { DateFormatService } from '@core/i18n/date-format.service';
import { fromCalendarDate, toCalendarDate } from '@shared/utils/calendar-date';
import { fromCents, MoneyFormItem, toCents } from './money-forms';
import { MoneyItemRefComponent } from './money-item-ref.component';

/**
 * Debt form ("on me doit": money a person owes for the purchase), create AND
 * edit, optionally for one article and a quantity. Emits the payload.
 */
@Component({
  selector: 'app-debt-form',
  imports: [FormsModule, TranslatePipe, ButtonModule, DatePicker, InputNumber, InputText, Select, MoneyItemRefComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './debt-form.component.html',
})
export class DebtFormComponent {
  protected readonly dateFormat = inject(DateFormatService);

  readonly currency = input<string | null | undefined>('');
  readonly items = input<MoneyFormItem[]>([]);
  readonly value = input<PaymentsReimbursementInput | null>(null);
  readonly editing = input(false);

  readonly save = output<PaymentsReimbursementInput>();
  readonly cancel = output<void>();

  protected debtor = '';
  protected amount: number | null = null;
  protected expected: Date | null = null;
  protected received: Date | null = null;
  protected itemId: string | null = null;
  protected quantity: number | null = null;
  protected note = '';

  constructor() {
    effect(() => {
      const v = this.value();
      untracked(() => {
        this.debtor = v?.debtor ?? '';
        this.amount = fromCents(v?.amountCents);
        this.expected = fromCalendarDate(v?.expectedAt);
        this.received = fromCalendarDate(v?.receivedAt);
        this.itemId = v?.itemId ?? null;
        this.quantity = v?.quantity ?? null;
        this.note = v?.note ?? '';
      });
    });
  }

  protected selected(): MoneyFormItem | undefined {
    return this.items().find((i) => i.value === this.itemId);
  }

  protected valid(): boolean {
    return this.amount != null && this.amount > 0 && !!this.debtor.trim();
  }

  protected submit(): void {
    if (!this.valid()) {
      return;
    }
    const it = this.selected();
    this.save.emit({
      debtor: this.debtor.trim(),
      amountCents: toCents(this.amount),
      expectedAt: toCalendarDate(this.expected),
      receivedAt: toCalendarDate(this.received),
      itemId: it?.value,
      quantity: it && it.quantity > 1 && this.quantity ? Math.min(this.quantity, it.quantity) : undefined,
      note: this.note.trim() || undefined,
    });
  }
}
