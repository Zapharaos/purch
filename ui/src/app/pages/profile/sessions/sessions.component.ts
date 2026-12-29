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
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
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
  imports: [LocalDatePipe, TranslatePipe, ButtonModule, ProgressSpinner, WorldMapComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './sessions.component.html',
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
      error: (err: ApiError) => {
        this.loggingOut.set(false);
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail: apiErrorMessage(this.translate, err),
        });
      },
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
