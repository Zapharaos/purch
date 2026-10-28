import { ChangeDetectionStrategy, Component, inject, input, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { ProgressSpinner } from 'primeng/progressspinner';
import { ButtonModule } from 'primeng/button';

import { AuthService, HOME_URL } from '@core/auth';

@Component({
  selector: 'app-sso-callback',
  imports: [RouterLink, TranslatePipe, ProgressSpinner, ButtonModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './sso-callback.component.html',
})
export class SsoCallbackComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);

  /** Bound from the `?code=` query param via withComponentInputBinding. */
  readonly code = input<string>();

  protected readonly error = signal(false);

  ngOnInit(): void {
    const code = this.code();
    if (!code) {
      this.error.set(true);
      return;
    }
    this.auth.ssoExchange(code).subscribe({
      next: () => void this.router.navigateByUrl(HOME_URL),
      error: () => this.error.set(true),
    });
  }
}
