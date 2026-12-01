import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';

import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { ReferenceStore } from '@shared/references/reference-store.service';

/**
 * Logo of a purchase / subscription: the brand logo, falling back to the platform logo,
 * then to the initial placeholder of `app-reference-logo`. Uses the ReferenceStore
 * (hasLogo / updatedAt) so no request is made when there is no logo.
 */
@Component({
  selector: 'app-purchase-logo',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReferenceLogoComponent],
  templateUrl: './purchase-logo.component.html',
})
export class PurchaseLogoComponent {
  private readonly refs = inject(ReferenceStore);

  readonly brandId = input<string | undefined>();
  readonly platformId = input<string | undefined>();
  /** Fallback name for the initial when neither reference is known. */
  readonly label = input<string | undefined>();
  readonly size = input<'xs' | 'sm' | 'md'>('sm');

  constructor() {
    this.refs.load();
  }

  protected readonly logo = computed(() => {
    const brand = this.brandId() ? this.refs.brands().find((b) => b.id === this.brandId()) : undefined;
    const platform = this.platformId() ? this.refs.platforms().find((p) => p.id === this.platformId()) : undefined;
    if (brand?.hasLogo) {
      return { kind: 'brand' as const, ref: brand };
    }
    if (platform?.hasLogo) {
      return { kind: 'platform' as const, ref: platform };
    }
    const ref = brand ?? platform;
    return { kind: brand ? ('brand' as const) : ('platform' as const), ref };
  });
}
