import { ChangeDetectionStrategy, Component, inject, input, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { ProgressSpinner } from 'primeng/progressspinner';
import { ButtonModule } from 'primeng/button';

import { AuthService } from '@core/auth';

@Component({
  selector: 'app-sso-callback',
  imports: [RouterLink, TranslatePipe, ProgressSpinner, ButtonModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="min-h-screen flex flex-col items-center justify-center gap-4 p-4 text-center">
      @if (error()) {
        <i class="pi pi-times-circle text-4xl text-red-500"></i>
        <p class="text-lg m-0">{{ 'auth.callback.error' | translate }}</p>
        <p-button
          routerLink="/login"
          [label]="'auth.callback.retry' | translate"
          severity="secondary" />
      } @else {
        <p-progressspinner strokeWidth="4" [style]="{ width: '3rem', height: '3rem' }" />
        <p class="text-lg m-0">{{ 'auth.callback.loading' | translate }}</p>
      }
    </div>
  `,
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
      next: () => void this.router.navigateByUrl('/app/profile'),
      error: () => this.error.set(true),
    });
  }
}
