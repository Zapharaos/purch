import { computed, inject, Injectable, signal } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import {
  ADJUSTMENT_TYPES,
  CASHBACK_STATUS_SEVERITY,
  CASHBACK_STATUSES,
  INTERVAL_UNITS,
  PURCHASE_STATUS_SEVERITY,
  PURCHASE_STATUSES,
  TagSeverity,
} from './vocab';

export interface VocabOption {
  label: string;
  value: string;
}

/**
 * Builds translated `{ label, value }` option arrays for the controlled
 * vocabularies. Options rebuild reactively when the UI language changes so
 * PrimeNG selects stay localized. Mirrors flav-ui's `VocabService`.
 */
@Injectable({ providedIn: 'root' })
export class VocabService {
  private readonly translate = inject(TranslateService);
  private readonly lang = signal(this.translate.currentLang ?? this.translate.getDefaultLang());

  constructor() {
    this.translate.onLangChange.subscribe((e) => this.lang.set(e.lang));
  }

  private options(prefix: string, values: readonly string[]): VocabOption[] {
    this.lang(); // establish reactive dependency on the active language
    return values.map((value) => ({ label: this.translate.instant(prefix + value), value }));
  }

  readonly statusOptions = computed(() => this.options('vocab.status.', PURCHASE_STATUSES));
  readonly cashbackStatusOptions = computed(() =>
    this.options('vocab.cashbackStatus.', CASHBACK_STATUSES),
  );
  readonly adjustmentTypeOptions = computed(() =>
    this.options('vocab.adjustmentType.', ADJUSTMENT_TYPES),
  );
  readonly intervalUnitOptions = computed(() => this.options('vocab.intervalUnit.', INTERVAL_UNITS));

  /** Resolve a single label, e.g. label('vocab.status.', 'paid'). */
  label(prefix: string, value: string | undefined | null): string {
    if (!value) {
      return '';
    }
    return this.translate.instant(prefix + value);
  }

  statusSeverity(value: string | undefined | null): TagSeverity {
    return (value && PURCHASE_STATUS_SEVERITY[value]) || 'secondary';
  }

  cashbackStatusSeverity(value: string | undefined | null): TagSeverity {
    return (value && CASHBACK_STATUS_SEVERITY[value]) || 'secondary';
  }
}
