import { inject } from '@angular/core';
import { CanActivateFn, Router } from '@angular/router';
import { map } from 'rxjs/operators';
import { of } from 'rxjs';

import { AuthService, hydrateFromToken } from '@core/auth';

/** Allows the route only for users that can reach the admin panel; otherwise sends them to the app. */
export const adminGuard: CanActivateFn = () => {
  const auth = inject(AuthService);
  const router = inject(Router);
  const home = router.createUrlTree(['/app/profile']);

  const decide = () => (auth.isAdmin() ? true : home);

  // The user may not be hydrated yet if admin is the entry route.
  if (!auth.isAuthenticated() && auth.hasToken()) {
    return hydrateFromToken(auth).pipe(map((ok) => (ok ? decide() : router.createUrlTree(['/login']))));
  }
  return of(decide());
};
