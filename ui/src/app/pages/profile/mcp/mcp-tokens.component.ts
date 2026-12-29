import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { ProgressSpinner } from 'primeng/progressspinner';
import { ToggleSwitch } from 'primeng/toggleswitch';

import { HandlersCreateMCPTokenRequest, McptokensAction, McptokensMCPToken, MCPService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';

type TokenStatus = 'active' | 'expired' | 'revoked';

interface TokenView {
  id: string;
  name: string;
  status: TokenStatus;
  readOnly: boolean;
  createdAt?: string;
  lastUsedAt?: string;
  expiresAt?: string;
}

@Component({
  selector: 'app-profile-mcp-tokens',
  imports: [
    LocalDatePipe,
    ReactiveFormsModule,
    TranslatePipe,
    ButtonModule,
    Dialog,
    InputText,
    InputNumber,
    ProgressSpinner,
    ToggleSwitch,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mcp-tokens.component.html',
})
export class ProfileMcpTokensComponent implements OnInit {
  private readonly mcp = inject(MCPService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  private readonly tokens = signal<McptokensMCPToken[]>([]);
  protected readonly loading = signal(false);
  protected readonly saving = signal(false);
  protected readonly revoking = signal<string | null>(null);
  protected readonly dialogOpen = signal(false);
  /** Plaintext of the most recently created token — shown once, never retrievable again. */
  protected readonly createdToken = signal<string | null>(null);
  protected readonly copied = signal(false);

  /** Token whose activity is open, and its last changes (undefined while loading). */
  protected readonly activityOf = signal<TokenView | null>(null);
  protected readonly activity = signal<McptokensAction[] | undefined>(undefined);

  protected readonly form = new FormGroup({
    name: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    // Emptied by the user = a token that never expires
    expiresDays: new FormControl<number | null>(90, { nonNullable: true }),
    readOnly: new FormControl(false, { nonNullable: true }),
  });

  protected readonly view = computed<TokenView[]>(() =>
    this.tokens().map((t) => ({
      id: t.id ?? '',
      name: t.name ?? '',
      status: this.statusOf(t),
      readOnly: t.readOnly ?? false,
      createdAt: t.createdAt,
      lastUsedAt: t.lastUsedAt,
      expiresAt: t.expiresAt,
    })),
  );

  ngOnInit(): void {
    this.load();
  }

  protected openCreate(): void {
    this.form.reset();
    this.dialogOpen.set(true);
  }

  protected submit(): void {
    if (this.form.invalid || this.saving()) {
      this.form.markAllAsTouched();
      return;
    }
    this.saving.set(true);
    const { name, expiresDays, readOnly } = this.form.getRawValue();
    const body: HandlersCreateMCPTokenRequest = { name, expiresDays: expiresDays ?? 0, readOnly };

    this.mcp.createMCPToken(body).subscribe({
      next: (res) => {
        this.saving.set(false);
        this.dialogOpen.set(false);
        this.createdToken.set(res.token ?? null);
        this.copied.set(false);
        this.toast('mcp.createdToast');
        this.load();
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        this.error(err);
      },
    });
  }

  protected openActivity(token: TokenView): void {
    this.activity.set(undefined);
    this.activityOf.set(token);
    this.mcp.listMCPTokenActivity(token.id).subscribe({
      next: (actions) => {
        // a slow answer must not show under another token
        if (this.activityOf() === token) this.activity.set(actions);
      },
      error: (err: ApiError) => {
        this.activityOf.set(null);
        this.error(err);
      },
    });
  }

  protected confirmRevoke(token: TokenView): void {
    this.confirmation.confirm({
      header: this.translate.instant('mcp.revokeConfirmHeader'),
      message: this.translate.instant('mcp.revokeConfirm', { name: token.name }),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('mcp.revoke'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => this.revoke(token.id),
    });
  }

  protected copy(token: string): void {
    void navigator.clipboard?.writeText(token).then(() => {
      this.copied.set(true);
      setTimeout(() => this.copied.set(false), 2000);
    });
  }

  private revoke(id: string): void {
    if (this.revoking()) {
      return;
    }
    this.revoking.set(id);
    this.mcp.revokeMCPToken(id).subscribe({
      next: () => {
        this.revoking.set(null);
        this.toast('mcp.revoked');
        this.load();
      },
      error: (err: ApiError) => {
        this.revoking.set(null);
        this.error(err);
      },
    });
  }

  private load(): void {
    this.loading.set(true);
    this.mcp.listMCPTokens().subscribe({
      next: (tokens) => {
        this.tokens.set(tokens);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
  }

  private statusOf(token: McptokensMCPToken): TokenStatus {
    if (token.revokedAt) {
      return 'revoked';
    }
    if (token.expiresAt && new Date(token.expiresAt).getTime() <= Date.now()) {
      return 'expired';
    }
    return 'active';
  }

  private toast(key: string): void {
    this.messages.add({
      severity: 'success',
      summary: this.translate.instant('toast.success'),
      detail: this.translate.instant(key),
    });
  }

  private error(err: ApiError): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: apiErrorMessage(this.translate, err),
    });
  }
}
