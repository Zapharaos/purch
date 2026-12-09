import { ChangeDetectionStrategy, Component, input } from '@angular/core';

import { AttachmentImageComponent } from '@shared/components/attachment-image/attachment-image.component';
import { MoneyFormItem } from './money-forms';

/** An article targeted by a refund / resale / debt: thumbnail, name and quantity. */
@Component({
  selector: 'app-money-item-ref',
  imports: [AttachmentImageComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './money-item-ref.component.html',
})
export class MoneyItemRefComponent {
  readonly item = input<MoneyFormItem | undefined>();
  /** Units concerned (shown as "2 ×" when set). */
  readonly quantity = input<number | null | undefined>();
}
