import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';

import { PurchasesService } from '@core/api';

/**
 * Thumbnail of an image: either a stored purchase attachment (fetched with the
 * auth header, shown via an object URL) or a local file not uploaded yet.
 */
@Component({
  selector: 'app-attachment-image',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './attachment-image.component.html',
})
export class AttachmentImageComponent {
  private readonly api = inject(PurchasesService);

  readonly purchaseId = input<string | undefined>();
  readonly attachmentId = input<string | undefined>();
  readonly file = input<File | undefined>();
  readonly alt = input('');
  /** Tailwind size classes of the tile. */
  readonly size = input('w-12 h-12');

  protected readonly src = signal<string | null>(null);

  constructor() {
    effect((onCleanup) => {
      const file = this.file();
      const pid = this.purchaseId();
      const aid = this.attachmentId();
      this.src.set(null);
      let url: string | null = null;
      const show = (blob: Blob) => {
        url = URL.createObjectURL(blob);
        this.src.set(url);
      };
      if (file) {
        show(file);
        onCleanup(() => url && URL.revokeObjectURL(url));
        return;
      }
      if (!pid || !aid) {
        return;
      }
      const sub = this.api.downloadAttachment(pid, aid).subscribe({ next: show, error: () => this.src.set(null) });
      onCleanup(() => {
        sub.unsubscribe();
        if (url) {
          URL.revokeObjectURL(url);
        }
      });
    });
  }
}
