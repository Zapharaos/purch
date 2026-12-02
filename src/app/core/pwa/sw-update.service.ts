import { DOCUMENT } from '@angular/common';
import { Injectable, inject } from '@angular/core';
import { NavigationStart, Router } from '@angular/router';
import { SwUpdate } from '@angular/service-worker';
import { filter, first } from 'rxjs';

/** How often an open tab asks the server whether a new version was deployed. */
const CHECK_INTERVAL_MS = 30 * 60_000;

/**
 * Keeps the installed service worker from serving an outdated app.
 *
 * The worker answers a navigation (a new tab, a middle-click) from its cache
 * and only looks for a new version later, once the page has been quiet for a
 * while — so a tab opened after a deployment started on the old version, and
 * the update often arrived too late to be applied. Now every page load asks for
 * the new version right away, and applies it:
 * - by reloading, as long as the user has not touched the page yet;
 * - otherwise on the next in-app navigation, so nobody loses what they typed.
 */
@Injectable({ providedIn: 'root' })
export class SwUpdateService {
  private readonly sw = inject(SwUpdate);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  /** Set on the first click / key press / scroll by the user. */
  private touched = false;

  init(): void {
    if (!this.sw.isEnabled) {
      return;
    }
    const markTouched = () => (this.touched = true);
    for (const ev of ['pointerdown', 'keydown', 'wheel', 'touchstart']) {
      this.document.addEventListener(ev, markTouched, { once: true, passive: true, capture: true });
    }

    this.sw.versionUpdates.pipe(filter((e) => e.type === 'VERSION_READY')).subscribe(() => this.apply());
    // The cached version is broken (files evicted, hash mismatch): only a reload fixes it.
    this.sw.unrecoverable.subscribe(() => this.document.location.reload());

    const check = () => this.sw.checkForUpdate().catch(() => undefined);
    // Right away: the worker's own check waits for the page to be idle.
    void check();
    this.document.addEventListener('visibilitychange', () => {
      if (this.document.visibilityState === 'visible') {
        void check();
      }
    });
    setInterval(() => void check(), CHECK_INTERVAL_MS);
  }

  private async apply(): Promise<void> {
    await this.sw.activateUpdate().catch(() => false);
    if (!this.touched) {
      this.document.location.reload();
      return;
    }
    // Reload into the page the user is going to, instead of interrupting them.
    this.router.events
      .pipe(
        filter((e): e is NavigationStart => e instanceof NavigationStart),
        first(),
      )
      .subscribe((e) => this.document.location.assign(e.url));
  }
}
