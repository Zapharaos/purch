import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { DateFormatService } from '@core/i18n/date-format.service';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { DatePicker } from 'primeng/datepicker';
import { InputText } from 'primeng/inputtext';
import { MultiSelect } from 'primeng/multiselect';
import { Paginator, PaginatorState } from 'primeng/paginator';
import { ProgressSpinner } from 'primeng/progressspinner';
import { Select } from 'primeng/select';
import { TableModule } from 'primeng/table';
import { Tag } from 'primeng/tag';

import {
  EventsAuthEvent,
  EventsEventType,
  EventsLoginCountryStats,
  EventsSuspiciousLoginRecord,
  McptokensUserAction,
  UsersUser,
} from '@core/api';
import { AdminApiService, AuditFilter, PERM } from '@core/admin';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LanguageService } from '@core/i18n/language.service';
import { WorldMapComponent } from '@shared/components/world-map/world-map.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { countryName, flagUrl } from '@shared/utils/country';
import { parseUserAgent } from '@shared/utils/user-agent';

import { SecurityTabsComponent } from './security-tabs.component';

type AuditView = 'suspicious' | 'history' | 'countries' | 'assistants';
type TagSeverity = 'success' | 'info' | 'warn' | 'danger' | 'secondary';

const VIEWS: readonly AuditView[] = ['suspicious', 'history', 'countries', 'assistants'];
const VIEW_ICONS: Record<AuditView, string> = {
  suspicious: 'pi pi-exclamation-triangle',
  history: 'pi pi-history',
  countries: 'pi pi-globe',
  assistants: 'pi pi-sparkles',
};
const PAGE_SIZE = 20;

/** Color of the events that stand out in the history. */
const EVENT_SEVERITY: Partial<Record<EventsEventType, TagSeverity>> = {
  login_success: 'success',
  login_failure: 'warn',
  login_suspicious: 'danger',
  two_factor_disabled: 'warn',
  user_delete: 'warn',
  user_block: 'warn',
};

interface UserOption {
  id: string;
  label: string;
}

/**
 * Security audit trail (admin.audit.read): suspicious logins across all users,
 * the history of every account and administration change (or of one user), login statistics by country
 * (global or scoped to the selected user), and the changes made by AI assistants. Deep-linkable via `?view=` and
 * `?userId=` (used by the admin user detail page).
 */
@Component({
  selector: 'app-admin-audit',
  imports: [
    LocalDatePipe,
    FormsModule,
    RouterLink,
    TranslatePipe,
    ButtonModule,
    DatePicker,
    InputText,
    MultiSelect,
    Paginator,
    ProgressSpinner,
    Select,
    TableModule,
    Tag,
    WorldMapComponent,
    SecurityTabsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './audit.component.html',
})
export class AuditComponent implements OnInit {
  protected readonly dateFormat = inject(DateFormatService);
  private readonly api = inject(AdminApiService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  protected readonly lang = inject(LanguageService).current;

  /** `?view=` query param (initial sub-view). */
  readonly view = input<string>();
  /** `?userId=` query param (initial user for the history / country scope). */
  readonly userId = input<string>();

  protected readonly views = VIEWS;
  protected readonly viewIcons = VIEW_ICONS;
  protected readonly pageSize = PAGE_SIZE;
  protected readonly canListUsers = this.auth.hasPermission(PERM.users.list);
  protected readonly activeView = signal<AuditView>('suspicious');

  protected readonly eventTypeOptions = computed(() => {
    this.lang(); // re-label on language change
    return Object.values(EventsEventType).map((value) => ({
      value,
      label: this.translate.instant(`admin.audit.types.${value}`),
    }));
  });

  protected readonly statusOptions = computed(() => {
    this.lang(); // re-label on language change
    return Object.values(EventsAuthEvent.StatusEnum).map((value) => ({
      value,
      label: this.translate.instant(`admin.audit.status.${value}`),
    }));
  });

  // ── User picker (shared by the history and the country scope) ─────────────
  protected readonly userOptions = signal<UserOption[]>([]);
  protected readonly selectedUserId = signal<string | null>(null);
  protected readonly selectedUserLabel = computed(
    () => this.userOptions().find((u) => u.id === this.selectedUserId())?.label ?? '',
  );

  // ── Suspicious logins ─────────────────────────────────────────────────────
  protected readonly suspFrom = signal<Date | null>(null);
  protected readonly suspTo = signal<Date | null>(null);
  protected readonly suspPage = signal(1);
  protected readonly suspItems = signal<EventsSuspiciousLoginRecord[]>([]);
  protected readonly suspTotal = signal(0);
  protected readonly suspLoading = signal(false);

  // ── History ───────────────────────────────────────────────────────────────
  protected readonly evSearch = signal('');
  protected readonly evStatus = signal<EventsAuthEvent.StatusEnum | null>(null);
  protected readonly evFrom = signal<Date | null>(null);
  protected readonly evTo = signal<Date | null>(null);
  protected readonly evTypes = signal<string[]>([]);
  protected readonly evPage = signal(1);
  protected readonly evItems = signal<EventsAuthEvent[]>([]);
  protected readonly evTotal = signal(0);
  protected readonly evLoading = signal(false);

  // ── Country stats ─────────────────────────────────────────────────────────
  protected readonly countryScopeUser = signal(false);
  protected readonly countries = signal<EventsLoginCountryStats[]>([]);
  protected readonly countriesLoading = signal(false);
  protected readonly countryCodes = computed(() =>
    this.countries()
      .map((c) => c.countryCode ?? '')
      .filter((c) => !!c),
  );
  protected readonly maxCountryCount = computed(() =>
    Math.max(1, ...this.countries().map((c) => c.count ?? 0)),
  );
  protected readonly totals = computed(() =>
    this.countries().reduce<{ count: number; suspicious: number }>(
      (acc, c) => ({ count: acc.count + (c.count ?? 0), suspicious: acc.suspicious + (c.suspiciousCount ?? 0) }),
      { count: 0, suspicious: 0 },
    ),
  );

  // ── AI assistants ─────────────────────────────────────────────────────────
  protected readonly asSearch = signal('');
  protected readonly asFrom = signal<Date | null>(null);
  protected readonly asTo = signal<Date | null>(null);
  protected readonly asPage = signal(1);
  protected readonly asItems = signal<McptokensUserAction[]>([]);
  protected readonly asTotal = signal(0);
  protected readonly asLoading = signal(false);

  /** Which views already fetched their data (each loads lazily on first display). */
  private readonly loaded = new Set<AuditView>();

  ngOnInit(): void {
    const view = this.view();
    if (view && (VIEWS as readonly string[]).includes(view)) {
      this.activeView.set(view as AuditView);
    }
    const userId = this.userId();
    if (userId) {
      this.selectedUserId.set(userId);
      // A deep link to the country view with a user scopes the stats to that user.
      this.countryScopeUser.set(view === 'countries');
      // Make sure the deep-linked user has a label even without users.list.
      this.api.getUser(userId).subscribe({
        next: (u) => this.mergeUserOptions([u]),
        error: () => undefined,
      });
    }
    if (this.canListUsers) {
      this.api.listUsers().subscribe({
        next: (users) => this.mergeUserOptions(users),
        error: (err: ApiError) => this.error(err),
      });
    }
    this.ensureLoaded(this.activeView());
  }

  protected selectView(view: AuditView): void {
    this.activeView.set(view);
    this.ensureLoaded(view);
    this.syncUrl();
  }

  // ── Suspicious logins ─────────────────────────────────────────────────────
  protected onSuspFilter(): void {
    this.suspPage.set(1);
    this.loadSuspicious();
  }

  protected onSuspPage(state: PaginatorState): void {
    this.suspPage.set((state.page ?? 0) + 1);
    this.loadSuspicious();
  }

  /** Jump from a suspicious login to the full history of the flagged user. */
  protected openUserHistory(userId: string | undefined): void {
    if (!userId) {
      return;
    }
    this.selectedUserId.set(userId);
    this.evPage.set(1);
    this.loaded.delete('history');
    this.selectView('history');
  }

  // ── History ───────────────────────────────────────────────────────────────
  protected onUserChange(userId: string | null): void {
    this.selectedUserId.set(userId);
    this.evPage.set(1);
    this.loadEvents();
    // The country view, if scoped to the previous user, must be refreshed.
    if (this.countryScopeUser()) {
      this.countryScopeUser.set(!!userId);
      this.loaded.delete('countries');
    }
    this.syncUrl();
  }

  protected onEvFilter(): void {
    this.evPage.set(1);
    this.loadEvents();
  }

  protected onEvPage(state: PaginatorState): void {
    this.evPage.set((state.page ?? 0) + 1);
    this.loadEvents();
  }

  // ── Country stats ─────────────────────────────────────────────────────────
  protected setCountryScope(user: boolean): void {
    this.countryScopeUser.set(user && !!this.selectedUserId());
    this.loadCountries();
  }

  // ── AI assistants ─────────────────────────────────────────────────────────
  protected onAsFilter(): void {
    this.asPage.set(1);
    this.loadAssistants();
  }

  protected onAsPage(state: PaginatorState): void {
    this.asPage.set((state.page ?? 0) + 1);
    this.loadAssistants();
  }

  // ── Formatting helpers ────────────────────────────────────────────────────
  protected flag(code: string | undefined): string | null {
    return flagUrl(code, '20x15');
  }

  protected country(code: string | undefined): string {
    return countryName(code, this.lang()) || this.translate.instant('admin.users.unknown');
  }

  protected device(ua: string | undefined): string {
    const { browser, os } = parseUserAgent(ua);
    return [browser, os].filter(Boolean).join(' · ') || this.translate.instant('admin.users.unknown');
  }

  protected userName(r: EventsSuspiciousLoginRecord): string {
    return `${r.userFirstName ?? ''} ${r.userLastName ?? ''}`.trim() || (r.userEmail ?? '');
  }

  protected severity(type: EventsEventType | undefined): TagSeverity {
    return (type && EVENT_SEVERITY[type]) || 'secondary';
  }

  /** A refused or failed action, whose label alone would read as done. "Failed login" already says so. */
  protected failed(e: EventsAuthEvent): boolean {
    return e.status === 'failure' && e.eventType !== 'login_failure';
  }

  protected share(count: number | undefined): number {
    return Math.round(((count ?? 0) / this.maxCountryCount()) * 100);
  }

  // ── Loading ───────────────────────────────────────────────────────────────
  private ensureLoaded(view: AuditView): void {
    if (this.loaded.has(view)) {
      return;
    }
    this.loaded.add(view);
    switch (view) {
      case 'suspicious':
        this.loadSuspicious();
        break;
      case 'history':
        this.loadEvents();
        break;
      case 'countries':
        this.loadCountries();
        break;
      case 'assistants':
        this.loadAssistants();
        break;
    }
  }

  private loadSuspicious(): void {
    this.suspLoading.set(true);
    this.api.listSuspiciousLogins(this.filter(this.suspFrom(), this.suspTo(), this.suspPage())).subscribe({
      next: (res) => {
        this.suspItems.set(res.items ?? []);
        this.suspTotal.set(res.total ?? 0);
        this.suspLoading.set(false);
      },
      error: (err: ApiError) => {
        this.suspLoading.set(false);
        this.error(err);
      },
    });
  }

  private loadEvents(): void {
    this.evLoading.set(true);
    this.api
      .listAuthEvents({
        ...this.filter(this.evFrom(), this.evTo(), this.evPage()),
        userId: this.selectedUserId() ?? undefined,
        types: this.evTypes(),
        status: this.evStatus() ?? undefined,
        search: this.evSearch() || undefined,
      })
      .subscribe({
        next: (res) => {
          this.evItems.set(res.items ?? []);
          this.evTotal.set(res.total ?? 0);
          this.evLoading.set(false);
        },
        error: (err: ApiError) => {
          this.evLoading.set(false);
          this.error(err);
        },
      });
  }

  private loadCountries(): void {
    const scope = this.countryScopeUser() ? (this.selectedUserId() ?? undefined) : undefined;
    this.countriesLoading.set(true);
    this.api.loginCountryStats(scope).subscribe({
      next: (stats) => {
        this.countries.set([...stats].sort((a, b) => (b.count ?? 0) - (a.count ?? 0)));
        this.countriesLoading.set(false);
      },
      error: (err: ApiError) => {
        this.countriesLoading.set(false);
        this.error(err);
      },
    });
  }

  private loadAssistants(): void {
    this.asLoading.set(true);
    this.api
      .listAssistantChanges({
        ...this.filter(this.asFrom(), this.asTo(), this.asPage()),
        search: this.asSearch() || undefined,
      })
      .subscribe({
        next: (res) => {
          this.asItems.set(res.items ?? []);
          this.asTotal.set(res.total ?? 0);
          this.asLoading.set(false);
        },
        error: (err: ApiError) => {
          this.asLoading.set(false);
          this.error(err);
        },
      });
  }

  /** Inclusive day range (local start/end of day, sent as RFC3339) + 1-based page. */
  private filter(from: Date | null, to: Date | null, page: number): AuditFilter {
    const start = from ? new Date(from.getFullYear(), from.getMonth(), from.getDate()) : null;
    const end = to ? new Date(to.getFullYear(), to.getMonth(), to.getDate(), 23, 59, 59, 999) : null;
    return {
      from: start?.toISOString(),
      to: end?.toISOString(),
      page,
      pageSize: PAGE_SIZE,
    };
  }

  private mergeUserOptions(users: UsersUser[]): void {
    const byId = new Map(this.userOptions().map((o) => [o.id, o]));
    for (const u of users) {
      if (!u.id) {
        continue;
      }
      const name = `${u.firstName ?? ''} ${u.lastName ?? ''}`.trim();
      byId.set(u.id, { id: u.id, label: name ? `${name} — ${u.email ?? ''}` : (u.email ?? u.id) });
    }
    this.userOptions.set([...byId.values()].sort((a, b) => a.label.localeCompare(b.label)));
  }

  /** Reflect the current view / user in the URL so the page can be shared or reloaded. */
  private syncUrl(): void {
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { view: this.activeView(), userId: this.selectedUserId() ?? null },
      replaceUrl: true,
    });
  }

  private error(err: ApiError): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: apiErrorMessage(this.translate, err),
    });
  }
}
