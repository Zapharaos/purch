import { ChangeDetectionStrategy, Component, inject, OnInit, output, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';

import { PurchasesSubscriptionSuggestion, SubscriptionsService } from '@core/api';
import { ApiError } from '@core/auth';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { unitToCents } from '@shared/money/money';
import { MoneyPipe } from '@shared/money/money.pipe';
import { VocabService } from '@shared/vocab/vocab.service';

import { intervalKey, SubscriptionActionsService } from './subscription-actions.service';

@Component({
  selector: 'app-subscription-suggestions',
  imports: [ReactiveFormsModule, TranslatePipe, LocalDatePipe, MoneyPipe, ButtonModule, Dialog, InputNumber, InputText, Select],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subscription-suggestions.component.html',
})
export class SubscriptionSuggestionsComponent implements OnInit {
  private readonly api = inject(SubscriptionsService);
  private readonly router = inject(Router);
  private readonly actions = inject(SubscriptionActionsService);
  protected readonly vocab = inject(VocabService);

  readonly converted = output<void>();

  protected readonly suggestions = signal<PurchasesSubscriptionSuggestion[]>([]);
  protected readonly loading = signal(true);
  protected readonly target = signal<PurchasesSubscriptionSuggestion | null>(null);
  protected readonly saving = signal(false);
  protected readonly intervalKey = intervalKey;

  protected readonly form = new FormGroup({
    label: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    planLabel: new FormControl('', { nonNullable: true }),
    amountCents: new FormControl<number | null>(null, { validators: [Validators.required] }),
    currency: new FormControl('EUR', { nonNullable: true }),
    intervalCount: new FormControl(1, { nonNullable: true }),
    intervalUnit: new FormControl('month', { nonNullable: true }),
    sharePercent: new FormControl(100, { nonNullable: true }),
  });

  ngOnInit(): void {
    this.load();
  }

  private load(): void {
    this.loading.set(true);
    this.api.listSubscriptionSuggestions().subscribe({
      next: (s) => {
        this.suggestions.set(s ?? []);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
  }

  protected openConvert(s: PurchasesSubscriptionSuggestion): void {
    this.form.reset({
      label: s.label ?? '',
      planLabel: '',
      amountCents: s.avgAmountCents != null ? s.avgAmountCents / 100 : null,
      currency: s.currency ?? 'EUR',
      intervalCount: s.intervalCount ?? 1,
      intervalUnit: s.intervalUnit ?? 'month',
      sharePercent: 100,
    });
    this.target.set(s);
  }

  protected convert(): void {
    const s = this.target();
    if (!s || this.form.invalid || this.saving()) {
      return;
    }
    const v = this.form.getRawValue();
    this.saving.set(true);
    this.api
      .convertSubscriptionSuggestion({
        purchaseIds: s.purchaseIds ?? [],
        label: v.label.trim(),
        planLabel: v.planLabel.trim() || undefined,
        amountCents: unitToCents(v.amountCents),
        currency: v.currency,
        intervalCount: v.intervalCount,
        intervalUnit: v.intervalUnit,
        sharePercent: v.sharePercent,
        brandId: s.brandId || undefined,
        startAt: s.firstDate,
      })
      .subscribe({
        next: (sub) => {
          this.saving.set(false);
          this.target.set(null);
          this.actions.ok('subscriptions.suggestions.converted');
          this.converted.emit();
          if (sub.id) {
            void this.router.navigate(['/app/subscriptions', sub.id]);
          } else {
            this.load();
          }
        },
        error: (err: ApiError) => {
          this.saving.set(false);
          this.actions.error(err);
        },
      });
  }
}
