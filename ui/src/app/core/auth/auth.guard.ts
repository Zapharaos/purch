import { inject } from '@angular/core';
import { CanActivateFn, Router } from '@angular/router';
import { map } from 'rxjs/operators';
import { of } from 'rxjs';

import { AuthService, hydrateSession } from './auth.service';
import { HOME_URL } from './home';

/**
 * Protects authenticated routes. If a session is open but the user is not yet
 * loaded, it hydrates via loadMe first; otherwise redirects to /login, keeping
 * the requested URL in `?returnUrl=` so login can send the user back there.
 */
export const authGuard: CanActivateFn = (_route, state) => {
  const auth = inject(AuthService);
  const router = inject(Router);
  const login = router.createUrlTree(['/login'], {
    queryParams: state.url && state.url !== '/' && state.url !== HOME_URL ? { returnUrl: state.url } : {},
  });

  if (auth.isAuthenticated()) {
    return true;
  }

  if (auth.hasSession()) {
    return hydrateSession(auth).pipe(map((ok) => ok || login));
  }

  return of(login);
};

/**
 * Protects guest-only routes (login / register). Redirects already-authenticated
 * users into the app; a session that may have expired is validated first.
 */
export const guestGuard: CanActivateFn = () => {
  const auth = inject(AuthService);
  const router = inject(Router);

  const home = router.parseUrl(HOME_URL);

  if (auth.isAuthenticated()) {
    return of(home);
  }

  if (auth.hasSession()) {
    return hydrateSession(auth).pipe(map((ok) => (ok ? home : true)));
  }

  return of(true);
};
