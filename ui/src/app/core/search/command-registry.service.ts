import { computed, inject, Injectable } from '@angular/core';
import { Router } from '@angular/router';
import { TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';

import { PERM } from '@core/admin';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LANGUAGES, LanguageService } from '@core/i18n/language.service';
import { ThemeService } from '@core/theme/theme.service';
import { AmountPrivacyService } from '@shared/money/amount-privacy.service';

import { Command, CommandGroup } from './command';

/**
 * Declarative catalog of every command-palette entry, plus a reactive `visible`
 * view filtered by each command's `when` predicate (permissions, current state).
 *
 * Adding an entry means: register it here (id, group, icon, target/action) and
 * add its `cmd.<id>.label` / `cmd.<id>.keywords` in every i18n file.
 */
@Injectable({ providedIn: 'root' })
export class CommandRegistryService {
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  private readonly theme = inject(ThemeService);
  private readonly language = inject(LanguageService);
  private readonly privacy = inject(AmountPrivacyService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  private readonly all: readonly Command[] = this.build();

  /** Commands the current user may see, recomputed as permissions/state change. */
  readonly visible = computed(() => this.all.filter((c) => !c.when || c.when()));

  private build(): Command[] {
    const go = (path: string) => () => void this.router.navigate([path]);

    const nav = (
      id: string,
      group: CommandGroup,
      icon: string,
      path: string,
      universalKeywords?: string,
      when?: () => boolean,
    ): Command => ({
      id,
      group,
      icon,
      labelKey: `cmd.${id}.label`,
      keywordsKey: `cmd.${id}.keywords`,
      universalKeywords,
      when,
      run: go(path),
    });

    const languages: Command[] = LANGUAGES.map((lang) => ({
      id: `lang-${lang.code}`,
      group: 'actions' as const,
      icon: 'pi pi-language',
      label: lang.label,
      keywordsKey: `cmd.lang.${lang.code}`,
      universalKeywords: `${lang.label} ${lang.code}`,
      when: () => this.language.current() !== lang.code,
      run: () => this.language.use(lang.code),
    }));

    return [
      // Navigation
      nav('dashboard', 'nav', 'pi pi-home', '/app/dashboard'),
      nav('notifications', 'nav', 'pi pi-bell', '/app/notifications'),
      nav('purchases', 'nav', 'pi pi-shopping-bag', '/app/purchases'),
      nav('purchase-new', 'nav', 'pi pi-plus', '/app/purchases/new'),
      nav('notebooks', 'nav', 'pi pi-book', '/app/notebooks', 'notebook carnet projet project pc build'),
      nav('subscriptions', 'nav', 'pi pi-sync', '/app/subscriptions'),
      nav('debts', 'nav', 'pi pi-wallet', '/app/debts', 'debt dette iou'),
      nav('wishlists', 'nav', 'pi pi-heart', '/app/wishlists', 'wishlist'),
      nav('documents', 'nav', 'pi pi-inbox', '/app/documents', 'invoice facture pdf receipt'),
      nav('capture', 'nav', 'pi pi-camera', '/app/capture', 'photo ticket receipt camera scan'),
      nav('household', 'nav', 'pi pi-users', '/app/household', 'family famille foyer partage share'),
      nav('subscription-new', 'nav', 'pi pi-plus', '/app/subscriptions/new'),
      nav('references', 'nav', 'pi pi-tags', '/app/references'),
      nav('analytics', 'nav', 'pi pi-chart-bar', '/app/analytics'),

      // Account & settings
      nav('account', 'settings', 'pi pi-user', '/app/profile/account'),
      nav('security', 'settings', 'pi pi-lock', '/app/profile/security', 'password'),
      nav('sessions', 'settings', 'pi pi-desktop', '/app/profile/sessions'),
      nav('mcp', 'settings', 'pi pi-key', '/app/profile/mcp', 'mcp api token'),
      nav('settings', 'settings', 'pi pi-cog', '/app/settings'),

      // Actions
      {
        id: 'logout',
        group: 'actions',
        icon: 'pi pi-sign-out',
        labelKey: 'cmd.logout.label',
        keywordsKey: 'cmd.logout.keywords',
        run: () =>
          this.auth.logout().subscribe({
            next: () => void this.router.navigate(['/login']),
            error: (err: ApiError) =>
              this.messages.add({
                severity: 'error',
                summary: this.translate.instant('toast.error'),
                detail: apiErrorMessage(this.translate, err),
              }),
          }),
      },
      {
        id: 'theme-light',
        group: 'actions',
        icon: 'pi pi-sun',
        labelKey: 'cmd.theme-light.label',
        keywordsKey: 'cmd.theme-light.keywords',
        when: () => this.theme.preference() !== 'light',
        run: () => this.theme.set('light'),
      },
      {
        id: 'theme-dark',
        group: 'actions',
        icon: 'pi pi-moon',
        labelKey: 'cmd.theme-dark.label',
        keywordsKey: 'cmd.theme-dark.keywords',
        when: () => this.theme.preference() !== 'dark',
        run: () => this.theme.set('dark'),
      },
      {
        id: 'theme-system',
        group: 'actions',
        icon: 'pi pi-desktop',
        labelKey: 'cmd.theme-system.label',
        keywordsKey: 'cmd.theme-system.keywords',
        when: () => this.theme.preference() !== 'system',
        run: () => this.theme.set('system'),
      },
      {
        id: 'amounts-hide',
        group: 'actions',
        icon: 'pi pi-eye-slash',
        labelKey: 'cmd.amounts-hide.label',
        keywordsKey: 'cmd.amounts-hide.keywords',
        when: () => !this.privacy.hideAll(),
        run: () => this.privacy.setHideAll(true),
      },
      {
        id: 'amounts-show',
        group: 'actions',
        icon: 'pi pi-eye',
        labelKey: 'cmd.amounts-show.label',
        keywordsKey: 'cmd.amounts-show.keywords',
        when: () => this.privacy.hideAll(),
        run: () => this.privacy.setHideAll(false),
      },
      ...languages,

      // Administration (permission-gated)
      nav('admin-overview', 'admin', 'pi pi-th-large', '/admin', undefined, () => this.auth.isAdmin()),
      nav('admin-users', 'admin', 'pi pi-users', '/admin/users', undefined, () =>
        this.auth.hasPermission(PERM.users.list),
      ),
      nav('admin-roles', 'admin', 'pi pi-id-card', '/admin/security/roles', undefined, () =>
        this.auth.hasPermission(PERM.roles.list),
      ),
      nav('admin-permissions', 'admin', 'pi pi-shield', '/admin/security/permissions', undefined, () =>
        this.auth.hasPermission(PERM.permissions.list),
      ),
      nav('admin-sso', 'admin', 'pi pi-sign-in', '/admin/sso', undefined, () =>
        this.auth.hasPermission(PERM.settings.read),
      ),
      nav('admin-references', 'admin', 'pi pi-tags', '/admin/references', undefined, () =>
        this.auth.hasPermission(PERM.references.list),
      ),
      nav('admin-audit', 'admin', 'pi pi-history', '/admin/security/audit', undefined, () =>
        this.auth.hasPermission(PERM.audit.read),
      ),
    ];
  }
}
