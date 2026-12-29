import { ChangeDetectionStrategy, Component, effect, inject, input, output, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { DatePicker } from 'primeng/datepicker';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { MultiSelect } from 'primeng/multiselect';

import { PurchasesPurchaseResaleInput } from '@core/api';
import { DateFormatService } from '@core/i18n/date-format.service';
import { MoneyPipe } from '@shared/money/money.pipe';
import { fromCalendarDate, toCalendarDate } from '@shared/utils/calendar-date';
import { fromCents, MoneyFormItem, toCents, unitsLeft } from './money-forms';
import { MoneyItemRefComponent } from './money-item-ref.component';

/**
 * Resale form (create AND edit): gross amount − commission − fees, the
 * article(s) sold and, for a single article, how many units. Emits the payload.
 */
@Component({
  selector: 'app-resale-form',
  imports: [FormsModule, TranslatePipe, ButtonModule, DatePicker, InputNumber, InputText, MultiSelect, MoneyItemRefComponent, MoneyPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './resale-form.component.html',
})
export class ResaleFormComponent {
  protected readonly dateFormat = inject(DateFormatService);

  readonly currency = input<string | null | undefined>('');
  readonly items = input<MoneyFormItem[]>([]);
  readonly value = input<PurchasesPurchaseResaleInput | null>(null);
  readonly editing = input(false);

  readonly save = output<PurchasesPurchaseResaleInput>();
  readonly cancel = output<void>();

  protected amount: number | null = null;
  protected commission: number | null = null;
  protected fees: number | null = null;
  protected date: Date | null = null;
  protected buyer = '';
  protected itemIds: string[] = [];
  protected quantity: number | null = null;
  protected note = '';

  constructor() {
    effect(() => {
      const v = this.value();
      untracked(() => {
        this.amount = fromCents(v?.amountCents);
        this.commission = fromCents(v?.commissionCents || null);
        this.fees = fromCents(v?.feesCents || null);
        this.date = fromCalendarDate(v?.soldAt);
        this.buyer = v?.buyer ?? '';
        this.itemIds = [...(v?.itemIds ?? [])];
        this.quantity = v?.quantity ?? null;
        this.note = v?.note ?? '';
      });
    });
  }

  /** The single article sold, when exactly one is picked (quantity applies to it). */
  protected single(): MoneyFormItem | undefined {
    return this.itemIds.length === 1 ? this.items().find((i) => i.value === this.itemIds[0]) : undefined;
  }

  protected net(): number | null {
    if (this.amount == null) {
      return null;
    }
    return Math.round((this.amount - (this.commission ?? 0) - (this.fees ?? 0)) * 100);
  }

  /** Most units this event may cover on the chosen article. */
  protected maxUnits(): number {
    const it = this.single();
    return it ? unitsLeft(it, this.value()) : 1;
  }

  protected valid(): boolean {
    return this.amount != null && this.amount >= 0;
  }

  protected submit(): void {
    if (!this.valid()) {
      return;
    }
    const one = this.single();
    this.save.emit({
      amountCents: toCents(this.amount),
      commissionCents: toCents(this.commission),
      feesCents: toCents(this.fees),
      soldAt: toCalendarDate(this.date),
      buyer: this.buyer.trim() || undefined,
      itemIds: this.itemIds.filter((id) => this.items().some((i) => i.value === id)),
      quantity: one && one.quantity > 1 && this.quantity ? Math.min(this.quantity, this.maxUnits()) : undefined,
      note: this.note.trim() || undefined,
    });
  }
}
