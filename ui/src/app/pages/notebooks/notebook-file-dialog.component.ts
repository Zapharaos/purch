import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { ChangeDetectionStrategy, Component, computed, effect, inject, input, model, output, signal } from '@angular/core';
import { FormControl, FormsModule, ReactiveFormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { Dialog } from 'primeng/dialog';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Observable, of } from 'rxjs';
import { debounceTime, distinctUntilChanged, map, switchMap } from 'rxjs/operators';

import {
  NotebooksDetail,
  NotebooksService,
  PurchasesPurchaseWithRelations,
  PurchasesService,
  PurchasesSubscription,
  SubscriptionsService,
} from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { PurchaseFacade } from '@core/purchases';
import { ComboboxComponent } from '@shared/components/combobox/combobox.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
import { ENTRY_STATUSES, EntryStatus } from '@shared/notebooks/notebook-totals';
import { itemSubtotal, shippingCents } from '@shared/purchases/adjustments';

type FileMode = 'whole' | 'items';
type FileKind = 'purchase' | 'subscription';

/**
 * Files a purchase in a notebook (the whole purchase or some of its items) or a
 * subscription (all its charges, past and future), optionally under a section
 * (type-to-create). Either side can be fixed by the host page: `notebookId`
 * (notebook page), `purchaseId` (purchase page) or `subscriptionId`
 * (subscription page); the other one is picked in the dialog.
 */
@Component({
  selector: 'app-notebook-file-dialog',
  imports: [
    NotebookCoverComponent,
    FormsModule,
    ReactiveFormsModule,
    TranslatePipe,
    ButtonModule,
    Checkbox,
    ComboboxComponent,
    Dialog,
    InputText,
    LocalDatePipe,
    MoneyPipe,
    Select,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notebook-file-dialog.component.html',
})
export class NotebookFileDialogComponent {
  private readonly notebooksApi = inject(NotebooksService);
  private readonly purchasesApi = inject(PurchasesService);
  private readonly subscriptionsApi = inject(SubscriptionsService);
  private readonly facade = inject(PurchaseFacade);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  protected readonly store = inject(NotebookStore);

  readonly visible = model(false);
  /** Fixed notebook (notebook page). */
  readonly notebookId = input<string | null>(null);
  /** Fixed purchase (purchase page). */
  readonly purchaseId = input<string | null>(null);
  /** Fixed subscription (subscription page). */
  readonly subscriptionId = input<string | null>(null);
  /** Item preselected with the fixed purchase (per-item action). */
  readonly itemId = input<string | null>(null);
  readonly filed = output<NotebooksDetail>();

  protected readonly selectedNotebookId = signal<string | null>(null);
  protected readonly notebook = signal<NotebooksDetail | null>(null);
  protected readonly purchase = signal<PurchasesPurchaseWithRelations | null>(null);
  protected readonly results = signal<PurchasesPurchaseWithRelations[]>([]);
  protected readonly searching = signal(false);
  protected readonly saving = signal(false);
  protected readonly mode = signal<FileMode>('whole');
  protected readonly selectedItems = signal<string[]>([]);
  protected readonly kind = signal<FileKind>('purchase');
  protected readonly subscriptions = signal<PurchasesSubscription[]>([]);
  protected readonly subscription = signal<PurchasesSubscription | null>(null);

  /** Subscriptions to pick from, cancelled ones last. */
  protected readonly subscriptionOptions = computed(() =>
    [...this.subscriptions()].sort(
      (a, b) =>
        Number(a.status === 'cancelled') - Number(b.status === 'cancelled') ||
        (a.label ?? '').localeCompare(b.label ?? ''),
    ),
  );

  /** The chosen subscription is already filed in the chosen notebook. */
  protected readonly subscriptionFiled = computed(() => {
    const s = this.subscription();
    return !!s && (this.notebook()?.entries ?? []).some((e) => e.subscriptionId === s.id);
  });

  /** Whether a target (purchase or subscription) is chosen. */
  protected readonly hasTarget = computed(() =>
    this.kind() === 'subscription' ? !!this.subscription() : !!this.purchase(),
  );

  protected readonly search = new FormControl('', { nonNullable: true });
  protected sectionName = '';
  protected note = '';
  /** Subscription: sum its generated purchases (false = a single subscription line). */
  protected includeCharges = false;
  protected status: EntryStatus = 'in_use';

  protected readonly statusOptions = computed(() =>
    ENTRY_STATUSES.map((s) => ({ value: s, label: this.translate.instant(`notebooks.status.${s}`) })),
  );

  protected readonly sectionOptions = computed(() => (this.notebook()?.sections ?? []).map((s) => s.name ?? ''));

  /** How the chosen purchase is already filed in the chosen notebook. */
  private readonly existing = computed(() => {
    const p = this.purchase();
    const entries = (this.notebook()?.entries ?? []).filter((e) => p && e.purchaseId === p.id);
    return {
      whole: entries.some((e) => !e.itemId),
      items: new Set(entries.filter((e) => e.itemId).map((e) => e.itemId!)),
    };
  });

  protected readonly alreadyWhole = computed(() => this.existing().whole);
  protected readonly wholeBlocked = computed(() => this.existing().whole || this.existing().items.size > 0);
  protected isItemFiled(id?: string): boolean {
    return !!id && (this.existing().whole || this.existing().items.has(id));
  }

  protected readonly canSubmit = computed(() => {
    if (!this.selectedNotebookId() || this.saving()) {
      return false;
    }
    if (this.kind() === 'subscription') {
      return !!this.subscription() && !this.subscriptionFiled();
    }
    if (!this.purchase()) {
      return false;
    }
    return this.mode() === 'whole' ? !this.wholeBlocked() : this.selectedItems().length > 0;
  });

  constructor() {
    // Reset each time the dialog opens.
    effect(() => {
      if (!this.visible()) {
        return;
      }
      this.store.load();
      this.sectionName = '';
      this.note = '';
      this.includeCharges = false;
      this.status = 'in_use';
      this.selectedItems.set([]);
      this.mode.set('whole');
      this.results.set([]);
      this.search.setValue('', { emitEvent: false });
      this.purchase.set(null);
      this.subscription.set(null);
      this.kind.set(this.subscriptionId() ? 'subscription' : 'purchase');
      this.notebook.set(null);
      this.selectedNotebookId.set(this.notebookId());
      if (this.notebookId()) {
        this.loadNotebook(this.notebookId()!);
      }
      if (!this.purchaseId()) {
        this.subscriptionsApi.listSubscriptions().subscribe({
          next: (list) => {
            this.subscriptions.set(list ?? []);
            const fixed = this.subscriptionId();
            if (fixed) {
              this.subscription.set((list ?? []).find((s) => s.id === fixed) ?? null);
            }
          },
          error: (err: ApiError) => this.error(err),
        });
      }
      if (this.purchaseId()) {
        this.purchasesApi.getPurchase(this.purchaseId()!).subscribe({
          next: (p) => this.setPurchase(p),
          error: (err: ApiError) => this.error(err),
        });
      }
    });

    this.search.valueChanges
      .pipe(
        debounceTime(250),
        distinctUntilChanged(),
        switchMap((q): Observable<PurchasesPurchaseWithRelations[]> => {
          if (!q.trim()) {
            return of([]);
          }
          this.searching.set(true);
          return this.facade.list({ q: q.trim(), limit: 8 }).pipe(map((r) => r.items ?? []));
        }),
      )
      .subscribe({
        next: (items) => {
          this.results.set(items);
          this.searching.set(false);
        },
        error: () => this.searching.set(false),
      });
  }

  protected chooseNotebook(id: string | null): void {
    this.selectedNotebookId.set(id);
    this.notebook.set(null);
    if (id) {
      this.loadNotebook(id);
    }
  }

  protected setPurchase(p: PurchasesPurchaseWithRelations | null): void {
    this.purchase.set(p);
    this.selectedItems.set([]);
    this.pickMode();
    this.preselectItem();
  }

  /** Item subtotal plus its own shipping (purchase-level adjustments are shared in the notebook). */
  protected itemAmount(id?: string): number {
    const p = this.purchase();
    const it = p?.items?.find((x) => x.id === id);
    return it ? itemSubtotal(it) + this.itemShipping(id) : 0;
  }
  protected itemShipping(id?: string): number {
    const p = this.purchase();
    return p && id ? shippingCents(p.items ?? [], p.adjustments ?? [], id) : 0;
  }

  /** Selects the host's item (item mode) when it belongs to the purchase and is not filed yet. */
  private preselectItem(): void {
    const id = this.itemId();
    const p = this.purchase();
    if (id && p?.id === this.purchaseId() && (p.items ?? []).some((it) => it.id === id) && !this.isItemFiled(id)) {
      this.mode.set('items');
      this.selectedItems.set([id]);
    }
  }

  /** Item by item when some items are already filed, whole otherwise. */
  private pickMode(): void {
    this.mode.set(this.existing().items.size > 0 ? 'items' : 'whole');
  }

  protected toggleItem(id: string | undefined, checked: boolean): void {
    if (!id) {
      return;
    }
    this.selectedItems.update((list) => (checked ? [...list, id] : list.filter((x) => x !== id)));
  }

  protected chooseSubscription(id: string | null): void {
    this.subscription.set(this.subscriptions().find((s) => s.id === id) ?? null);
  }

  protected submit(): void {
    const notebookId = this.selectedNotebookId();
    const p = this.purchase();
    const sub = this.subscription();
    const bySubscription = this.kind() === 'subscription';
    if (!this.canSubmit() || !notebookId || (bySubscription ? !sub?.id : !p?.id)) {
      return;
    }
    this.saving.set(true);
    this.resolveSection(notebookId)
      .pipe(
        switchMap((sectionId) =>
          this.notebooksApi.addNotebookEntries(
            notebookId,
            bySubscription
              ? { subscriptionId: sub!.id, includeCharges: this.includeCharges, sectionId, note: this.note.trim() || undefined, status: this.status }
              : {
                  purchaseId: p!.id,
                  itemIds: this.mode() === 'items' ? this.selectedItems() : [],
                  sectionId,
                  note: this.note.trim() || undefined,
                  status: this.status,
                },
          ),
        ),
      )
      .subscribe({
        next: (d) => {
          this.saving.set(false);
          this.visible.set(false);
          this.store.refresh();
          this.messages.add({
            severity: 'success',
            summary: this.translate.instant('toast.success'),
            detail: this.translate.instant('notebooks.file.done', { name: d.name }),
          });
          this.filed.emit(d);
        },
        error: (err: ApiError) => {
          this.saving.set(false);
          this.error(err);
        },
      });
  }

  /** Section id for the typed name, creating the section when new. */
  private resolveSection(notebookId: string): Observable<string | undefined> {
    const name = this.sectionName.trim();
    if (!name) {
      return of(undefined);
    }
    const find = (d: NotebooksDetail | null) =>
      d?.sections?.find((s) => (s.name ?? '').toLowerCase() === name.toLowerCase())?.id;
    const known = find(this.notebook());
    if (known) {
      return of(known);
    }
    return this.notebooksApi.createNotebookSection(notebookId, { name }).pipe(map((d) => find(d)));
  }

  private loadNotebook(id: string): void {
    this.notebooksApi.getNotebook(id).subscribe({
      next: (d) => {
        if (this.selectedNotebookId() === id) {
          this.notebook.set(d);
          const keep = this.selectedItems().filter((x) => !this.isItemFiled(x));
          this.pickMode();
          if (keep.length) {
            this.mode.set('items');
            this.selectedItems.set(keep);
          } else {
            this.preselectItem();
          }
        }
      },
      error: (err: ApiError) => this.error(err),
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
