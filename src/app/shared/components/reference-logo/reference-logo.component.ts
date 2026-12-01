import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';
import { Observable, shareReplay, map } from 'rxjs';

import { ReferencesService } from '@core/api';
import { SharedReferenceKind } from '@shared/vocab/vocab';

/**
 * Logo tile of a shared reference. The logo endpoint needs the Bearer token, so a
 * plain `<img src>` cannot load it: the bytes are fetched through the API client
 * (auth interceptor) and shown via an object URL. Falls back to the name's initial
 * when there is no logo or it fails to load.
 */
/** Object URLs shared by every logo tile (key: kind/id/version), kept for the session. */
const logoCache = new Map<string, Observable<string>>();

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

  /** xs (16px, inline in fields), sm (20px, dropdown options), md (32px, lists). */
  readonly size = input<'xs' | 'sm' | 'md'>('md');

  protected readonly src = signal<string | null>(null);
  constructor() {
    effect((onCleanup) => {
      const id = this.refId();
      const kind = this.kind();
      const version = this.version();
      this.src.set(null);
      if (!id || !this.hasLogo()) {
        return;
      }
      const key = `${kind}/${id}/${version ?? ''}`;
      let url$ = logoCache.get(key);
      if (!url$) {
        url$ = this.api.getSharedReferenceLogo(kind, id).pipe(
          map((blob) => URL.createObjectURL(blob)),
          shareReplay(1),
        );
        logoCache.set(key, url$);
      }
      const sub = url$.subscribe({
        next: (url) => this.src.set(url),
        error: () => {
          logoCache.delete(key);
          this.src.set(null);
        },
      });
      onCleanup(() => sub.unsubscribe());
    });
  }

  protected initial(): string {
    return (this.name()?.[0] ?? '?').toUpperCase();
  }
}
