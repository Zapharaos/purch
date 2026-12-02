import { ChangeDetectionStrategy, Component, input, model } from '@angular/core';

/**
 * A titled block of a form. Collapsible blocks fold secondary fields away and
 * show a one-line summary of what they hold while folded.
 */
@Component({
  selector: 'app-form-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './form-block.component.html',
})
export class FormBlockComponent {
  /** Already translated title. */
  readonly heading = input.required<string>();
  /** PrimeIcons class, e.g. `pi-shopping-bag`. */
  readonly icon = input<string>('');
  readonly collapsible = input(false);
  readonly open = model(true);
  /** Shown next to the title while folded (e.g. "Retour jusqu'au 16/12"). */
  readonly summary = input<string>('');
  /** Grid classes of the body. */
  readonly bodyClass = input('grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4');

  protected toggle(): void {
    if (this.collapsible()) {
      this.open.update((o) => !o);
    }
  }
}
