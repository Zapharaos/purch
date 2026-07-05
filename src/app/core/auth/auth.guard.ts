import { inject } from '@angular/core';
import { CanActivateFn, Router } from '@angular/router';
import { map } from 'rxjs/operators';
import { of } from 'rxjs';

import { AuthService, hydrateFromToken } from './auth.service';

/**
 * Protects authenticated routes. If a token is present but the user is not yet
 * loaded, it hydrates via loadMe first; otherwise redirects to /login.
 */
export const authGuard: CanActivateFn = () => {
  const auth = inject(AuthService);
  const router = inject(Router);

  if (auth.isAuthenticated()) {
    return true;
  }

  if (auth.hasToken()) {
    return hydrateFromToken(auth).pipe(map((ok) => ok || router.createUrlTree(['/login'])));
  }

  return of(router.createUrlTree(['/login']));
};

/**
 * Protects guest-only routes (login / register). Redirects already-authenticated
 * users into the app; a stale-but-present token is validated first.
 */
export const guestGuard: CanActivateFn = () => {
  const auth = inject(AuthService);
  const router = inject(Router);

  const home = router.createUrlTree(['/app/profile']);

  if (auth.isAuthenticated()) {
    return of(home);
  }

  if (auth.hasToken()) {
    return hydrateFromToken(auth).pipe(map((ok) => (ok ? home : true)));
  }

  return of(true);
};
