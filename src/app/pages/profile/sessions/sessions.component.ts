import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { Router } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { ProgressSpinner } from 'primeng/progressspinner';

import { UsersUserSession } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LanguageService } from '@core/i18n/language.service';
import { WorldMapComponent } from '@shared/components/world-map/world-map.component';
import { countryName, flagUrl } from '@shared/utils/country';
import { parseUserAgent } from '@shared/utils/user-agent';

interface SessionView {
  jti: string;
  isCurrent: boolean;
  flag: string | null;
  country: string;
  device: string;
  lastSeenAt?: string;
}

@Component({
  selector: 'app-profile-sessions',
  imports: [DatePipe, TranslatePipe, ButtonModule, ProgressSpinner, WorldMapComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="flex flex-col gap-6">
      <section
        class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
        <div class="flex flex-col gap-0.5 mb-6">
          <h2 class="text-base font-semibold m-0">{{ 'sessions.title' | translate }}</h2>
          <p class="text-xs text-surface-500 dark:text-surface-400 m-0">
            {{ 'sessions.subtitle' | translate }}
          </p>
        </div>

        @if (loading()) {
          <div class="flex justify-center py-10">
            <p-progressspinner strokeWidth="4" [style]="{ width: '2.25rem', height: '2.25rem' }" />
          </div>
        } @else {
          @if (countries().length) {
            <div class="mb-7">
              <app-world-map [countries]="countries()" [lang]="lang()" />
            </div>
          }

          <ul class="flex flex-col divide-y divide-surface-200 dark:divide-surface-800">
            @for (s of view(); track s.jti) {
              <li class="flex items-center gap-4 py-4 first:pt-0 last:pb-0">
                @if (s.flag) {
                  <img
                    [src]="s.flag"
                    [alt]="s.country"
                    width="28"
                    height="21"
                    class="rounded-sm shadow-sm shrink-0" />
                } @else {
                  <span
                    class="inline-flex items-center justify-center w-7 h-6 rounded-sm bg-surface-200 dark:bg-surface-700 text-surface-500 shrink-0">
                    <i class="pi pi-globe text-xs"></i>
                  </span>
                }

                <div class="flex flex-col min-w-0 flex-1">
                  <div class="flex items-center gap-2">
                    <span class="text-sm font-medium truncate">{{ s.country }}</span>
                    @if (s.isCurrent) {
                      <span
                        class="px-2 py-0.5 rounded-full text-[11px] font-medium bg-green-100 dark:bg-green-500/15 text-green-700 dark:text-green-400">
                        {{ 'sessions.current' | translate }}
                      </span>
                    }
                  </div>
                  <span class="text-xs text-surface-500 dark:text-surface-400 truncate">
                    {{ s.device }}
                    @if (s.lastSeenAt) {
                      · {{ s.lastSeenAt | date: 'short' }}
                    }
                  </span>
                </div>

                @if (s.isCurrent) {
                  <p-button
                    size="small"
                    severity="secondary"
                    [text]="true"
                    icon="pi pi-sign-out"
                    [label]="'sessions.logoutCurrent' | translate"
                    [loading]="loggingOut()"
                    (onClick)="logoutCurrent()" />
                } @else {
                  <p-button
                    size="small"
                    severity="danger"
                    [text]="true"
                    icon="pi pi-times"
                    [label]="'sessions.revoke' | translate"
                    [loading]="revoking() === s.jti"
                    (onClick)="revoke(s.jti)" />
                }
              </li>
            } @empty {
              <li class="py-8 text-center text-sm text-surface-500">
                {{ 'sessions.empty' | translate }}
              </li>
            }
          </ul>
        }
      </section>
    </div>
  `,
})
export class ProfileSessionsComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly language = inject(LanguageService);

  protected readonly lang = this.language.current;
  private readonly sessions = signal<UsersUserSession[]>([]);
  protected readonly loading = signal(false);
  protected readonly revoking = signal<string | null>(null);
  protected readonly loggingOut = signal(false);

  protected readonly countries = computed(() =>
    this.sessions()
      .map((s) => s.countryCode)
      .filter((c): c is string => !!c),
  );

  protected readonly view = computed<SessionView[]>(() => {
    const unknown = this.translate.instant('sessions.unknown');
    return this.sessions().map((s) => {
      const { browser, os } = parseUserAgent(s.userAgent);
      const device = [browser, os].filter(Boolean).join(' · ') || unknown;
      return {
        jti: s.jti ?? '',
        isCurrent: !!s.isCurrent,
        flag: flagUrl(s.countryCode),
        country: countryName(s.countryCode, this.lang()) || unknown,
        device,
        lastSeenAt: s.lastSeenAt,
      };
    });
  });

  ngOnInit(): void {
    this.load();
  }

  protected revoke(jti: string): void {
    if (this.revoking()) {
      return;
    }
    this.revoking.set(jti);
    this.auth.revokeSession(jti).subscribe({
      next: () => {
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('sessions.revoked'),
        });
        this.revoking.set(null);
        this.load();
      },
      error: (err: ApiError) => {
        this.revoking.set(null);
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail: apiErrorMessage(this.translate, err),
        });
      },
    });
  }

  protected logoutCurrent(): void {
    if (this.loggingOut()) {
      return;
    }
    this.loggingOut.set(true);
    this.auth.logout().subscribe({
      next: () => this.afterLogout(),
      error: () => this.afterLogout(),
    });
  }

  private load(): void {
    this.loading.set(true);
    this.auth.listSessions().subscribe({
      next: (sessions) => {
        this.sessions.set(sessions);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
  }

  private afterLogout(): void {
    this.messages.add({
      severity: 'info',
      summary: this.translate.instant('toast.info'),
      detail: this.translate.instant('shell.loggedOut'),
    });
    void this.router.navigateByUrl('/login');
  }
}
