import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Select } from 'primeng/select';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';

import { LanguageService } from '@core/i18n/language.service';

@Component({
  selector: 'app-language-selector',
  imports: [FormsModule, Select, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <p-select
      [options]="language.languages"
      [ngModel]="language.current()"
      (ngModelChange)="language.use($event)"
      optionLabel="label"
      optionValue="code"
      [ariaLabel]="'common.language' | translate"
      appendTo="body"
      styleClass="w-full" />
  `,
})
export class LanguageSelectorComponent {
  protected readonly language = inject(LanguageService);
  // TranslateService injected so the pipe re-evaluates the aria label on switch.
  protected readonly translate = inject(TranslateService);
}
