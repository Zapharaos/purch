import { ChangeDetectionStrategy, Component, effect, inject, input, output, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { DatePicker } from 'primeng/datepicker';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';

import { PurchasesPurchaseRefundInput } from '@core/api';
import { DateFormatService } from '@core/i18n/date-format.service';
import { fromCalendarDate, toCalendarDate } from '@shared/utils/calendar-date';
import { fromCents, MoneyFormItem, toCents, unitsLeft } from './money-forms';
import { MoneyItemRefComponent } from './money-item-ref.component';

/**
 * Refund form (create AND edit), attached to one article of the purchase (or
 * the whole order) with an optional quantity — like resales. Emits the payload.
 */
@Component({
  selector: 'app-refund-form',
  imports: [FormsModule, TranslatePipe, ButtonModule, DatePicker, InputNumber, InputText, Select, MoneyItemRefComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './refund-form.component.html',
})
export class RefundFormComponent {
  protected readonly dateFormat = inject(DateFormatService);

  readonly currency = input<string | null | undefined>('');
  readonly items = input<MoneyFormItem[]>([]);
  readonly value = input<PurchasesPurchaseRefundInput | null>(null);
  readonly editing = input(false);

  readonly save = output<PurchasesPurchaseRefundInput>();
  readonly cancel = output<void>();

  protected amount: number | null = null;
  protected date: Date | null = null;
  protected itemId: string | null = null;
  protected quantity: number | null = null;
  protected note = '';

  constructor() {
    effect(() => {
      const v = this.value();
      untracked(() => {
        this.amount = fromCents(v?.amountCents);
        this.date = fromCalendarDate(v?.refundedAt);
        this.itemId = v?.itemId ?? null;
        this.quantity = v?.quantity ?? null;
        this.note = v?.note ?? '';
      });
    });
  }

  protected selected(): MoneyFormItem | undefined {
    return this.items().find((i) => i.value === this.itemId);
  }

  /** Most units this event may cover on the chosen article. */
  protected maxUnits(): number {
    const it = this.selected();
    return it ? unitsLeft(it, this.value()) : 1;
  }

  protected valid(): boolean {
    return this.amount != null && this.amount > 0;
  }

  protected submit(): void {
    if (!this.valid()) {
      return;
    }
    const it = this.selected();
    this.save.emit({
      amountCents: toCents(this.amount),
      refundedAt: toCalendarDate(this.date),
      itemId: it?.value,
      quantity: it && it.quantity > 1 && this.quantity ? Math.min(this.quantity, this.maxUnits()) : undefined,
      note: this.note.trim() || undefined,
    });
  }
}
