import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal } from '@angular/core';

import { NotebooksService } from '@core/api';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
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
 * or, by default, a book icon tinted with the notebook color. An SVG cover is
 * drawn as a mask filled with the notebook color, so it follows that color.
 */
@Component({
  selector: 'app-notebook-cover',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notebook-cover.component.html',
})
export class NotebookCoverComponent {
  private readonly api = inject(NotebooksService);
  private readonly store = inject(NotebookStore);

  readonly notebook = input<NotebookCoverSource | null | undefined>(null);
  /** Alternative to `notebook`: looked up in the notebook store. */
  readonly notebookId = input<string | null | undefined>(null);
  /** Local file previewed before upload (form dialog). */
  readonly file = input<File | null | undefined>(null);
  /** Tailwind size classes of the tile. */
  readonly size = input('w-9 h-9');
  /** Size class of the fallback book icon. */
  readonly iconClass = input('text-sm');
  /** Rounded tile (default) or plain icon-sized mark (chips). */
  readonly rounded = input('rounded-lg');

  protected readonly src = signal<string | null>(null);
  protected readonly isSvg = signal(false);

  protected readonly source = computed<NotebookCoverSource | null>(() => {
    const nb = this.notebook();
    if (nb) {
      return nb;
    }
    const id = this.notebookId();
    return id ? (this.store.notebooks().find((n) => n.id === id) ?? { id }) : null;
  });
  protected readonly color = computed(() => this.source()?.color || NOTEBOOK_DEFAULT_COLOR);
  protected readonly mask = computed(() => {
    const s = this.src();
    return s ? `url("${s}") center / contain no-repeat` : '';
  });

  constructor() {
    if (!this.store.loaded()) {
      this.store.load();
    }
    effect((onCleanup) => {
      const file = this.file();
      const nb = this.source();
      // updatedAt is read so a replaced image is fetched again.
      void nb?.updatedAt;
      this.src.set(null);
      let url: string | null = null;
      const show = (blob: Blob) => {
        url = URL.createObjectURL(blob);
        this.isSvg.set(blob.type === 'image/svg+xml');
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
