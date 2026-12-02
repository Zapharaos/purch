import { DOCUMENT } from '@angular/common';
import { Injectable, inject } from '@angular/core';
import { NavigationStart, Router } from '@angular/router';
import { SwUpdate } from '@angular/service-worker';
import { filter, first } from 'rxjs';

/** A new version found this soon after load is applied by reloading right away. */
const STARTUP_WINDOW_MS = 15_000;
/** How often an open tab asks the server whether a new version was deployed. */
const CHECK_INTERVAL_MS = 30 * 60_000;

/**
 * Keeps the installed service worker from serving an outdated app.
 *
 * Without this, the worker keeps serving the cached version (old bundles, old
 * favicon, missing features) to every new tab until all tabs are closed — only a
 * hard reload bypassed it. Now a new version is activated as soon as it is
 * downloaded: right away when the page has just opened, otherwise on the next
 * in-app navigation, so nobody loses what they are typing.
 */
@Injectable({ providedIn: 'root' })
export class SwUpdateService {
  private readonly sw = inject(SwUpdate);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  private readonly loadedAt = Date.now();

  init(): void {
    if (!this.sw.isEnabled) {
      return;
    }
    this.sw.versionUpdates.pipe(filter((e) => e.type === 'VERSION_READY')).subscribe(() => this.apply());
    // The cached version is broken (files evicted, hash mismatch): only a reload fixes it.
    this.sw.unrecoverable.subscribe(() => this.document.location.reload());

    const check = () => this.sw.checkForUpdate().catch(() => undefined);
    this.document.addEventListener('visibilitychange', () => {
      if (this.document.visibilityState === 'visible') {
        void check();
      }
    });
    setInterval(() => void check(), CHECK_INTERVAL_MS);
  }

  private async apply(): Promise<void> {
    await this.sw.activateUpdate().catch(() => false);
    if (Date.now() - this.loadedAt < STARTUP_WINDOW_MS) {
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
