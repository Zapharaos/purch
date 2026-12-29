import { computed, inject, Injectable, signal } from '@angular/core';
import { Router } from '@angular/router';
import { Observable, of } from 'rxjs';
import { catchError, finalize, map, switchMap, tap } from 'rxjs/operators';

import {
  AuthJwtToken,
  AuthService as AuthApiService,
  HandlersAuthConfigResponse,
  HandlersChangeEmailRequest,
  HandlersChangePasswordRequest,
  UsersService as UsersApiService,
  UsersUserFormRegister,
  UsersUserSession,
  UsersUserUpdateSelf,
  UsersUserWithRoles,
} from '@core/api';
import { environment } from '@environments/environment';

import { isApiError } from './api-error';

/** Tells that a session was opened: its cookie cannot be read from here. */
const SESSION_KEY = 'purch_signed_in';

/**
 * Single source of truth for the authentication state.
 *
 * The session itself is an HttpOnly cookie the browser sends with the API requests;
 * this service owns the *user* state (signals) and the auth lifecycle
 * (login / register / SSO / profile / password / sessions / logout).
 */
@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly authApi = inject(AuthApiService);
  private readonly usersApi = inject(UsersApiService);
  private readonly router = inject(Router);

  private readonly _currentUser = signal<UsersUserWithRoles | null>(null);
  private readonly _loaded = signal(false);
  private readonly _avatarVersion = signal(0);

  /** The authenticated user, or null when logged out. */
  readonly currentUser = this._currentUser.asReadonly();
  /**
   * Monotonic counter bumped whenever the current user's avatar changes
   * (upload/removal). Bind it to `<app-user-avatar [version]>` so the picture
   * re-fetches immediately instead of showing a stale cached blob.
   */
  readonly avatarVersion = this._avatarVersion.asReadonly();
  /** True once a user object has been resolved into memory. */
  readonly isAuthenticated = computed(() => this._currentUser() !== null);
  /** Whether the account is linked to an external identity provider (SSO). */
  readonly isSso = computed(() => !!this._currentUser()?.isSso);
  /**
   * Challenge of a login waiting for its second factor. Kept here because an SSO login
   * gets it on the callback page and completes it on the login page.
   */
  readonly challenge = signal<string | null>(null);
  /** Whether an initial hydration attempt (loadMe) has completed. */
  readonly loaded = this._loaded.asReadonly();

  /** Flattened set of the current user's permission values (from roles). */
  private readonly permissions = computed<Set<string>>(() => {
    const set = new Set<string>();
    for (const role of this._currentUser()?.roles ?? []) {
      for (const perm of role.permissions ?? []) {
        if (perm.value) {
          set.add(perm.value);
        }
      }
    }
    return set;
  });

  /** True when the user can reach the admin panel (any `admin.*` permission or the `*` wildcard). */
  readonly isAdmin = computed(() => {
    const perms = this.permissions();
    if (perms.has('*')) {
      return true;
    }
    for (const value of perms) {
      if (value.startsWith('admin.')) {
        return true;
      }
    }
    return false;
  });

  /** Does the user hold a specific permission (the `*` wildcard grants everything). */
  hasPermission(permission: string): boolean {
    const perms = this.permissions();
    return perms.has('*') || perms.has(permission);
  }

  /** Does the user hold at least one of the given permissions. */
  hasAnyPermission(permissions: string[]): boolean {
    const perms = this.permissions();
    return perms.has('*') || permissions.some((p) => perms.has(p));
  }

  constructor() {
    localStorage.removeItem('purch_token'); // where the session was before the cookie
  }

  /** Was a session opened in this browser (it may have expired, and the user may not be hydrated yet). */
  hasSession(): boolean {
    return localStorage.getItem(SESSION_KEY) === 'true';
  }

  /** What the login and register pages offer: open signups, SSO providers. */
  config(): Observable<HandlersAuthConfigResponse> {
    return this.authApi.getAuthConfig();
  }

  /**
   * Password login: open a session then hydrate the user.
   * Emits false when the second factor is still required (see `challenge`).
   */
  login(email: string, password: string): Observable<boolean> {
    return this.authApi.getToken({ email, password }).pipe(switchMap((res) => this.completeLogin(res)));
  }

  /** Second login step: a code of the authenticator app, or a recovery code. */
  verifyTwoFactor(code: string): Observable<boolean> {
    return this.authApi
      .getTokenTwoFactor({ challengeToken: this.challenge() ?? '', code })
      .pipe(switchMap((res) => this.completeLogin(res)));
  }

  /** Register a new account. Returns the raw backend response (201, no body). */
  register(payload: UsersUserFormRegister): Observable<string> {
    return this.authApi.registerUser(payload);
  }

  /**
   * Kick off the SSO redirect flow. Must be a full-page navigation (not XHR)
   * so the browser follows the 302 to the identity provider.
   */
  startSso(provider: string): void {
    window.location.href = `${environment.apiUrl}/api/v1/auth/sso/${encodeURIComponent(provider)}/login`;
  }

  /**
   * Exchange the one-time SSO handoff code for a session then hydrate the user.
   * Emits false when the second factor is still required (see `challenge`).
   */
  ssoExchange(code: string): Observable<boolean> {
    return this.authApi.sSOExchange({ code }).pipe(switchMap((res) => this.completeLogin(res)));
  }

  /** Fetch the current user from the API and store it in the signal. */
  loadMe(): Observable<UsersUserWithRoles> {
    return this.usersApi.getUserSelf().pipe(
      tap((user) => this._currentUser.set(user)),
      finalize(() => this._loaded.set(true)),
    );
  }

  /** Update editable profile fields and reconcile the local user snapshot. */
  updateProfile(update: UsersUserUpdateSelf): Observable<UsersUserUpdateSelf> {
    return this.usersApi.updateUserSelf(update).pipe(
      tap((updated) => {
        const current = this._currentUser();
        if (current) {
          this._currentUser.set({ ...current, ...updated });
        }
      }),
    );
  }

  /** Upload (or replace) the current user's profile picture, then reconcile state. */
  uploadAvatar(file: Blob): Observable<unknown> {
    return this.usersApi.uploadAvatar(file).pipe(
      tap(() => {
        const current = this._currentUser();
        if (current) {
          this._currentUser.set({ ...current, hasAvatar: true });
        }
        this._avatarVersion.update((v) => v + 1);
      }),
    );
  }

  /** Remove the current user's profile picture, then reconcile state. */
  deleteAvatar(): Observable<unknown> {
    return this.usersApi.deleteAvatar().pipe(
      tap(() => {
        const current = this._currentUser();
        if (current) {
          this._currentUser.set({ ...current, hasAvatar: false });
        }
        this._avatarVersion.update((v) => v + 1);
      }),
    );
  }

  /**
   * Change password. On success (204) the backend invalidates every session,
   * so the caller must forceLogout and send the user back to login.
   */
  changePassword(body: HandlersChangePasswordRequest): Observable<unknown> {
    return this.authApi.changePassword(body);
  }

  /** Change the email, which requires the current password (and the second factor when enabled). */
  changeEmail(body: HandlersChangeEmailRequest): Observable<unknown> {
    return this.authApi.changeEmail(body).pipe(
      tap(() => {
        const current = this._currentUser();
        if (current) {
          this._currentUser.set({ ...current, email: body.email });
        }
      }),
    );
  }

  listSessions(): Observable<UsersUserSession[]> {
    return this.authApi.getUserSessions();
  }

  revokeSession(jti: string): Observable<unknown> {
    return this.authApi.revokeUserSession(jti);
  }

  /** Terminate the session, then wipe local state. On an error the user stays signed in: only the server can remove the cookie. */
  logout(): Observable<unknown> {
    return this.authApi.logoutUser().pipe(tap(() => this.resetSession()));
  }

  /** Permanently delete the account; sessions are invalidated server-side. */
  deleteAccount(): Observable<unknown> {
    return this.usersApi.deleteUserSelf().pipe(tap(() => this.resetSession()));
  }

  /** Clear local state without navigating (used by guards on an expired session). */
  invalidateSession(): void {
    this.resetSession();
  }

  /** Wipe the session and redirect to /login (used on 401 / after password change). */
  forceLogout(reason?: string): void {
    this.resetSession();
    void this.router.navigate(['/login'], reason ? { queryParams: { reason } } : {});
  }

  private completeLogin(res: AuthJwtToken): Observable<boolean> {
    if (res.twoFactorRequired && res.challengeToken) {
      this.challenge.set(res.challengeToken);
      return of(false);
    }
    this.challenge.set(null);
    localStorage.setItem(SESSION_KEY, 'true');
    return this.loadMe().pipe(map(() => true));
  }

  private resetSession(): void {
    localStorage.removeItem(SESSION_KEY);
    this._currentUser.set(null);
    this._loaded.set(true);
  }
}

/**
 * Shared guard helper: hydrate the user from an open session.
 * Resolves to true on success, false if the session is refused (and forgets it).
 *
 * When the server cannot be reached (offline, or the API is down) the session is
 * kept and the navigation allowed: the installed app must still open — e.g. to
 * capture a receipt in a shop basement — and the user is hydrated on the next
 * navigation once the network is back. Only an explicit rejection ends the session.
 */
export function hydrateSession(auth: AuthService): Observable<boolean> {
  return auth.loadMe().pipe(
    map(() => true),
    catchError((err: unknown) => {
      if (isApiError(err) && (err.status === 0 || err.status >= 500)) {
        return of(true);
      }
      auth.invalidateSession();
      return of(false);
    }),
  );
}
