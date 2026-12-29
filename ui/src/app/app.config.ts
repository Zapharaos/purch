import { InAppHistory } from './shared/utils/back-link.directive';
import { ApplicationConfig, inject, isDevMode, provideAppInitializer, provideZonelessChangeDetection } from '@angular/core';
import { registerLocaleData } from '@angular/common';
import localeFr from '@angular/common/locales/fr';
import localeEn from '@angular/common/locales/en';
import { provideRouter, withComponentInputBinding, withInMemoryScrolling } from '@angular/router';
import { provideHttpClient, withFetch, withInterceptors } from '@angular/common/http';
import { provideAnimationsAsync } from '@angular/platform-browser/animations/async';
import { provideServiceWorker } from '@angular/service-worker';
import { providePrimeNG } from 'primeng/config';
import { ConfirmationService, MessageService } from 'primeng/api';
import { provideTranslateService } from '@ngx-translate/core';
import { provideTranslateHttpLoader } from '@ngx-translate/http-loader';

import { provideApi } from '@core/api';
import { authInterceptor, LocalStorageTokenStorage, TokenStorage } from '@core/auth';
import { AppPreset } from '@core/theme/app-preset';
import { SwUpdateService } from '@core/pwa/sw-update.service';
import { DEFAULT_LANGUAGE } from '@core/i18n/language.service';
import { environment } from '@environments/environment';

import { routes } from './app.routes';

registerLocaleData(localeFr);
registerLocaleData(localeEn);

export const appConfig: ApplicationConfig = {
  providers: [
    provideZonelessChangeDetection(),
    provideRouter(
      routes,
      withComponentInputBinding(),
      withInMemoryScrolling({ scrollPositionRestoration: 'top' }),
    ),
    // Required by PrimeNG overlays (p-select panel, etc.) to size/animate
    // correctly — without it, overlays can render collapsed (0×0).
    provideAnimationsAsync(),
    provideHttpClient(withFetch(), withInterceptors([authInterceptor])),

    // Generated OpenAPI client: base host only, /api/v1 is added per-endpoint.
    provideApi(environment.apiUrl),
    // Swap for InMemoryTokenStorage to trade persistence for reduced XSS exposure.
    { provide: TokenStorage, useClass: LocalStorageTokenStorage },

    providePrimeNG({
      theme: {
        preset: AppPreset,
        options: {
          // Matches the Tailwind dark-mode selector (see tailwind.config.js).
          darkModeSelector: '.dark',
        },
      },
    }),

    provideTranslateService({
      loader: provideTranslateHttpLoader({ prefix: '/assets/i18n/', suffix: '.json' }),
      fallbackLang: DEFAULT_LANGUAGE,
      lang: DEFAULT_LANGUAGE,
    }),

    // Installable PWA (offline shell, home-screen shortcuts). Production builds only:
    // a service worker caching dev bundles would serve stale code while developing.
    provideServiceWorker('ngsw-worker.js', {
      enabled: !isDevMode(),
      registrationStrategy: 'registerWhenStable:30000',
    }),
    // Apply new deployments instead of serving the cached version to new tabs.
    provideAppInitializer(() => inject(SwUpdateService).init()),
    // Start tracking in-app history from the first page (for back links).
    provideAppInitializer(() => void inject(InAppHistory)),

    MessageService,
    ConfirmationService,
  ],
};
