import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';

import { NotebooksService } from '@core/api';
import { NOTEBOOK_DEFAULT_COLOR } from '@shared/notebooks/notebook-totals';

/** Minimal notebook shape needed to draw its cover. */
export interface NotebookCoverSource {
  id?: string;
  color?: string;
  hasImage?: boolean;
  updatedAt?: string;
}

/**
 * Cover tile of a notebook: its uploaded image (fetched with the auth header)
 * or, by default, a book icon tinted with the notebook color.
 */
@Component({
  selector: 'app-notebook-cover',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notebook-cover.component.html',
})
export class NotebookCoverComponent {
  private readonly api = inject(NotebooksService);

  readonly notebook = input<NotebookCoverSource | null | undefined>(null);
  /** Local file previewed before upload (form dialog). */
  readonly file = input<File | null | undefined>(null);
  /** Tailwind size classes of the tile. */
  readonly size = input('w-9 h-9');

  protected readonly src = signal<string | null>(null);
  protected readonly defaultColor = NOTEBOOK_DEFAULT_COLOR;

  constructor() {
    effect((onCleanup) => {
      const file = this.file();
      const nb = this.notebook();
      // updatedAt is read so a replaced image is fetched again.
      const version = nb?.updatedAt;
      void version;
      this.src.set(null);
      let url: string | null = null;
      const show = (blob: Blob) => {
        url = URL.createObjectURL(blob);
        this.src.set(url);
      };
      const revoke = () => url && URL.revokeObjectURL(url);
      if (file) {
        show(file);
        onCleanup(revoke);
        return;
      }
      if (!nb?.id || !nb.hasImage) {
        return;
      }
      const sub = this.api.getNotebookImage(nb.id).subscribe({ next: show, error: () => this.src.set(null) });
      onCleanup(() => {
        sub.unsubscribe();
        revoke();
      });
    });
  }
}
