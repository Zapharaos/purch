import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, input, OnInit, signal } from '@angular/core';
import { FormControl, FormsModule, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { MultiSelect } from 'primeng/multiselect';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { Paginator, PaginatorState } from 'primeng/paginator';
import { Tag } from 'primeng/tag';
import { Subscription, debounceTime, distinctUntilChanged, interval } from 'rxjs';

import { DocumentsDocument, DocumentsDraft, DocumentsInboxInfo, DocumentsService, PurchasesService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';
import { triggerBlobDownload } from '@shared/utils/download';
import { AttachmentImageComponent } from '@shared/components/attachment-image/attachment-image.component';
import { DocumentViewerComponent, ViewerSource } from '@shared/components/document-viewer/document-viewer.component';

type Tab = 'inbox' | 'library';

const PAGE_SIZE = 25;
/** Inbox refresh period while a draft is being read. */
const POLL_MS = 3000;
/** Document types, in the order offered (mirrors the purchase detail). */
const ATTACHMENT_TYPES = ['invoice', 'receipt', 'delivery_note', 'payment_proof', 'cashback_proof', 'warranty', 'dispute', 'image', 'other'] as const;
const ATTACHMENT_ICONS: Record<string, string> = {
  invoice: 'pi-file-pdf',
  receipt: 'pi-receipt',
  delivery_note: 'pi-truck',
  payment_proof: 'pi-credit-card',
  cashback_proof: 'pi-percentage',
  warranty: 'pi-shield',
  dispute: 'pi-exclamation-triangle',
  image: 'pi-image',
  other: 'pi-file',
};
/** localStorage key of the "show image thumbnails" preference. */
const THUMBNAILS_KEY = 'purch.documents.thumbnails';

/**
 * Purchase documents in one place:
 * - Inbox: invoices / receipts dropped here or forwarded by e-mail become drafts,
 *   read automatically into a purchase suggestion; "Create the purchase" opens
 *   the pre-filled form, and saving attaches the document to the new purchase.
 * - Library: every document attached to a purchase, searchable by its content
 *   (PDF text or OCR) with a highlighted extract.
 */
@Component({
  selector: 'app-documents-page',
  imports: [
    AttachmentImageComponent,
    DocumentViewerComponent,
    FormsModule,
    ReactiveFormsModule,
    MultiSelect,
    RouterLink,
    TranslatePipe,
    ButtonModule,
    InputText,
    Paginator,
    Tag,
    ListSkeletonComponent,
    LocalDatePipe,
    MoneyPipe,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './documents-page.component.html',
})
export class DocumentsPageComponent implements OnInit {
  private readonly api = inject(DocumentsService);
  private readonly purchasesApi = inject(PurchasesService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);
  private readonly destroyRef = inject(DestroyRef);

  /** `?tab=library` deep link. */
  readonly tabParam = input<string>(undefined, { alias: 'tab' });
  protected readonly tab = signal<Tab>('inbox');

  // ── Inbox ───────────────────────────────────────────────────────────────────
  protected readonly viewer = signal<ViewerSource | null>(null);
  protected readonly drafts = signal<DocumentsDraft[]>([]);
  protected readonly draftsLoading = signal(true);
  protected readonly aiEnabled = signal(true);
  protected readonly inbox = signal<DocumentsInboxInfo | null>(null);
  protected readonly uploading = signal(0);
  protected readonly dragOver = signal(false);
  protected readonly processing = computed(() => this.drafts().some((d) => d.status === 'processing'));
  private poll?: Subscription;

  // ── Library ─────────────────────────────────────────────────────────────────
  protected readonly pageSize = PAGE_SIZE;
  protected readonly search = new FormControl('', { nonNullable: true });
  protected typeFilter: string[] = [];
  protected readonly typeOptions = computed(() =>
    ATTACHMENT_TYPES.map((t) => ({
      value: t,
      label: this.translate.instant(`documents.types.${t}`),
      icon: ATTACHMENT_ICONS[t] ?? 'pi-file',
    })),
  );
  protected readonly documents = signal<DocumentsDocument[]>([]);
  protected readonly total = signal(0);
  protected readonly offset = signal(0);
  protected readonly libraryLoading = signal(true);
  /** Show image documents as thumbnails (each one is fetched): a per-device choice. */
  protected readonly thumbnails = signal(localStorage.getItem(THUMBNAILS_KEY) !== 'off');

  protected toggleThumbnails(): void {
    this.thumbnails.update((v) => !v);
    localStorage.setItem(THUMBNAILS_KEY, this.thumbnails() ? 'on' : 'off');
  }

  protected isImage(mimeType?: string): boolean {
    return (mimeType || '').startsWith('image/');
  }

  protected typeIcon(doc: DocumentsDocument): string {
    if (doc.type && doc.type !== 'other') {
      return ATTACHMENT_ICONS[doc.type] ?? 'pi-file';
    }
    return doc.mimeType === 'application/pdf' ? 'pi-file-pdf' : this.isImage(doc.mimeType) ? 'pi-image' : 'pi-file';
  }

  ngOnInit(): void {
    if (this.tabParam() === 'library') {
      this.tab.set('library');
    }
    this.loadDrafts();
    this.api.getInbox().subscribe({ next: (i) => this.inbox.set(i), error: () => undefined });
    this.loadLibrary();
    const sub = this.search.valueChanges.pipe(debounceTime(300), distinctUntilChanged()).subscribe(() => {
      this.offset.set(0);
      this.loadLibrary();
    });
    this.destroyRef.onDestroy(() => {
      sub.unsubscribe();
      this.poll?.unsubscribe();
    });
  }

  protected selectTab(tab: Tab): void {
    this.tab.set(tab);
    void this.router.navigate([], { relativeTo: this.route, queryParams: { tab: tab === 'inbox' ? null : tab }, replaceUrl: true });
  }

  // ── Inbox actions ───────────────────────────────────────────────────────────
  protected onFiles(event: Event): void {
    const input = event.target as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    this.upload(files);
  }

  protected onDrop(event: DragEvent): void {
    event.preventDefault();
    this.dragOver.set(false);
    this.upload(Array.from(event.dataTransfer?.files ?? []));
  }

  protected onDragOver(event: DragEvent, over: boolean): void {
    event.preventDefault();
    this.dragOver.set(over);
  }

  private upload(files: File[]): void {
    for (const f of files) {
      this.uploading.update((n) => n + 1);
      this.api.createDraft(f).subscribe({
        next: (d) => {
          this.uploading.update((n) => n - 1);
          this.drafts.update((list) => [d, ...list]);
          this.ensurePolling();
        },
        error: (err: ApiError) => {
          this.uploading.update((n) => n - 1);
          this.error(err, err.status === 415 ? 'documents.errors.unsupportedFile' : undefined);
        },
      });
    }
  }

  protected createPurchase(d: DocumentsDraft): void {
    void this.router.navigate(['/app/purchases/new'], { queryParams: { draft: d.id } });
  }

  protected viewFile(d: DocumentsDraft): void {
    if (!d.id) {
      return;
    }
    const id = d.id;
    this.viewer.set({ fileName: d.fileName || 'document', mimeType: d.mimeType, load: () => this.api.downloadDraftFile(id) });
  }

  protected view(doc: DocumentsDocument): void {
    if (!doc.purchaseId || !doc.id) {
      return;
    }
    const { purchaseId, id } = doc;
    this.viewer.set({ fileName: doc.fileName || 'document', mimeType: doc.mimeType, load: () => this.purchasesApi.downloadAttachment(purchaseId, id) });
  }

  protected retry(d: DocumentsDraft): void {
    if (!d.id) {
      return;
    }
    this.api.retryDraft(d.id).subscribe({
      next: (updated) => {
        this.replaceDraft(updated);
        this.ensurePolling();
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected discard(d: DocumentsDraft): void {
    this.confirmation.confirm({
      header: this.translate.instant('documents.discardHeader'),
      message: this.translate.instant('documents.discardConfirm', { file: d.fileName }),
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => {
        if (!d.id) {
          return;
        }
        this.api.deleteDraft(d.id).subscribe({
          next: () => this.drafts.update((list) => list.filter((x) => x.id !== d.id)),
          error: (err: ApiError) => this.error(err),
        });
      },
    });
  }

  protected copyAddress(address: string): void {
    void navigator.clipboard?.writeText(address).then(() =>
      this.messages.add({ severity: 'success', summary: this.translate.instant('toast.success'), detail: this.translate.instant('documents.inbox.copied') }),
    );
  }

  protected rotateAddress(): void {
    this.confirmation.confirm({
      header: this.translate.instant('documents.inbox.rotateHeader'),
      message: this.translate.instant('documents.inbox.rotateConfirm'),
      acceptLabel: this.translate.instant('documents.inbox.rotate'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => this.api.rotateInbox().subscribe({ next: (i) => this.inbox.set(i), error: (err: ApiError) => this.error(err) }),
    });
  }

  /** Key of the line shown under a draft (what was read, or why not). */
  protected draftHint(d: DocumentsDraft): string {
    if (d.status === 'processing') {
      return 'documents.status.processing';
    }
    if (d.error) {
      return `documents.errors.${d.error}`;
    }
    return 'documents.status.ready';
  }

  private loadDrafts(): void {
    this.api.listDrafts('open').subscribe({
      next: (res) => {
        this.drafts.set(res.items ?? []);
        this.aiEnabled.set(res.aiEnabled ?? false);
        this.draftsLoading.set(false);
        this.ensurePolling();
      },
      error: (err: ApiError) => {
        this.draftsLoading.set(false);
        this.error(err);
      },
    });
  }

  /** Refresh the inbox every few seconds while a draft is being read. */
  private ensurePolling(): void {
    if (this.processing() && !this.poll) {
      this.poll = interval(POLL_MS).subscribe(() => {
        this.api.listDrafts('open').subscribe((res) => {
          this.drafts.set(res.items ?? []);
          if (!this.processing()) {
            this.poll?.unsubscribe();
            this.poll = undefined;
          }
        });
      });
    }
  }

  private replaceDraft(d: DocumentsDraft): void {
    this.drafts.update((list) => list.map((x) => (x.id === d.id ? d : x)));
  }

  // ── Library ─────────────────────────────────────────────────────────────────
  protected onTypeChange(): void {
    this.offset.set(0);
    this.loadLibrary();
  }

  protected onPage(e: PaginatorState): void {
    this.offset.set(e.first ?? 0);
    this.loadLibrary();
  }

  protected download(doc: DocumentsDocument): void {
    if (!doc.purchaseId || !doc.id) {
      return;
    }
    this.purchasesApi.downloadAttachment(doc.purchaseId, doc.id).subscribe({
      next: (blob) => triggerBlobDownload(blob, doc.fileName || 'document'),
      error: (err: ApiError) => this.error(err),
    });
  }

  /** Split a snippet on its « » highlight markers for safe rendering (no innerHTML). */
  protected snippetParts(snippet: string): { text: string; hit: boolean }[] {
    return snippet
      .split(/(«[^»]*»)/)
      .filter(Boolean)
      .map((part) => (part.startsWith('«') ? { text: part.slice(1, -1), hit: true } : { text: part, hit: false }));
  }

  private loadLibrary(): void {
    this.libraryLoading.set(this.documents().length === 0);
    this.api
      .listDocuments(this.search.value.trim() || undefined, this.typeFilter?.length ? this.typeFilter.join(',') : undefined, this.pageSize, this.offset())
      .subscribe({
        next: (page) => {
          this.documents.set(page.items ?? []);
          this.total.set(page.total ?? 0);
          this.libraryLoading.set(false);
        },
        error: (err: ApiError) => {
          this.libraryLoading.set(false);
          this.error(err);
        },
      });
  }

  private error(err: ApiError, key?: string): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: key ? this.translate.instant(key) : apiErrorMessage(this.translate, err),
    });
  }
}
