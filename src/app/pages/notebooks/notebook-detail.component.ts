import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, input, OnInit, signal, WritableSignal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { DatePicker } from 'primeng/datepicker';
import { Drawer } from 'primeng/drawer';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { MultiSelect } from 'primeng/multiselect';
import { Popover } from 'primeng/popover';
import { Select } from 'primeng/select';
import { ToggleSwitch } from 'primeng/toggleswitch';
import { Observable, of, switchMap } from 'rxjs';

import {
  NotebooksAmounts,
  NotebooksDetail,
  NotebooksEntryDetail,
  NotebooksEntryPatch,
  NotebooksSectionDetail,
  NotebooksService,
} from '@core/api';
import { ApiError } from '@core/auth';
import { DateFormatService } from '@core/i18n/date-format.service';
import { apiErrorMessage } from '@core/i18n/error-message';
import { AttachmentImageComponent } from '@shared/components/attachment-image/attachment-image.component';
import { FormDetailSkeletonComponent } from '@shared/components/form-detail-skeleton/form-detail-skeleton.component';
import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { PurchaseLogoComponent } from '@shared/components/purchase-logo/purchase-logo.component';
import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { FxMoneyComponent } from '@shared/money/fx-money.component';
import { MoneyPipe } from '@shared/money/money.pipe';
import { AmountPrivacyService, MONEY_MASK, provideMoneyMask } from '@shared/money/amount-privacy.service';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
import {
  budgetPercent,
  ENTRY_STATUSES,
  ENTRY_STATUS_TONE,
  EntryStatus,
  headlineAmounts,
  NOTEBOOK_DEFAULT_COLOR,
  excludedFromTotals,
  sumAmounts,
} from '@shared/notebooks/notebook-totals';
import { ReferenceStore } from '@shared/references/reference-store.service';

import { NotebookFileDialogComponent } from './notebook-file-dialog.component';
import { NotebookFormDialogComponent } from './notebook-form-dialog.component';

/**
 * One line of the notebook: an article. A whole purchase is flattened into its
 * items; an item entry, a purchase without items and a subscription are one line.
 * Both views (table, gallery) show the same lines and information.
 *
 * The flat fields (sectionKey, day, price…) are what the table sorts and filters on;
 * amounts are in the display currency (base projection when there is one), in units.
 */
export interface NotebookLine {
  key: string;
  entry: NotebooksEntryDetail;
  /** Set when the line is one article of a whole-purchase entry. */
  itemId?: string;
  label: string;
  /** Purchase the article comes from, when it differs from the label. */
  purchaseLabel?: string;
  imageId?: string;
  quantity: number;
  /** Units still held (quantity − refunded − resold units), when known. */
  remaining?: number;
  /** Net cost per unit still held, in the entry's currency (cents). */
  unitNetCents?: number;
  status: EntryStatus;
  /** Section id, '' for none (or a section that no longer exists). */
  sectionKey: string;
  date: string;
  day: Date | null;
  amounts?: NotebooksAmounts;
  baseAmounts?: NotebooksAmounts;
  price: number;
  cashback: number;
  refunded: number;
  resale: number;
  net: number;
  /** Shape fed to `sumAmounts` (status + amounts of the line). */
  sum: NotebooksEntryDetail;
}

/** A block of the grouped views: a section (or "no section") with its lines. */
interface LineGroup {
  key: string;
  section: NotebooksSectionDetail | null;
  lines: NotebookLine[];
  subtotal: NotebooksAmounts | null;
}

type EntryFilter = 'all' | 'current' | 'history';
type ViewMode = 'table' | 'gallery';
type SortKey = 'day' | 'label' | 'sectionKey' | 'status' | 'price' | 'cashback' | 'refunded' | 'resale' | 'net';

const VIEW_KEY = 'purch.notebook.view';
const SECTIONS_KEY = 'purch.notebook.sections';
const SORT_KEY = 'purch.notebook.sort';
const SORT_KEYS: SortKey[] = ['day', 'label', 'sectionKey', 'status', 'price', 'cashback', 'refunded', 'resale', 'net'];
/** Money columns hidden when no line of the notebook uses them. */
const OPTIONAL_COLUMNS: SortKey[] = ['cashback', 'refunded', 'resale'];

/** Filters of the "Filtres" panel and toolbar (same model as the purchases list). */
interface LineFilters {
  sections: string[];
  statuses: EntryStatus[];
  brandId: string | null;
  platformId: string | null;
  dateFrom: Date | null;
  dateTo: Date | null;
  minPrice: number | null;
  maxPrice: number | null;
  withCashback: boolean;
  refunded: boolean;
  resold: boolean;
}

function emptyFilters(): LineFilters {
  return {
    sections: [],
    statuses: [],
    brandId: null,
    platformId: null,
    dateFrom: null,
    dateTo: null,
    minPrice: null,
    maxPrice: null,
    withCashback: false,
    refunded: false,
    resold: false,
  };
}

/** `/app/notebooks/:id`: a notebook's articles as a table or a gallery, optionally by section. */
@Component({
  selector: 'app-notebook-detail',
  imports: [
    AttachmentImageComponent,
    NgTemplateOutlet,
    ReferenceLogoComponent,
    NotebookCoverComponent,
    FormDetailSkeletonComponent,
    FormsModule,
    FxMoneyComponent,
    LocalDatePipe,
    MoneyPipe,
    NotebookFileDialogComponent,
    NotebookFormDialogComponent,
    PurchaseLogoComponent,
    RouterLink,
    TranslatePipe,
    ButtonModule,
    Checkbox,
    DatePicker,
    Drawer,
    InputNumber,
    InputText,
    MultiSelect,
    Popover,
    Select,
    ToggleSwitch,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notebook-detail.component.html',
  // Hides every amount on the page (and its child components) when this notebook's amounts are hidden.
  providers: [provideMoneyMask()],
})
export class NotebookDetailComponent implements OnInit {
  private readonly api = inject(NotebooksService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);
  protected readonly dateFormat = inject(DateFormatService);
  private readonly store = inject(NotebookStore);
  protected readonly refs = inject(ReferenceStore);

  readonly id = input.required<string>();

  protected readonly privacy = inject(AmountPrivacyService);
  private readonly moneyMask = inject(MONEY_MASK, { self: true }) as WritableSignal<boolean>;
  /** This notebook's amounts are hidden (per-notebook switch). */
  protected readonly amountsHidden = computed(() => this.privacy.isNotebookHidden(this.id()));
  private readonly syncMask = effect(() => this.moneyMask.set(this.amountsHidden()));

  protected readonly notebook = signal<NotebooksDetail | null>(null);
  protected readonly loading = signal(true);
  protected readonly showEdit = signal(false);
  protected readonly showFile = signal(false);
  protected readonly filter = signal<EntryFilter>('all');
  /** Free-text search over labels, purchase, brand, platform, note and buyers. */
  protected readonly search = signal('');
  /** Section / status (toolbar) and the advanced filters (drawer). */
  protected readonly filters = signal<LineFilters>(emptyFilters());
  protected readonly showFilters = signal(false);
  protected readonly view = signal<ViewMode>(read(VIEW_KEY) === 'gallery' ? 'gallery' : 'table');
  protected readonly showSections = signal(read(SECTIONS_KEY) !== '0');
  protected readonly sort = signal<{ key: SortKey; dir: 1 | -1 }>(readSort());
  /** Section currently renamed inline. */
  protected readonly editingSection = signal<string | null>(null);
  protected editingName = '';
  protected newSection = '';
  /** Collapsed section keys ('' = no section), remembered per notebook. */
  protected readonly collapsed = signal<ReadonlySet<string>>(new Set());
  /** Line whose status / section popover is open. */
  protected readonly editLine = signal<NotebookLine | null>(null);

  protected readonly defaultColor = NOTEBOOK_DEFAULT_COLOR;
  protected readonly statusTone = ENTRY_STATUS_TONE;
  protected readonly statuses = ENTRY_STATUSES;

  /** Headline amounts over every part (what the project cost). */
  protected readonly totals = computed(() => headlineAmounts(this.notebook()?.totals));
  /** Headline amounts over the parts still in use (the current build). */
  protected readonly current = computed(() => headlineAmounts(this.notebook()?.current));
  protected readonly budgetPct = computed(() => {
    const n = this.notebook();
    return budgetPercent(n?.budgetCents, n?.budgetSpentCents);
  });

  protected readonly sections = computed(() => this.notebook()?.sections ?? []);
  protected readonly sectionById = computed(() => new Map(this.sections().map((s) => [s.id ?? '', s])));

  /** Every article of the notebook. */
  protected readonly lines = computed<NotebookLine[]>(() => {
    const known = this.sectionById();
    return (this.notebook()?.entries ?? []).flatMap((e) => toLines(e, known));
  });

  protected readonly counts = computed(() => {
    const lines = this.lines();
    const current = lines.filter((l) => l.status === 'in_use').length;
    return { all: lines.length, current, history: lines.length - current };
  });

  /** Lines matching the quick filter, the search and the column filters, sorted. */
  protected readonly visible = computed(() => {
    const q = this.search().trim().toLocaleLowerCase();
    const f = this.filter();
    const x = this.filters();
    const from = x.dateFrom ? isoDay(x.dateFrom) : null;
    const to = x.dateTo ? isoDay(x.dateTo) : null;
    const out = this.lines().filter((l) => {
      if (f === 'current' && l.status !== 'in_use') return false;
      if (f === 'history' && l.status === 'in_use') return false;
      if (q && !this.searchText(l).includes(q)) return false;
      if (x.sections.length && !x.sections.includes(l.sectionKey)) return false;
      if (x.statuses.length && !x.statuses.includes(l.status)) return false;
      if (x.brandId && l.entry.brandId !== x.brandId) return false;
      if (x.platformId && l.entry.platformId !== x.platformId) return false;
      if (from && l.date.slice(0, 10) < from) return false;
      if (to && l.date.slice(0, 10) > to) return false;
      if (x.minPrice != null && l.price < x.minPrice) return false;
      if (x.maxPrice != null && l.price > x.maxPrice) return false;
      if (x.withCashback && !l.cashback) return false;
      if (x.refunded && !l.refunded) return false;
      if (x.resold && !l.resale) return false;
      return true;
    });
    return out.sort((a, b) => this.compare(a, b));
  });

  protected readonly visibleTotal = computed(() => sumAmounts(this.visible().map((l) => l.sum)));
  /** KPI cards follow what the table / gallery shows once a filter is set. */
  protected readonly kpi = computed(() => (this.filtered() ? this.visibleTotal() : this.totals()));
  protected readonly kpiCurrentLines = computed(() =>
    (this.filtered() ? this.visible() : this.lines()).filter((l) => l.status === 'in_use'),
  );
  protected readonly kpiCurrent = computed(() =>
    this.filtered() ? sumAmounts(this.kpiCurrentLines().map((l) => l.sum)) : this.current(),
  );
  /**
   * Net cost the current build is a share of: only the lines that count as costs,
   * so a cashback kept on a returned item (a gain) does not push the share past 100 %.
   */
  protected readonly kpiShareBase = computed(
    () => sumAmounts((this.filtered() ? this.visible() : this.lines()).filter((l) => !excludedFromTotals(l.sum)).map((l) => l.sum))?.netCostCents,
  );
  /** Resold lines among those the KPIs cover. */
  protected readonly kpiResoldCount = computed(() => (this.filtered() ? this.visible() : this.lines()).filter((l) => l.resale > 0).length);
  protected pct(part: number | null | undefined, whole: number | null | undefined): string {
    // A share of a non-positive total (gains outweigh costs) means nothing.
    return whole && whole > 0 ? `${Math.round(((part ?? 0) / whole) * 100)} %` : '—';
  }
  /** Saved vs retail, only over lines bought below their public price. */
  protected readonly kpiSavingsCents = computed(() =>
    (this.filtered() ? this.visible() : this.lines()).reduce((acc, l) => {
      if (excludedFromTotals(l.sum)) {
        return acc; // returned / refunded: no item left to have saved on
      }
      const a = l.baseAmounts ?? l.amounts;
      const d = (a?.retailCents ?? 0) - (a?.priceCents ?? 0);
      return acc + (a?.retailCents && d > 0 ? d : 0);
    }, 0),
  );
  /** Advanced filters set in the drawer (badge of the "Filtres" button). */
  protected readonly advancedCount = computed(() => {
    const x = this.filters();
    return x.sections.length + x.statuses.length + [x.brandId, x.platformId, x.dateFrom, x.dateTo, x.minPrice, x.maxPrice].filter((v) => v != null).length +
      [x.withCashback, x.refunded, x.resold].filter(Boolean).length;
  });
  protected readonly filtered = computed(() => {
    const x = this.filters();
    return this.filter() !== 'all' || !!this.search().trim() || !!x.sections.length || !!x.statuses.length || this.advancedCount() > 0;
  });

  /** Grouped views: one block per section (in the notebook order), then "no section". */
  protected readonly groups = computed<LineGroup[]>(() => {
    const lines = this.visible();
    const groups: LineGroup[] = this.sections().map((s) => {
      const list = lines.filter((l) => l.sectionKey === s.id);
      return { key: s.id ?? '', section: s, lines: list, subtotal: sumAmounts(list.map((l) => l.sum)) };
    });
    const loose = lines.filter((l) => !l.sectionKey);
    groups.push({ key: '', section: null, lines: loose, subtotal: sumAmounts(loose.map((l) => l.sum)) });
    return groups.filter((g) => g.lines.length);
  });
  /** The table renders groups: the sections when shown, else one headerless block. */
  protected readonly tableGroups = computed<LineGroup[]>(() =>
    this.showSections() ? this.groups() : [{ key: 'all', section: null, lines: this.visible(), subtotal: null }],
  );
  protected readonly groupByKey = computed(() => new Map(this.groups().map((g) => [g.key, g])));
  /** Sections with no visible line (still shown in the grouped table, below the rows). */
  protected readonly emptySections = computed(() =>
    this.filtered() ? [] : this.sections().filter((s) => !this.groupByKey().has(s.id ?? '')),
  );

  /** Columns of the table (the section column only when not grouped, unused money columns hidden). */
  protected readonly columns = computed(() => {
    const cols: { key: SortKey; label: string; right?: boolean }[] = [
      { key: 'label', label: 'notebooks.table.article' },
      { key: 'sectionKey', label: 'notebooks.section' },
      { key: 'day', label: 'notebooks.table.date' },
      { key: 'status', label: 'notebooks.table.status' },
      { key: 'price', label: 'notebooks.table.paid', right: true },
      { key: 'cashback', label: 'notebooks.table.cashback', right: true },
      { key: 'refunded', label: 'notebooks.table.refunded', right: true },
      { key: 'resale', label: 'notebooks.table.resale', right: true },
      { key: 'net', label: 'notebooks.table.net', right: true },
    ];
    const lines = this.lines();
    return cols.filter((c) => {
      if (c.key === 'sectionKey') return !this.showSections();
      return !OPTIONAL_COLUMNS.includes(c.key) || lines.some((l) => !!l[c.key as 'cashback']);
    });
  });
  protected hasColumn(key: SortKey): boolean {
    return this.columns().some((c) => c.key === key);
  }
  /** Leading columns before the money ones (for the footer label). */
  protected readonly leadColumns = computed(() => this.columns().filter((c) => !c.right).length);

  protected readonly sectionOptions = computed(() => [
    ...this.sections().map((s) => ({ id: s.id ?? '', name: s.name ?? '', section: s as NotebooksSectionDetail | null })),
    { id: '', name: this.translate.instant('notebooks.noSection'), section: null as NotebooksSectionDetail | null },
  ]);
  protected readonly statusOptions = computed(() =>
    ENTRY_STATUSES.map((s) => ({ value: s, label: this.translate.instant(`notebooks.status.${s}`) })),
  );
  protected readonly sortOptions = computed(() =>
    SORT_KEYS.map((k) => ({ value: k, label: this.translate.instant(`notebooks.sort.${k}`) })),
  );

  ngOnInit(): void {
    this.restoreCollapsed();
    this.refs.load();
    this.reload();
  }

  private reload(): void {
    this.loading.set(true);
    this.api.getNotebook(this.id()).subscribe({
      next: (d) => {
        this.notebook.set(d);
        this.loading.set(false);
      },
      error: () => {
        this.notebook.set(null);
        this.loading.set(false);
      },
    });
  }

  /** Applies a mutation that answers with the fresh notebook detail. */
  private apply(call: Observable<NotebooksDetail>, toastKey?: string): void {
    call.subscribe({
      next: (d) => {
        this.notebook.set(d);
        this.store.refresh();
        if (toastKey) {
          this.toast(toastKey);
        }
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected setView(v: ViewMode): void {
    this.view.set(v);
    store(VIEW_KEY, v);
  }
  protected setShowSections(on: boolean): void {
    this.showSections.set(on);
    store(SECTIONS_KEY, on ? '1' : '0');
  }

  protected onSaved(d: NotebooksDetail): void {
    this.notebook.set(d);
    this.store.refresh();
  }

  protected deleteNotebook(): void {
    this.confirm('notebooks.deleteConfirm', 'notebooks.deleteConfirmHeader', 'common.delete', () =>
      this.api.deleteNotebook(this.id()).subscribe({
        next: () => {
          this.store.refresh();
          this.toast('notebooks.deleted');
          void this.router.navigate(['/app/notebooks']);
        },
        error: (err: ApiError) => this.error(err),
      }),
    );
  }

  // ── Filtering & sorting ───────────────────────────────────────────────────
  private searchText(l: NotebookLine): string {
    return [
      l.label,
      l.purchaseLabel,
      l.entry.note,
      this.brandRef(l.entry.brandId)?.name,
      this.platformRef(l.entry.platformId)?.name,
      ...(l.entry.resales ?? []).map((r) => r.buyer),
    ]
      .filter(Boolean)
      .join('\n')
      .toLocaleLowerCase();
  }

  /** Grouped by section first (when shown), then by the chosen column. */
  private compare(a: NotebookLine, b: NotebookLine): number {
    if (this.showSections()) {
      const g = this.sectionPos(a) - this.sectionPos(b);
      if (g) {
        return g;
      }
    }
    const { key, dir } = this.sort();
    let c: number;
    switch (key) {
      case 'day':
        c = a.date.localeCompare(b.date);
        break;
      case 'label':
        c = a.label.localeCompare(b.label);
        break;
      case 'sectionKey':
        c = this.sectionPos(a) - this.sectionPos(b);
        break;
      case 'status':
        c = ENTRY_STATUSES.indexOf(a.status) - ENTRY_STATUSES.indexOf(b.status);
        break;
      default:
        c = a[key] - b[key];
    }
    return dir * c || a.date.localeCompare(b.date);
  }
  private sectionPos(l: NotebookLine): number {
    return l.sectionKey ? (this.sectionById().get(l.sectionKey)?.position ?? 0) : Number.MAX_SAFE_INTEGER;
  }

  /** Header click: the current column flips, a new one starts with its most useful order. */
  protected sortBy(key: SortKey): void {
    const cur = this.sort();
    const dir: 1 | -1 = cur.key === key ? (cur.dir === 1 ? -1 : 1) : key === 'label' || key === 'sectionKey' || key === 'status' ? 1 : -1;
    this.setSort({ key, dir });
  }
  protected sortIcon(key: SortKey): string {
    const s = this.sort();
    return s.key !== key ? 'pi pi-sort-alt opacity-30' : s.dir === 1 ? 'pi pi-sort-amount-up-alt' : 'pi pi-sort-amount-down';
  }
  protected setSort(v: { key: SortKey; dir: 1 | -1 }): void {
    this.sort.set(v);
    store(SORT_KEY, `${v.key}:${v.dir}`);
  }

  protected patchFilters(patch: Partial<LineFilters>): void {
    this.filters.update((f) => ({ ...f, ...patch }));
  }
  protected clearAdvanced(): void {
    const { sections, statuses } = this.filters();
    this.filters.set({ ...emptyFilters(), sections, statuses });
  }
  protected clearFilters(): void {
    this.filter.set('all');
    this.search.set('');
    this.filters.set(emptyFilters());
  }

  // ── Display helpers ───────────────────────────────────────────────────────
  protected brandRef(id?: string) {
    return id ? this.refs.brands().find((b) => b.id === id) : undefined;
  }
  protected platformRef(id?: string) {
    return id ? this.refs.platforms().find((b) => b.id === id) : undefined;
  }
  protected recurringCount(n: NotebooksDetail): number {
    return (n.recurring ?? []).reduce((sum, r) => sum + (r.count ?? 0), 0);
  }
  protected sectionOf(l: NotebookLine): NotebooksSectionDetail | undefined {
    return l.sectionKey ? this.sectionById().get(l.sectionKey) : undefined;
  }
  protected purchaseLink(e: NotebooksEntryDetail): string[] {
    return ['/app/purchases', e.purchaseId ?? ''];
  }
  /** Where an entry leads: its subscription or its purchase. */
  protected entryLink(e: NotebooksEntryDetail): string[] {
    return e.subscriptionId ? ['/app/subscriptions', e.subscriptionId] : this.purchaseLink(e);
  }
  protected buyers(e: NotebooksEntryDetail): string {
    return [...new Set((e.resales ?? []).map((r) => r.buyer).filter(Boolean))].join(', ');
  }

  protected openEdit(popover: Popover, event: Event, l: NotebookLine): void {
    this.editLine.set(l);
    this.editScope.set('item');
    this.sectionFilter.set('');
    popover.toggle(event);
  }

  /**
   * What the popover edits for an article of a whole-purchase entry: that
   * article alone (the entry is then filed item by item) or the whole purchase.
   */
  protected readonly editScope = signal<'item' | 'whole'>('item');
  /** True when the line is one article among several of a whole-purchase entry. */
  protected canScopeItem(l: NotebookLine): boolean {
    return !!l.itemId && (l.entry.items?.length ?? 0) > 1;
  }
  protected readonly sectionFilter = signal('');
  protected readonly filteredSectionOptions = computed(() => {
    const q = this.sectionFilter().trim().toLowerCase();
    return q ? this.sectionOptions().filter((o) => o.name.toLowerCase().includes(q)) : this.sectionOptions();
  });

  // ── Sections ──────────────────────────────────────────────────────────────
  protected addSection(): void {
    const name = this.newSection.trim();
    if (!name) {
      return;
    }
    this.newSection = '';
    this.apply(this.api.createNotebookSection(this.id(), { name }));
  }

  protected startRename(s: NotebooksSectionDetail): void {
    this.editingSection.set(s.id ?? null);
    this.editingName = s.name ?? '';
  }

  protected rename(s: NotebooksSectionDetail): void {
    const name = this.editingName.trim();
    this.editingSection.set(null);
    if (!s.id || !name || name === s.name) {
      return;
    }
    this.apply(this.api.updateNotebookSection(this.id(), s.id, { name, color: s.color }));
  }

  protected isCollapsed(key: string): boolean {
    return this.collapsed().has(key);
  }
  protected toggleCollapsed(key: string): void {
    const next = new Set(this.collapsed());
    if (!next.delete(key)) {
      next.add(key);
    }
    this.collapsed.set(next);
    localStorage.setItem(this.collapsedStorageKey(), JSON.stringify([...next]));
  }
  private collapsedStorageKey(): string {
    return `purch.notebook.collapsed.${this.id()}`;
  }
  private restoreCollapsed(): void {
    try {
      this.collapsed.set(new Set(JSON.parse(localStorage.getItem(this.collapsedStorageKey()) ?? '[]') as string[]));
    } catch {
      this.collapsed.set(new Set());
    }
  }

  protected moveSection(s: NotebooksSectionDetail, delta: -1 | 1): void {
    const ids = this.sections().map((x) => x.id!);
    const i = ids.indexOf(s.id!);
    const j = i + delta;
    if (i < 0 || j < 0 || j >= ids.length) {
      return;
    }
    [ids[i], ids[j]] = [ids[j], ids[i]];
    this.apply(this.api.reorderNotebookSections(this.id(), { sectionIds: ids }));
  }
  protected isFirstSection(s: NotebooksSectionDetail): boolean {
    return this.sections()[0]?.id === s.id;
  }
  protected isLastSection(s: NotebooksSectionDetail): boolean {
    return this.sections().at(-1)?.id === s.id;
  }

  protected deleteSection(s: NotebooksSectionDetail): void {
    if (!s.id) {
      return;
    }
    this.confirm('notebooks.sections.deleteConfirm', 'notebooks.sections.deleteConfirmHeader', 'common.delete', () =>
      this.apply(this.api.deleteNotebookSection(this.id(), s.id!), 'notebooks.sections.deleted'),
    );
  }

  // ── Entries ───────────────────────────────────────────────────────────────
  protected moveEntry(l: NotebookLine, sectionId: string | null): void {
    if ((l.entry.sectionId ?? null) === sectionId) {
      return;
    }
    // An explicit null clears the section (absent would leave it untouched).
    this.onTarget(l, (id) => this.api.updateNotebookEntry(this.id(), id, { sectionId: sectionId as string }));
  }

  protected setStatus(l: NotebookLine, status: EntryStatus): void {
    if (statusOf(l.entry) === status) {
      return;
    }
    this.onTarget(l, (id) => this.api.updateNotebookEntry(this.id(), id, { status } as NotebooksEntryPatch));
  }

  protected removeEntry(l: NotebookLine): void {
    this.confirm('notebooks.entries.removeConfirm', 'notebooks.entries.removeConfirmHeader', 'common.remove', () =>
      this.onTarget(l, (id) => this.api.deleteNotebookEntry(this.id(), id), 'notebooks.entries.removed'),
    );
  }

  /**
   * Runs an entry call on what the popover targets: the line's entry, or — for
   * one article of a whole-purchase entry in "this article" scope — the entry
   * of that article once the purchase is filed item by item.
   */
  private onTarget(l: NotebookLine, call: (entryId: string) => Observable<NotebooksDetail>, toastKey?: string): void {
    const e = l.entry;
    if (!e.id) {
      return;
    }
    if (!this.canScopeItem(l) || this.editScope() !== 'item') {
      this.apply(call(e.id), toastKey);
      return;
    }
    this.apply(
      this.api.splitNotebookEntry(this.id(), e.id).pipe(
        switchMap((d) => {
          const own = d.entries?.find((x) => x.itemId === l.itemId);
          return own?.id ? call(own.id) : of(d);
        }),
      ),
      toastKey,
    );
  }

  // ── Helpers ─────────────────────────────────────────────────────────────
  private confirm(messageKey: string, headerKey: string, acceptKey: string, accept: () => void): void {
    this.confirmation.confirm({
      header: this.translate.instant(headerKey),
      message: this.translate.instant(messageKey),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant(acceptKey),
      rejectLabel: this.translate.instant('common.cancel'),
      accept,
    });
  }

  private toast(key: string): void {
    this.messages.add({
      severity: 'success',
      summary: this.translate.instant('toast.success'),
      detail: this.translate.instant(key),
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

function statusOf(e: NotebooksEntryDetail): EntryStatus {
  return (e.status as EntryStatus) || 'in_use';
}

function isoDay(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

/** Display amounts of a line: the base projection when there is one. */
function units(a: NotebooksAmounts | undefined, f: keyof NotebooksAmounts): number {
  return ((a?.[f] as number | undefined) ?? 0) / 100;
}

/** Flattens an entry into its articles (see NotebookLine). */
function toLines(e: NotebooksEntryDetail, known: Map<string, NotebooksSectionDetail>): NotebookLine[] {
  const date = e.purchasedAt ?? '';
  const common = {
    entry: e,
    status: statusOf(e),
    sectionKey: e.sectionId && known.has(e.sectionId) ? e.sectionId : '',
    date,
    day: date ? new Date(`${date.slice(0, 10)}T00:00:00`) : null,
  };
  const flat = (amounts?: NotebooksAmounts, baseAmounts?: NotebooksAmounts) => {
    const a = baseAmounts ?? amounts;
    return {
      amounts,
      baseAmounts,
      price: units(a, 'priceCents'),
      cashback: units(a, 'cashbackCents'),
      refunded: units(a, 'refundedCents'),
      resale: units(a, 'resaleProceedsCents'),
      net: units(a, 'netCostCents'),
    };
  };
  const items = e.items ?? [];
  if (!e.itemId && !e.subscriptionId && items.length > 0) {
    return items.map((it) => ({
      ...common,
      ...flat(it.amounts, it.baseAmounts),
      key: `${e.id}/${it.id}`,
      itemId: it.id,
      label: it.label || e.label || '',
      purchaseLabel: items.length > 1 || (it.label && it.label !== e.label) ? e.purchaseLabel || e.label : undefined,
      imageId: it.imageId ?? e.imageId,
      quantity: it.quantity ?? 1,
      remaining: it.remainingQuantity,
      unitNetCents: it.unitNetCostCents,
      sum: { status: e.status, purchaseStatus: e.purchaseStatus, amounts: it.amounts, baseAmounts: it.baseAmounts },
    }));
  }
  return [
    {
      ...common,
      ...flat(e.amounts, e.baseAmounts),
      key: e.id ?? '',
      label: e.label || '',
      purchaseLabel: e.itemId && e.purchaseLabel !== e.label ? e.purchaseLabel : undefined,
      imageId: e.imageId,
      quantity: e.subscription ? 1 : (e.quantity ?? 1),
      remaining: e.itemId ? e.remainingQuantity : undefined,
      unitNetCents: e.itemId ? e.unitNetCostCents : undefined,
      sum: e,
    },
  ];
}

function store(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Storage unavailable (private mode…): the choice just isn't remembered.
  }
}

function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function readSort(): { key: SortKey; dir: 1 | -1 } {
  const [key, dir] = (read(SORT_KEY) ?? '').split(':');
  return SORT_KEYS.includes(key as SortKey) ? { key: key as SortKey, dir: dir === '1' ? 1 : -1 } : { key: 'day', dir: -1 };
}
