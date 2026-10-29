import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { FormControl, FormsModule, ReactiveFormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { InputText } from 'primeng/inputtext';
import { Paginator, PaginatorState } from 'primeng/paginator';
import { Select } from 'primeng/select';
import { Tag } from 'primeng/tag';
import { debounceTime, distinctUntilChanged } from 'rxjs';

import { HouseholdMember, HouseholdMemberTotal, HouseholdSharedPurchase, HouseholdsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { UserAvatarComponent } from '@shared/components/user-avatar/user-avatar.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';
import { addToDate, toCalendarDate, today } from '@shared/utils/calendar-date';
import { VocabService } from '@shared/vocab/vocab.service';

const PAGE_SIZE = 20;
type Period = 'month' | 'quarter' | 'year' | 'all';

/** Per-member totals over a period and the feed of a household's shared purchases. */
@Component({
  selector: 'app-household-feed',
  imports: [
    FormsModule,
    ReactiveFormsModule,
    RouterLink,
    TranslatePipe,
    InputText,
    Paginator,
    Select,
    Tag,
    ListSkeletonComponent,
    UserAvatarComponent,
    LocalDatePipe,
    MoneyPipe,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './household-feed.component.html',
})
export class HouseholdFeedComponent implements OnInit {
  private readonly api = inject(HouseholdsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly destroyRef = inject(DestroyRef);
  protected readonly vocab = inject(VocabService);

  readonly householdId = input.required<string>();
  readonly members = input<HouseholdMember[]>([]);

  protected readonly pageSize = PAGE_SIZE;
  protected readonly search = new FormControl('', { nonNullable: true });
  protected period: Period = 'month';
  protected ownerId: string | null = null;
  protected readonly periodOptions = computed(() =>
    (['month', 'quarter', 'year', 'all'] as const).map((p) => ({ value: p, label: this.translate.instant(`household.period.${p}`) })),
  );
  protected readonly memberOptions = computed(() =>
    this.members().map((m) => ({ value: m.userId, label: m.userName || m.userEmail })),
  );

  protected readonly totals = signal<HouseholdMemberTotal[]>([]);
  protected readonly items = signal<HouseholdSharedPurchase[]>([]);
  protected readonly total = signal(0);
  protected readonly offset = signal(0);
  protected readonly loading = signal(true);
  protected readonly maxSpend = computed(() => Math.max(1, ...this.totals().map((t) => t.priceCents ?? 0)));

  constructor() {
    // Switching household resets the filters and reloads.
    effect(() => {
      this.householdId();
      untracked(() => {
        this.ownerId = null;
        this.offset.set(0);
        this.reload();
      });
    });
  }

  ngOnInit(): void {
    const sub = this.search.valueChanges.pipe(debounceTime(300), distinctUntilChanged()).subscribe(() => {
      this.offset.set(0);
      this.loadFeed();
    });
    this.destroyRef.onDestroy(() => sub.unsubscribe());
  }

  protected reload(): void {
    this.offset.set(0);
    this.loadSummary();
    this.loadFeed();
  }

  protected onPage(e: PaginatorState): void {
    this.offset.set(e.first ?? 0);
    this.loadFeed();
  }

  protected bar(t: HouseholdMemberTotal): number {
    return Math.round(((t.priceCents ?? 0) / this.maxSpend()) * 100);
  }

  private range(): { from?: string; to?: string } {
    const now = today();
    switch (this.period) {
      case 'month':
        return { from: toCalendarDate(new Date(now.getFullYear(), now.getMonth(), 1)) };
      case 'quarter':
        return { from: toCalendarDate(addToDate(now, { months: -3 })) };
      case 'year':
        return { from: toCalendarDate(addToDate(now, { years: -1 })) };
      default:
        return {};
    }
  }

  private loadSummary(): void {
    const { from, to } = this.range();
    this.api.getHouseholdSummary(this.householdId(), from, to).subscribe({
      next: (s) => this.totals.set(s.members ?? []),
      error: (err: ApiError) => this.error(err),
    });
  }

  private loadFeed(): void {
    const { from, to } = this.range();
    this.loading.set(this.items().length === 0);
    this.api
      .listHouseholdPurchases(
        this.householdId(),
        this.search.value.trim() || undefined,
        this.ownerId ?? undefined,
        from,
        to,
        this.pageSize,
        this.offset(),
      )
      .subscribe({
        next: (page) => {
          this.items.set(page.items ?? []);
          this.total.set(page.total ?? 0);
          this.loading.set(false);
        },
        error: (err: ApiError) => {
          this.loading.set(false);
          this.error(err);
        },
      });
  }

  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: apiErrorMessage(this.translate, err) });
  }
}
