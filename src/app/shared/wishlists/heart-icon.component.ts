import { ChangeDetectionStrategy, Component } from '@angular/core';

let nextId = 0;

/**
 * "Glass" heart marking a favourite item. Coloured with `currentColor`; ids
 * are unique per instance so several hearts can live on the same page.
 */
@Component({
  selector: 'app-heart-icon',
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './heart-icon.component.html',
  host: { class: 'inline-block w-5 h-5 shrink-0', 'aria-hidden': 'true' },
})
export class HeartIconComponent {
  protected readonly id = `heart-glass-${++nextId}`;
  protected readonly path =
    'M9.172 17.672L3.8 12.3C1.95 10.477 1.927 7.5 3.75 5.65C5.573 3.8 8.55 3.777 10.4 5.6L11.2 6.4A1.131 1.131 0 0 0 12.8 6.4L13.6 5.6C15.45 3.777 18.427 3.8 20.25 5.65C22.073 7.5 22.05 10.477 20.2 12.3L14.828 17.672A4 4 0 0 1 9.172 17.672Z';
}
