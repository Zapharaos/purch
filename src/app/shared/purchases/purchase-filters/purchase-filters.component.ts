import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, input, model, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslatePipe } from '@ngx-translate/core';
import { Subject } from 'rxjs';
import { debounceTime, distinctUntilChanged } from 'rxjs/operators';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { DatePicker } from 'primeng/datepicker';
import { Drawer } from 'primeng/drawer';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { MultiSelect } from 'primeng/multiselect';
import { Select } from 'primeng/select';

import { DateFormatService } from '@core/i18n/date-format.service';
import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { VocabService } from '@shared/vocab/vocab.service';

import { advancedFilterCount, emptyFilterState, PurchaseFilterState } from './purchase-filter-state';

/**
 * Purchase filters: a toolbar (search, status, cashback status, extra controls
 * projected with `[filtersToolbar]`, Filters button) and the advanced filters
 * drawer. The parent owns the state (`[(state)]`) and reloads on `changed`.
 * `listExtras` adds the list-only filters (notebooks, overdue refund, active
 * warranty, open return).
 */
@Component({
  selector: 'app-purchase-filters',
  imports: [
    FormsModule,
    TranslatePipe,
    ButtonModule,
    Checkbox,
    DatePicker,
    Drawer,
    InputNumber,
    InputText,
    MultiSelect,
    Select,
    NotebookCoverComponent,
    ReferenceLogoComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './purchase-filters.component.html',
})
export class PurchaseFiltersComponent {
  protected readonly refs = inject(ReferenceStore);
  protected readonly notebookStore = inject(NotebookStore);
  protected readonly vocab = inject(VocabService);
  protected readonly dateFormat = inject(DateFormatService);

  readonly state = model.required<PurchaseFilterState>();
  readonly listExtras = input(false);
  /** Any filter changed (search debounced). */
  readonly changed = output<void>();
  /** A date was edited by hand (fires right before `changed`). */
  readonly datesEdited = output<void>();

  protected readonly showDrawer = signal(false);
  protected readonly activeCount = computed(() => advancedFilterCount(this.state()));

  private readonly search$ = new Subject<string>();

  constructor() {
    this.search$
      .pipe(debounceTime(300), distinctUntilChanged(), takeUntilDestroyed(inject(DestroyRef)))
      .subscribe((search) => this.set('search', search));
  }

  protected onSearch(value: string): void {
    this.search$.next(value);
  }

  protected set<K extends keyof PurchaseFilterState>(key: K, value: PurchaseFilterState[K]): void {
    this.state.update((s) => ({ ...s, [key]: value }));
    this.changed.emit();
  }

  protected setDate(key: 'dateFrom' | 'dateTo', value: Date | null): void {
    this.state.update((s) => ({ ...s, [key]: value }));
    this.datesEdited.emit();
    this.changed.emit();
  }

  protected clear(): void {
    this.state.set(emptyFilterState());
    this.changed.emit();
  }
}
