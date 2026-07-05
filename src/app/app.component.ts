import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { Toast } from 'primeng/toast';
import { ConfirmDialog } from 'primeng/confirmdialog';

import { LanguageService } from '@core/i18n/language.service';
import { ThemeService } from '@core/theme/theme.service';

@Component({
  selector: 'app-root',
  imports: [RouterOutlet, Toast, ConfirmDialog],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <p-toast />
    <p-confirmdialog />
    <router-outlet />
  `,
})
export class AppComponent {
  private readonly language = inject(LanguageService);
  private readonly theme = inject(ThemeService);

  constructor() {
    // Apply the persisted language and theme as early as possible.
    this.language.init();
    this.theme.init();
  }
}
