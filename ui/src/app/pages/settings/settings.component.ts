import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { Select } from 'primeng/select';
import { ToggleSwitch } from 'primeng/toggleswitch';

import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { DATE_FORMAT_OPTIONS, DateFormatService } from '@core/i18n/date-format.service';
import { LanguageService } from '@core/i18n/language.service';
import { ThemePreference, ThemeService } from '@core/theme/theme.service';
import { LanguageSelectorComponent } from '@shared/components/language-selector/language-selector.component';
import { BASE_CURRENCIES, currencyLabel } from '@shared/money/currencies';
import { localeForLang } from '@shared/money/money';
import { AmountPrivacyService } from '@shared/money/amount-privacy.service';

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
  imports: [FormsModule, TranslatePipe, Select, ToggleSwitch, LanguageSelectorComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './settings.component.html',
})
export class SettingsComponent {
  private readonly auth = inject(AuthService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly lang = inject(LanguageService).current;

  protected readonly theme = inject(ThemeService);
  protected readonly privacy = inject(AmountPrivacyService);
  protected readonly themeOptions = THEME_OPTIONS;

  protected readonly savingCurrency = signal(false);
  protected readonly baseCurrency = computed(() => this.auth.currentUser()?.baseCurrency || 'EUR');
  protected readonly currencyOptions = computed(() => {
    const locale = localeForLang(this.lang());
    return BASE_CURRENCIES.map((code) => ({ value: code, label: currencyLabel(code, locale) }));
  });

  /**
   * Save the analytics base currency. The self-update endpoint replaces the whole
   * profile, so the current identity fields are sent back unchanged.
   */
  protected setBaseCurrency(code: string): void {
    const user = this.auth.currentUser();
    if (!user || !code || code === this.baseCurrency() || this.savingCurrency()) {
      return;
    }
    this.savingCurrency.set(true);
    this.auth
      .updateProfile({
        email: user.email,
        firstName: user.firstName,
        lastName: user.lastName,
        baseCurrency: code,
      })
      .subscribe({
        next: () => {
          this.savingCurrency.set(false);
          this.messages.add({
            severity: 'success',
            summary: this.translate.instant('toast.success'),
            detail: this.translate.instant('settings.baseCurrencySaved', { currency: code }),
          });
        },
        error: (err: ApiError) => {
          this.savingCurrency.set(false);
          this.messages.add({
            severity: 'error',
            summary: this.translate.instant('toast.error'),
            detail: apiErrorMessage(this.translate, err),
          });
        },
      });
  }
}
