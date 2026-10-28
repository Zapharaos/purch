import { DestroyRef, inject, Injectable, signal } from '@angular/core';
import { NavigationEnd, Router } from '@angular/router';
import { filter } from 'rxjs/operators';

import { NotificationsService } from '@core/api';
import { AuthService } from '@core/auth';

/** How often the unread count is refreshed while the tab is visible. */
const POLL_MS = 60_000;

/**
 * Single source of truth for the unread-notification badge. Every badge (sidebar,
 * mobile topbar, burger menu) reads the same signal, so the count is fetched once:
 * on each navigation, every minute while the tab is visible, and on demand after
 * the notifications page changes something.
 */
@Injectable({ providedIn: 'root' })
export class NotificationBadgeService {
  private readonly api = inject(NotificationsService);
  private readonly auth = inject(AuthService);

  private readonly _unread = signal(0);
  readonly unread = this._unread.asReadonly();

  constructor() {
    const router = inject(Router);
    const sub = router.events
      .pipe(filter((e) => e instanceof NavigationEnd))
      .subscribe(() => this.refresh());
    const timer = setInterval(() => {
      if (typeof document === 'undefined' || document.visibilityState === 'visible') {
        this.refresh();
      }
    }, POLL_MS);
    inject(DestroyRef).onDestroy(() => {
      sub.unsubscribe();
      clearInterval(timer);
    });
    this.refresh();
  }

  /** Re-fetch the unread count (no-op when logged out). */
  refresh(): void {
    if (!this.auth.isAuthenticated()) {
      this._unread.set(0);
      return;
    }
    this.api.countUnreadNotifications().subscribe({
      next: (res) => this._unread.set(res.unread ?? 0),
      error: () => undefined, // a badge must never surface an error
    });
  }

  /** Set the count directly when a response already carries it (list endpoint). */
  set(count: number): void {
    this._unread.set(Math.max(0, count));
  }
}
