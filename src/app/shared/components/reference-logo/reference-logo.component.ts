import { ChangeDetectionStrategy, Component, DestroyRef, effect, inject, input, signal } from '@angular/core';

import { ReferencesService } from '@core/api';
import { SharedReferenceKind } from '@shared/vocab/vocab';

/**
 * Logo tile of a shared reference. The logo endpoint needs the Bearer token, so a
 * plain `<img src>` cannot load it: the bytes are fetched through the API client
 * (auth interceptor) and shown via an object URL. Falls back to the name's initial
 * when there is no logo or it fails to load.
 */
@Component({
  selector: 'app-reference-logo',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './reference-logo.component.html',
})
export class ReferenceLogoComponent {
  private readonly api = inject(ReferencesService);

  readonly kind = input.required<SharedReferenceKind>();
  readonly refId = input<string | undefined>();
  readonly name = input<string | undefined>();
  readonly hasLogo = input<boolean | undefined>(false);
  /** Changes whenever the logo is replaced, to force a reload. */
  readonly version = input<string | number | undefined>();

  protected readonly src = signal<string | null>(null);
  private objectUrl: string | null = null;

  constructor() {
    effect((onCleanup) => {
      const id = this.refId();
      const kind = this.kind();
      this.version();
      this.release();
      if (!id || !this.hasLogo()) {
        return;
      }
      const sub = this.api.getSharedReferenceLogo(kind, id).subscribe({
        next: (blob) => {
          this.objectUrl = URL.createObjectURL(blob);
          this.src.set(this.objectUrl);
        },
        error: () => this.src.set(null),
      });
      onCleanup(() => sub.unsubscribe());
    });
    inject(DestroyRef).onDestroy(() => this.release());
  }

  protected initial(): string {
    return (this.name()?.[0] ?? '?').toUpperCase();
  }

  private release(): void {
    if (this.objectUrl) {
      URL.revokeObjectURL(this.objectUrl);
      this.objectUrl = null;
    }
    this.src.set(null);
  }
}
