import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { DateFormatService } from '@core/i18n/date-format.service';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Paginator, PaginatorState } from 'primeng/paginator';
import { ToggleSwitch } from 'primeng/toggleswitch';

import { NotificationsNotification, NotificationsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LanguageService } from '@core/i18n/language.service';
import { NotificationBadgeService } from '@core/notifications';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';

import { notificationView, NotificationView } from './notification-view';

const UNREAD_ONLY_KEY = 'purch.notifications.unreadOnly';
const PAGE_SIZE = 25;

/** Reads a per-viewer preference; storage may be unavailable (private mode…). */
function readUnreadOnly(): boolean {
  try {
    return localStorage.getItem(UNREAD_ONLY_KEY) === 'true';
  } catch {
    return false;
  }
}

/**
 * In-app inbox: reminders produced by the backend (overdue refunds, pending
 * cashbacks, subscriptions, unusual sign-ins). Opening a row marks it read and
 * navigates to the related screen. Mirrors flav-ui's notifications page.
 */
@Component({
  selector: 'app-notifications-page',
  imports: [FormsModule, TranslatePipe, ButtonModule, Paginator, ToggleSwitch, ListSkeletonComponent, LocalDatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notifications-page.component.html',
})
export class NotificationsPageComponent implements OnInit {
  private readonly dateFormatSvc = inject(DateFormatService);
  private readonly api = inject(NotificationsService);
  private readonly badge = inject(NotificationBadgeService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly lang = inject(LanguageService).current;

  protected readonly pageSize = PAGE_SIZE;
  protected readonly items = signal<NotificationsNotification[]>([]);
  protected readonly total = signal(0);
  protected readonly unread = signal(0);
  protected readonly offset = signal(0);
  protected readonly loading = signal(true);
  /** Persisted per viewer so the filter preference sticks. */
  protected unreadOnly = readUnreadOnly();

  /** Rows with their resolved presentation (re-resolved on language change). */
  protected readonly rows = computed(() => {
    const lang = this.lang();
    return this.items().map((n) => ({ n, view: notificationView(n, lang, this.dateFormatSvc.resolve('mediumDate')) as NotificationView }));
  });

  ngOnInit(): void {
    this.load();
  }

  protected reload(): void {
    try {
      localStorage.setItem(UNREAD_ONLY_KEY, String(this.unreadOnly));
    } catch {
      // per-viewer convenience only
    }
    this.offset.set(0);
    this.load();
  }

  protected onPage(e: PaginatorState): void {
    this.offset.set(e.first ?? 0);
    this.load();
  }

  protected open(n: NotificationsNotification, view: NotificationView): void {
    this.markRead(n);
    if (view.link) {
      void this.router.navigate(view.link);
    }
  }

  protected markRead(n: NotificationsNotification): void {
    if (!n.id || n.readAt) {
      return;
    }
    this.api.markNotificationRead(n.id).subscribe({ next: () => this.load(), error: (e: ApiError) => this.error(e) });
  }

  protected markAll(): void {
    this.api.markAllNotificationsRead().subscribe({ next: () => this.load(), error: (e: ApiError) => this.error(e) });
  }

  protected remove(n: NotificationsNotification): void {
    if (!n.id) {
      return;
    }
    this.api.deleteNotification(n.id).subscribe({ next: () => this.load(), error: (e: ApiError) => this.error(e) });
  }

  private load(): void {
    this.loading.set(this.items().length === 0);
    this.api.listNotifications(this.unreadOnly || undefined, this.pageSize, this.offset()).subscribe({
      next: (res) => {
        this.items.set(res.items ?? []);
        this.total.set(res.total ?? 0);
        this.unread.set(res.unread ?? 0);
        this.badge.set(res.unread ?? 0);
        this.loading.set(false);
      },
      error: (e: ApiError) => {
        this.loading.set(false);
        this.error(e);
      },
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
