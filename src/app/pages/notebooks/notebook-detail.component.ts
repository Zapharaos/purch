import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Observable } from 'rxjs';

import {
  NotebooksAmounts,
  NotebooksDetail,
  NotebooksEntryDetail,
  NotebooksEntryPatch,
  NotebooksSectionDetail,
  NotebooksService,
} from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { FormDetailSkeletonComponent } from '@shared/components/form-detail-skeleton/form-detail-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { FxMoneyComponent } from '@shared/money/fx-money.component';
import { MoneyPipe } from '@shared/money/money.pipe';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
import {
  budgetPercent,
  ENTRY_STATUSES,
  ENTRY_STATUS_TONE,
  EntryStatus,
  headlineAmounts,
  NOTEBOOK_DEFAULT_COLOR,
  sumAmounts,
} from '@shared/notebooks/notebook-totals';
import { ReferenceStore } from '@shared/references/reference-store.service';

import { NotebookFileDialogComponent } from './notebook-file-dialog.component';
import { NotebookFormDialogComponent } from './notebook-form-dialog.component';

/** A block of the sections view: a section (or "no section") with its entries. */
interface EntryGroup {
  section: NotebooksSectionDetail | null;
  entries: NotebooksEntryDetail[];
  subtotal: NotebooksAmounts | null;
}

/** Which parts to show: everything, the current build, or the history. */
type EntryFilter = 'all' | 'current' | 'history';
type ViewMode = 'sections' | 'table';

const VIEW_KEY = 'purch.notebook.view';

/** `/app/notebooks/:id`: a notebook's parts by section or as a table, with totals. */
@Component({
  selector: 'app-notebook-detail',
  imports: [
    NotebookCoverComponent,
    FormDetailSkeletonComponent,
    FormsModule,
    FxMoneyComponent,
    LocalDatePipe,
    MoneyPipe,
    NotebookFileDialogComponent,
    NotebookFormDialogComponent,
    RouterLink,
    TranslatePipe,
    ButtonModule,
    InputText,
    Select,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notebook-detail.component.html',
})
export class NotebookDetailComponent implements OnInit {
  private readonly api = inject(NotebooksService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);
  private readonly store = inject(NotebookStore);
  protected readonly refs = inject(ReferenceStore);

  readonly id = input.required<string>();

  protected readonly notebook = signal<NotebooksDetail | null>(null);
  protected readonly loading = signal(true);
  protected readonly showEdit = signal(false);
  protected readonly showFile = signal(false);
  protected readonly filter = signal<EntryFilter>('all');
  /** Free-text search over labels, purchase, items, note and buyers. */
  protected readonly search = signal('');
  protected readonly view = signal<ViewMode>(readView());
  /** Section currently renamed inline. */
  protected readonly editingSection = signal<string | null>(null);
  protected editingName = '';
  protected newSection = '';
  /** Whole-purchase entries whose items are unfolded. */
  protected readonly expanded = signal<ReadonlySet<string>>(new Set());

  protected readonly defaultColor = NOTEBOOK_DEFAULT_COLOR;
  protected readonly statusTone = ENTRY_STATUS_TONE;

  /** Headline amounts over every part (what the project cost). */
  protected readonly totals = computed(() => headlineAmounts(this.notebook()?.totals));
  /** Headline amounts over the parts still in use (the current build). */
  protected readonly current = computed(() => headlineAmounts(this.notebook()?.current));
  protected readonly budgetPct = computed(() => {
    const n = this.notebook();
    return budgetPercent(n?.budgetCents, n?.budgetSpentCents);
  });

  protected readonly counts = computed(() => {
    const entries = this.notebook()?.entries ?? [];
    const current = entries.filter((e) => isCurrent(e)).length;
    return { all: entries.length, current, history: entries.length - current };
  });

  /** Entries matching the status filter and the search. */
  protected readonly visible = computed(() => {
    const q = this.search().trim().toLocaleLowerCase();
    const all = this.notebook()?.entries ?? [];
    const entries = q
      ? all.filter((e) =>
          [e.label, e.purchaseLabel, e.note, ...(e.items ?? []).map((it) => it.label), ...(e.resales ?? []).map((r) => r.buyer)]
            .some((t) => !!t && t.toLocaleLowerCase().includes(q)),
        )
      : all;
    switch (this.filter()) {
      case 'current':
        return entries.filter((e) => isCurrent(e));
      case 'history':
        return entries.filter((e) => !isCurrent(e));
      default:
        return entries;
    }
  });

  protected readonly groups = computed<EntryGroup[]>(() => {
    const n = this.notebook();
    if (!n) {
      return [];
    }
    const entries = this.visible();
    const groups: EntryGroup[] = (n.sections ?? []).map((s) => {
      const list = entries.filter((e) => e.sectionId === s.id);
      return { section: s, entries: list, subtotal: sumAmounts(list) };
    });
    const known = new Set((n.sections ?? []).map((s) => s.id));
    const loose = entries.filter((e) => !e.sectionId || !known.has(e.sectionId));
    if (loose.length || !groups.length) {
      groups.push({ section: null, entries: loose, subtotal: sumAmounts(loose) });
    }
    // Filtered views only show the sections that have matching parts.
    if (this.filter() !== 'all' || this.search().trim()) {
      const shown = groups.filter((g) => g.entries.length);
      return shown.length ? shown : [{ section: null, entries: [], subtotal: null }];
    }
    return groups;
  });

  /** Table view: chronological, like a spreadsheet. */
  protected readonly rows = computed(() =>
    [...this.visible()].sort((a, b) => (a.purchasedAt ?? '').localeCompare(b.purchasedAt ?? '')),
  );
  protected readonly rowsTotal = computed(() => sumAmounts(this.visible()));

  protected readonly sectionNames = computed(
    () => new Map((this.notebook()?.sections ?? []).map((s) => [s.id, s.name ?? ''])),
  );

  /** Options of the per-entry "move to section" select. */
  protected readonly sectionOptions = computed(() => [
    { id: null as string | null, name: this.translate.instant('notebooks.noSection') },
    ...(this.notebook()?.sections ?? []).map((s) => ({ id: s.id ?? null, name: s.name ?? '' })),
  ]);

  protected readonly statusOptions = computed(() =>
    ENTRY_STATUSES.map((s) => ({ value: s, label: this.translate.instant(`notebooks.status.${s}`) })),
  );

  ngOnInit(): void {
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
    try {
      localStorage.setItem(VIEW_KEY, v);
    } catch {
      // Storage unavailable (private mode…): the choice just isn't remembered.
    }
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

  // ── Display helpers ───────────────────────────────────────────────────────
  protected brandName(id?: string): string {
    return id ? (this.refs.brands().find((b) => b.id === id)?.name ?? '') : '';
  }
  protected platformName(id?: string): string {
    return id ? (this.refs.platforms().find((b) => b.id === id)?.name ?? '') : '';
  }
  protected recurringCount(n: NotebooksDetail): number {
    return (n.recurring ?? []).reduce((sum, r) => sum + (r.count ?? 0), 0);
  }

  /** Where an entry leads: its subscription or its purchase. */
  protected entryLink(e: NotebooksEntryDetail): string[] {
    return e.subscriptionId ? ['/app/subscriptions', e.subscriptionId] : ['/app/purchases', e.purchaseId ?? ''];
  }

  protected toggleItems(e: NotebooksEntryDetail): void {
    if (!e.id) {
      return;
    }
    const next = new Set(this.expanded());
    if (!next.delete(e.id)) {
      next.add(e.id);
    }
    this.expanded.set(next);
  }
  protected isExpanded(e: NotebooksEntryDetail): boolean {
    return !!e.id && this.expanded().has(e.id);
  }
  /** Cashback plus refunds: what came back on the price paid. */
  protected savings(a?: NotebooksAmounts | null): number {
    return (a?.cashbackCents ?? 0) + (a?.refundedCents ?? 0);
  }

  protected statusOf(e: NotebooksEntryDetail): EntryStatus {
    return (e.status as EntryStatus) || 'in_use';
  }
  protected buyers(e: NotebooksEntryDetail): string {
    return [...new Set((e.resales ?? []).map((r) => r.buyer).filter(Boolean))].join(', ');
  }
  protected lastSoldAt(e: NotebooksEntryDetail): string | undefined {
    return (e.resales ?? []).map((r) => r.soldAt).filter(Boolean).sort().pop();
  }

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

  protected moveSection(s: NotebooksSectionDetail, delta: -1 | 1): void {
    const ids = (this.notebook()?.sections ?? []).map((x) => x.id!);
    const i = ids.indexOf(s.id!);
    const j = i + delta;
    if (i < 0 || j < 0 || j >= ids.length) {
      return;
    }
    [ids[i], ids[j]] = [ids[j], ids[i]];
    this.apply(this.api.reorderNotebookSections(this.id(), { sectionIds: ids }));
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
  protected moveEntry(e: NotebooksEntryDetail, sectionId: string | null): void {
    if (!e.id || (e.sectionId ?? null) === sectionId) {
      return;
    }
    // An explicit null clears the section (absent would leave it untouched).
    this.apply(this.api.updateNotebookEntry(this.id(), e.id, { sectionId: sectionId as string }));
  }

  protected setStatus(e: NotebooksEntryDetail, status: EntryStatus): void {
    if (!e.id || this.statusOf(e) === status) {
      return;
    }
    this.apply(this.api.updateNotebookEntry(this.id(), e.id, { status } as NotebooksEntryPatch));
  }

  protected removeEntry(e: NotebooksEntryDetail): void {
    if (!e.id) {
      return;
    }
    this.confirm('notebooks.entries.removeConfirm', 'notebooks.entries.removeConfirmHeader', 'common.remove', () =>
      this.apply(this.api.deleteNotebookEntry(this.id(), e.id!), 'notebooks.entries.removed'),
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

function isCurrent(e: NotebooksEntryDetail): boolean {
  return !e.status || e.status === 'in_use';
}

function readView(): ViewMode {
  try {
    return localStorage.getItem(VIEW_KEY) === 'table' ? 'table' : 'sections';
  } catch {
    return 'sections';
  }
}
