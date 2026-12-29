import { TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';

/** Copies a text and says so. The clipboard does not exist on a page served over plain http. */
export async function copyToClipboard(
  text: string,
  messages: MessageService,
  translate: TranslateService,
): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
    messages.add({
      severity: 'success',
      summary: translate.instant('toast.success'),
      detail: translate.instant('profile.twoFactor.messages.copied'),
    });
  } catch {
    messages.add({
      severity: 'error',
      summary: translate.instant('toast.error'),
      detail: translate.instant('profile.twoFactor.messages.copyFailed'),
    });
  }
}
