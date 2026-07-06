import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { TranslatePipe } from '@ngx-translate/core';

import { ThemePreference, ThemeService } from '@core/theme/theme.service';
import { LanguageSelectorComponent } from '@shared/components/language-selector/language-selector.component';

interface ThemeOption {
  value: ThemePreference;
  icon: string;
  labelKey: string;
}

const THEME_OPTIONS: readonly ThemeOption[] = [
  { value: 'light', icon: 'pi pi-sun', labelKey: 'settings.themeLight' },
  { value: 'dark', icon: 'pi pi-moon', labelKey: 'settings.themeDark' },
  { value: 'system', icon: 'pi pi-desktop', labelKey: 'settings.themeSystem' },
];

@Component({
  selector: 'app-settings',
  imports: [TranslatePipe, LanguageSelectorComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './settings.component.html',
})
export class SettingsComponent {
  protected readonly theme = inject(ThemeService);
  protected readonly themeOptions = THEME_OPTIONS;
}
