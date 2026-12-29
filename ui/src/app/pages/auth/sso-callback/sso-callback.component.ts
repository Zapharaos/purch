import { ChangeDetectionStrategy, Component, inject, input, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ProgressSpinner } from 'primeng/progressspinner';
import { ButtonModule } from 'primeng/button';

import { ApiError, AuthService, HOME_URL } from '@core/auth';

@Component({
  selector: 'app-sso-callback',
  imports: [RouterLink, TranslatePipe, ProgressSpinner, ButtonModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './sso-callback.component.html',
})
export class SsoCallbackComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);

  /** Bound from the `?code=` query param via withComponentInputBinding. */
  readonly code = input<string>();

  /** Error code of the callback, bound from the `?error=` query param. */
  readonly errorCode = input<string>(undefined, { alias: 'error' });

  protected readonly error = signal<string | null>(null);

  ngOnInit(): void {
    const code = this.code();
    if (!code) {
      this.fail(this.errorCode());
      return;
    }
    this.auth.ssoExchange(code).subscribe({
      // The login page asks for the second factor when it is still required.
      next: (done) => void this.router.navigateByUrl(done ? HOME_URL : '/login'),
      error: (err: ApiError) => this.fail(err.code),
    });
  }

  private fail(code?: string): void {
    // Not `instant`: the page may open before the translations are loaded.
    const fallback = 'auth.callback.error';
    this.translate
      .get([fallback, `errors.${code}`])
      .subscribe((t: Record<string, string>) => {
        const message = t[`errors.${code}`];
        this.error.set(code && message !== `errors.${code}` ? message : t[fallback]);
      });
  }
}
