import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Message } from 'primeng/message';

import { copyToClipboard } from '@shared/utils/clipboard';

/** Recovery codes, shown once, with copy and download. */
@Component({
  selector: 'app-recovery-codes',
  imports: [TranslatePipe, ButtonModule, Message],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './recovery-codes.component.html',
})
export class RecoveryCodesComponent {
  private readonly messages = inject(MessageService);
  private readonly translate = inject(TranslateService);

  readonly codes = input.required<string[]>();

  protected copy(): void {
    void copyToClipboard(this.codes().join('\n'), this.messages, this.translate);
  }

  protected download(): void {
    const lines = ['Purch recovery codes', '', ...this.codes(), '', 'Each code can be used once.', ''];
    const url = URL.createObjectURL(new Blob([lines.join('\n')], { type: 'text/plain' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = 'purch-recovery-codes.txt';
    link.click();
    URL.revokeObjectURL(url);
  }
}
