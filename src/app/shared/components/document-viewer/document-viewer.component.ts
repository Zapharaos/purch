import { ChangeDetectionStrategy, Component, DestroyRef, effect, inject, model, signal, untracked } from '@angular/core';
import { DomSanitizer, SafeResourceUrl } from '@angular/platform-browser';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { Observable, Subscription } from 'rxjs';

import { triggerBlobDownload } from '@shared/utils/download';

/** A document to preview: its name, declared type and a loader returning the file (fetched with auth). */
export interface ViewerSource {
  fileName: string;
  mimeType?: string;
  load: () => Observable<Blob>;
}

type Kind = 'pdf' | 'image' | 'other';

const IMAGE_EXT: Record<string, string> = { jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png', webp: 'image/webp', gif: 'image/gif' };

/** Resolve the effective MIME type (declared, blob, then extension). */
function resolveType(src: ViewerSource, blob: Blob): string {
  const candidates = [src.mimeType, blob.type].filter((t): t is string => !!t && t !== 'application/octet-stream');
  if (candidates.length) {
    return candidates[0].split(';')[0].trim().toLowerCase();
  }
  const ext = src.fileName.split('.').pop()?.toLowerCase() ?? '';
  return ext === 'pdf' ? 'application/pdf' : (IMAGE_EXT[ext] ?? 'application/octet-stream');
}

/** Mobile browsers (iOS / Android) rarely render a PDF inside an iframe. */
function inlinePdfSupported(): boolean {
  const nav = navigator as Navigator & { pdfViewerEnabled?: boolean };
  if (nav.pdfViewerEnabled === false) {
    return false;
  }
  return !/Android|iPhone|iPad|iPod/i.test(nav.userAgent) && !(nav.platform === 'MacIntel' && nav.maxTouchPoints > 1);
}

/**
 * In-app viewer for PDFs and images. The file is fetched as a Blob (auth header
 * via HttpClient) and shown through a `blob:` URL — an iframe for PDFs (CSP
 * `frame-src blob:`), an <img> for images. The URL is revoked on close.
 */
@Component({
  selector: 'app-document-viewer',
  imports: [TranslatePipe, ButtonModule, Dialog],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './document-viewer.component.html',
})
export class DocumentViewerComponent {
  private readonly sanitizer = inject(DomSanitizer);

  /** Document to show; set to null to close. */
  readonly source = model<ViewerSource | null>(null);

  protected readonly loading = signal(false);
  protected readonly failed = signal(false);
  protected readonly kind = signal<Kind>('other');
  protected readonly url = signal<string | null>(null);
  protected readonly frameUrl = signal<SafeResourceUrl | null>(null);
  protected readonly inline = signal(true);
  private blob: Blob | null = null;
  private sub?: Subscription;

  constructor() {
    effect(() => {
      const src = this.source();
      untracked(() => {
        this.reset();
        if (src) {
          this.open(src);
        }
      });
    });
    inject(DestroyRef).onDestroy(() => this.reset());
  }

  protected visibleChange(visible: boolean): void {
    if (!visible) {
      this.source.set(null);
    }
  }

  protected download(): void {
    const src = this.source();
    if (this.blob && src) {
      triggerBlobDownload(this.blob, src.fileName || 'document');
    }
  }

  protected openInNewTab(): void {
    const url = this.url();
    if (url) {
      window.open(url, '_blank', 'noopener');
    }
  }

  private open(src: ViewerSource): void {
    this.loading.set(true);
    this.sub = src.load().subscribe({
      next: (raw) => {
        const type = resolveType(src, raw);
        // Re-wrap so the blob carries the right type: the browser only renders a PDF if it is application/pdf.
        const blob = raw.type === type ? raw : new Blob([raw], { type });
        const kind: Kind = type === 'application/pdf' ? 'pdf' : type.startsWith('image/') && type !== 'image/svg+xml' ? 'image' : 'other';
        const url = URL.createObjectURL(blob);
        this.blob = blob;
        this.kind.set(kind);
        this.inline.set(kind !== 'pdf' || inlinePdfSupported());
        this.url.set(url);
        this.frameUrl.set(kind === 'pdf' ? this.sanitizer.bypassSecurityTrustResourceUrl(url) : null);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.failed.set(true);
      },
    });
  }

  private reset(): void {
    this.sub?.unsubscribe();
    this.sub = undefined;
    const url = this.url();
    if (url) {
      URL.revokeObjectURL(url);
    }
    this.url.set(null);
    this.frameUrl.set(null);
    this.blob = null;
    this.failed.set(false);
    this.loading.set(false);
  }
}
