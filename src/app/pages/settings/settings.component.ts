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
  template: `
    <div class="flex flex-col gap-8">
      <header class="flex flex-col gap-1">
        <h1 class="text-xl font-semibold tracking-tight m-0">{{ 'settings.title' | translate }}</h1>
        <p class="text-sm text-surface-500 dark:text-surface-400 m-0">
          {{ 'settings.subtitle' | translate }}
        </p>
      </header>

      <section
        class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 divide-y divide-surface-200 dark:divide-surface-800">
        <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4 p-5 sm:p-6">
          <div class="flex flex-col gap-0.5">
            <span class="text-sm font-medium">{{ 'settings.theme' | translate }}</span>
            <span class="text-xs text-surface-500 dark:text-surface-400">
              {{ 'settings.themeDesc' | translate }}
            </span>
          </div>
          <div
            class="inline-flex p-1 rounded-lg bg-surface-100 dark:bg-surface-800 self-start sm:self-auto">
            @for (opt of themeOptions; track opt.value) {
              <button
                type="button"
                (click)="theme.set(opt.value)"
                [attr.aria-pressed]="theme.preference() === opt.value"
                class="flex items-center gap-2 px-3 h-9 rounded-md text-xs font-medium transition-colors"
                [class]="
                  theme.preference() === opt.value
                    ? 'bg-surface-0 dark:bg-surface-700 text-surface-900 dark:text-surface-0 shadow-sm'
                    : 'text-surface-500 dark:text-surface-400 hover:text-surface-700 dark:hover:text-surface-200'
                ">
                <i [class]="opt.icon"></i>
                <span>{{ opt.labelKey | translate }}</span>
              </button>
            }
          </div>
        </div>

        <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4 p-5 sm:p-6">
          <div class="flex flex-col gap-0.5">
            <span class="text-sm font-medium">{{ 'settings.language' | translate }}</span>
            <span class="text-xs text-surface-500 dark:text-surface-400">
              {{ 'settings.languageDesc' | translate }}
            </span>
          </div>
          <div class="w-full sm:w-48">
            <app-language-selector />
          </div>
        </div>
      </section>
    </div>
  `,
})
export class SettingsComponent {
  protected readonly theme = inject(ThemeService);
  protected readonly themeOptions = THEME_OPTIONS;
}
