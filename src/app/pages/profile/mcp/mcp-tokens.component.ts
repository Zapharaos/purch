import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { ProgressSpinner } from 'primeng/progressspinner';

import { HandlersCreateMCPTokenRequest, McptokensMCPToken, MCPService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';

type TokenStatus = 'active' | 'expired' | 'revoked';

interface TokenView {
  id: string;
  name: string;
  status: TokenStatus;
  createdAt?: string;
  lastUsedAt?: string;
  expiresAt?: string;
}

@Component({
  selector: 'app-profile-mcp-tokens',
  imports: [
    DatePipe,
    ReactiveFormsModule,
    TranslatePipe,
    ButtonModule,
    Dialog,
    InputText,
    InputNumber,
    ProgressSpinner,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section
      class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
      <div class="flex items-start justify-between gap-4 mb-6">
        <div class="flex flex-col gap-0.5">
          <h2 class="text-base font-semibold m-0">{{ 'mcp.title' | translate }}</h2>
          <p class="text-xs text-surface-500 dark:text-surface-400 m-0">
            {{ 'mcp.subtitle' | translate }}
          </p>
        </div>
        <p-button
          size="small"
          icon="pi pi-plus"
          [label]="'mcp.create' | translate"
          (onClick)="openCreate()" />
      </div>

      @if (createdToken(); as token) {
        <div
          class="mb-6 rounded-lg border border-primary-200 dark:border-primary-500/30 bg-primary-50 dark:bg-primary-500/10 p-4">
          <div class="flex items-start gap-2 mb-3">
            <i class="pi pi-check-circle text-primary-500 mt-0.5"></i>
            <div class="flex flex-col gap-0.5">
              <span class="text-sm font-medium">{{ 'mcp.created' | translate }}</span>
              <span class="text-xs text-surface-500 dark:text-surface-400">
                {{ 'mcp.createdDesc' | translate }}
              </span>
            </div>
          </div>
          <div class="flex items-center gap-2">
            <code
              class="flex-1 min-w-0 truncate rounded-md bg-surface-0 dark:bg-surface-900 border border-surface-200 dark:border-surface-700 px-3 py-2 font-mono text-xs">
              {{ token }}
            </code>
            <p-button
              size="small"
              severity="secondary"
              [icon]="copied() ? 'pi pi-check' : 'pi pi-copy'"
              (onClick)="copy(token)" />
          </div>
        </div>
      }

      @if (loading()) {
        <div class="flex justify-center py-10">
          <p-progressspinner strokeWidth="4" [style]="{ width: '2.25rem', height: '2.25rem' }" />
        </div>
      } @else {
        <ul class="flex flex-col divide-y divide-surface-200 dark:divide-surface-800">
          @for (t of view(); track t.id) {
            <li class="flex items-center gap-4 py-4 first:pt-0 last:pb-0">
              <span
                class="inline-flex items-center justify-center w-9 h-9 rounded-lg bg-surface-100 dark:bg-surface-800 text-surface-500 shrink-0">
                <i class="pi pi-key text-sm"></i>
              </span>

              <div class="flex flex-col min-w-0 flex-1">
                <div class="flex items-center gap-2">
                  <span class="text-sm font-medium truncate">{{ t.name }}</span>
                  @switch (t.status) {
                    @case ('active') {
                      <span
                        class="px-2 py-0.5 rounded-full text-[11px] font-medium bg-green-100 dark:bg-green-500/15 text-green-700 dark:text-green-400">
                        {{ 'mcp.statusActive' | translate }}
                      </span>
                    }
                    @case ('expired') {
                      <span
                        class="px-2 py-0.5 rounded-full text-[11px] font-medium bg-amber-100 dark:bg-amber-500/15 text-amber-700 dark:text-amber-400">
                        {{ 'mcp.statusExpired' | translate }}
                      </span>
                    }
                    @case ('revoked') {
                      <span
                        class="px-2 py-0.5 rounded-full text-[11px] font-medium bg-surface-200 dark:bg-surface-700 text-surface-500 dark:text-surface-400">
                        {{ 'mcp.statusRevoked' | translate }}
                      </span>
                    }
                  }
                </div>
                <span class="text-xs text-surface-500 dark:text-surface-400 truncate">
                  {{ 'mcp.created' | translate }}: {{ t.createdAt | date: 'short' }}
                  @if (t.lastUsedAt) {
                    · {{ 'mcp.lastUsed' | translate }}: {{ t.lastUsedAt | date: 'short' }}
                  } @else {
                    · {{ 'mcp.neverUsed' | translate }}
                  }
                  @if (t.expiresAt) {
                    · {{ 'mcp.expires' | translate }}: {{ t.expiresAt | date: 'short' }}
                  }
                </span>
              </div>

              @if (t.status !== 'revoked') {
                <p-button
                  size="small"
                  severity="danger"
                  [text]="true"
                  icon="pi pi-times"
                  [label]="'mcp.revoke' | translate"
                  [loading]="revoking() === t.id"
                  (onClick)="confirmRevoke(t)" />
              }
            </li>
          } @empty {
            <li class="py-8 text-center text-sm text-surface-500">
              {{ 'mcp.empty' | translate }}
            </li>
          }
        </ul>
      }
    </section>

    <p-dialog
      [visible]="dialogOpen()"
      (visibleChange)="dialogOpen.set($event)"
      [modal]="true"
      [style]="{ width: '26rem' }"
      [header]="'mcp.create' | translate">
      <form [formGroup]="form" (ngSubmit)="submit()" class="flex flex-col gap-4 pt-2">
        <div class="flex flex-col gap-1.5">
          <label for="tokenName" class="text-xs font-medium uppercase tracking-wide text-surface-500">
            {{ 'mcp.name' | translate }}
          </label>
          <input pInputText id="tokenName" formControlName="name" class="w-full" />
        </div>
        <div class="flex flex-col gap-1.5">
          <label for="tokenExpiry" class="text-xs font-medium uppercase tracking-wide text-surface-500">
            {{ 'mcp.expiresDays' | translate }}
          </label>
          <p-inputnumber
            inputId="tokenExpiry"
            formControlName="expiresDays"
            [min]="1"
            [showButtons]="true"
            [placeholder]="'mcp.expiresNever' | translate"
            styleClass="w-full"
            [inputStyleClass]="'w-full'" />
          <small class="text-surface-500">{{ 'mcp.expiresHint' | translate }}</small>
        </div>
        <div class="flex justify-end gap-2 pt-2">
          <p-button
            type="button"
            size="small"
            severity="secondary"
            [text]="true"
            [label]="'common.cancel' | translate"
            (onClick)="dialogOpen.set(false)" />
          <p-button
            type="submit"
            size="small"
            [label]="'mcp.create' | translate"
            [loading]="saving()"
            [disabled]="saving() || form.invalid" />
        </div>
      </form>
    </p-dialog>
  `,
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

  protected readonly form = new FormGroup({
    name: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    expiresDays: new FormControl<number | null>(null),
  });

  protected readonly view = computed<TokenView[]>(() =>
    this.tokens().map((t) => ({
      id: t.id ?? '',
      name: t.name ?? '',
      status: this.statusOf(t),
      createdAt: t.createdAt,
      lastUsedAt: t.lastUsedAt,
      expiresAt: t.expiresAt,
    })),
  );

  ngOnInit(): void {
    this.load();
  }

  protected openCreate(): void {
    this.form.reset({ name: '', expiresDays: null });
    this.dialogOpen.set(true);
  }

  protected submit(): void {
    if (this.form.invalid || this.saving()) {
      this.form.markAllAsTouched();
      return;
    }
    this.saving.set(true);
    const { name, expiresDays } = this.form.getRawValue();
    const body: HandlersCreateMCPTokenRequest = { name };
    if (expiresDays != null) {
      body.expiresDays = expiresDays;
    }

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
