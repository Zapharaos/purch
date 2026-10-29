import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Subscription, firstValueFrom, interval } from 'rxjs';

import { DocumentsDraft, DocumentsService } from '@core/api';
import { ApiError, isApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';
import { captureFileName, shrinkPhoto } from '@shared/utils/image';

import { CaptureQueueService } from './capture-queue.service';

/** Drafts shown under the capture buttons. */
const RECENT = 5;
const POLL_MS = 3000;

/**
 * Quick capture, built for the installed mobile app: one tap opens the camera, the
 * receipt photo is shrunk on the device and sent as a document draft, read in the
 * background into a purchase suggestion. Without network the photo is queued on
 * the device and sent when the connection is back.
 */
@Component({
  selector: 'app-capture-page',
  imports: [RouterLink, TranslatePipe, ButtonModule, LocalDatePipe, MoneyPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './capture-page.component.html',
})
export class CapturePageComponent implements OnInit {
  private readonly api = inject(DocumentsService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly destroyRef = inject(DestroyRef);
  protected readonly queue = inject(CaptureQueueService);

  protected readonly drafts = signal<DocumentsDraft[]>([]);
  protected readonly aiEnabled = signal(true);
  protected readonly sending = signal(0);
  protected readonly online = signal(navigator.onLine);
  /** Id of the draft created by the last capture, highlighted in the list. */
  protected readonly lastId = signal<string | null>(null);
  protected readonly processing = computed(() => this.drafts().some((d) => d.status === 'processing'));
  private poll?: Subscription;

  ngOnInit(): void {
    this.load();
    const onOnline = () => {
      this.online.set(true);
      void this.flushQueue();
    };
    const onOffline = () => this.online.set(false);
    window.addEventListener('online', onOnline);
    window.addEventListener('offline', onOffline);
    this.destroyRef.onDestroy(() => {
      window.removeEventListener('online', onOnline);
      window.removeEventListener('offline', onOffline);
      this.poll?.unsubscribe();
    });
    void this.flushQueue();
  }

  protected async onFiles(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    for (const original of files) {
      const named = new File([original], captureFileName(original), { type: original.type });
      const file = await shrinkPhoto(named);
      await this.send(file);
    }
  }

  protected createPurchase(d: DocumentsDraft): void {
    void this.router.navigate(['/app/purchases/new'], { queryParams: { draft: d.id } });
  }

  protected retryQueue(): void {
    void this.flushQueue();
  }

  /** Key of the status line under a draft. */
  protected hint(d: DocumentsDraft): string {
    if (d.status === 'processing') {
      return 'documents.status.processing';
    }
    return d.error ? `documents.errors.${d.error}` : 'documents.status.ready';
  }

  private async send(file: File): Promise<void> {
    this.sending.update((n) => n + 1);
    try {
      const draft = await this.upload(file);
      this.lastId.set(draft.id ?? null);
      this.drafts.update((list) => [draft, ...list.filter((d) => d.id !== draft.id)].slice(0, RECENT));
      this.ensurePolling();
      this.toast('success', 'capture.sent');
    } catch (err) {
      // No network, or the server/its proxy unreachable: keep the photo for later.
      if (isApiError(err) && [0, 502, 503, 504].includes(err.status)) {
        await this.queue.enqueue(file);
        this.toast('warn', 'capture.queued');
      } else {
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail:
            isApiError(err) && err.status === 415
              ? this.translate.instant('documents.errors.unsupportedFile')
              : apiErrorMessage(this.translate, err as ApiError),
        });
      }
    } finally {
      this.sending.update((n) => n - 1);
    }
  }

  private upload(file: File): Promise<DocumentsDraft> {
    return firstValueFrom(this.api.createDraft(file));
  }

  private async flushQueue(): Promise<void> {
    const sent = await this.queue.flush(async (file) => {
      await this.upload(file);
    });
    if (sent > 0) {
      this.toast('success', 'capture.flushed', { count: sent });
      this.load();
    }
  }

  private load(): void {
    this.api.listDrafts('open').subscribe({
      next: (res) => {
        this.drafts.set((res.items ?? []).slice(0, RECENT));
        this.aiEnabled.set(res.aiEnabled ?? false);
        this.ensurePolling();
      },
      error: () => undefined,
    });
  }

  private ensurePolling(): void {
    if (this.processing() && !this.poll) {
      this.poll = interval(POLL_MS).subscribe(() =>
        this.api.listDrafts('open').subscribe((res) => {
          this.drafts.set((res.items ?? []).slice(0, RECENT));
          if (!this.processing()) {
            this.poll?.unsubscribe();
            this.poll = undefined;
          }
        }),
      );
    }
  }

  private toast(severity: 'success' | 'warn', key: string, params?: Record<string, unknown>): void {
    this.messages.add({
      severity,
      summary: this.translate.instant(severity === 'success' ? 'toast.success' : 'toast.warning'),
      detail: this.translate.instant(key, params),
    });
  }
}
