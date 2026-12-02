import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Tag } from 'primeng/tag';

import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { PaymentsAccount, PaymentsAccountInput, PaymentsService } from '@core/api';
import { AccountLogoComponent } from '@shared/components/account-logo/account-logo.component';
import { PaymentAccountStore } from '@shared/payments/payment-account-store.service';

type PaymentAccount = PaymentsAccount;
type PaymentAccountKind = 'bank' | 'card' | 'current' | 'wallet';

const KINDS: { kind: PaymentAccountKind; icon: string }[] = [
  { kind: 'bank', icon: 'pi-building-columns' },
  { kind: 'card', icon: 'pi-credit-card' },
  { kind: 'current', icon: 'pi-wallet' },
  { kind: 'wallet', icon: 'pi-mobile' },
];
type AccountForm = Required<Pick<PaymentsAccountInput, 'kind' | 'name' | 'network' | 'cardType' | 'last4' | 'color' | 'archived'>> &
  Pick<PaymentsAccountInput, 'parentId'>;

const NETWORKS = ['visa', 'mastercard', 'amex', 'cb', 'other'] as const;
const CARD_TYPES = ['debit', 'credit', 'prepaid', 'virtual'] as const;

/**
 * The user's own banks and cards (private). A card can be attached to a bank;
 * payments of a purchase then reference a card (or a bank, for a transfer).
 */
@Component({
  selector: 'app-payment-accounts',
  imports: [FormsModule, NgTemplateOutlet, TranslatePipe, ButtonModule, InputText, Select, Tag, AccountLogoComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './payment-accounts.component.html',
})
export class PaymentAccountsComponent implements OnInit {
  private readonly api = inject(PaymentsService);
  protected readonly store = inject(PaymentAccountStore);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  protected readonly kinds = KINDS;
  protected readonly banks = computed(() => this.store.accounts().filter((a) => a.kind === 'bank'));
  /** Archived accounts (any kind), listed in a collapsible section. */
  protected readonly archived = computed(() => this.store.accounts().filter((a) => a.archived));
  protected readonly showArchived = signal(false);
  /**
   * Active cards grouped under their bank; cards without bank in a trailing group.
   * An archived bank still heads its active cards.
   */
  protected readonly groups = computed(() => {
    const all = this.store.accounts();
    // Cards and current accounts both hang under their bank.
    const cards = all.filter((a) => (a.kind === 'card' || a.kind === 'current') && !a.archived);
    const groups: { bank: PaymentAccount | null; cards: PaymentAccount[] }[] = this.banks()
      .map((b) => ({ bank: b, cards: cards.filter((c) => c.parentId === b.id) }))
      .filter((g) => !g.bank.archived || g.cards.length);
    const orphans = cards.filter((c) => !c.parentId || !all.some((b) => b.id === c.parentId));
    if (orphans.length) {
      groups.push({ bank: null, cards: orphans });
    }
    return groups;
  });

  /** E-wallets (PayPal balance…), listed apart from the banks. */
  protected readonly wallets = computed(() => this.store.accounts().filter((a) => a.kind === 'wallet' && !a.archived));

  /** Whether the edited kind has a parent bank / last 4 characters. */
  protected hasBank(): boolean {
    return this.form.kind === 'card' || this.form.kind === 'current';
  }

  protected readonly bankOptions = computed(() => [
    { label: this.translate.instant('paymentAccounts.noBank'), value: null },
    ...this.banks()
      .filter((b) => !b.archived || b.id === this.form.parentId)
      .map((b) => ({ label: b.name ?? '', value: b.id })),
  ]);
  protected readonly networkOptions = computed(() =>
    NETWORKS.map((n) => ({ label: this.translate.instant('paymentAccounts.network.' + n), value: n })),
  );
  protected readonly cardTypeOptions = computed(() =>
    CARD_TYPES.map((t) => ({ label: this.translate.instant('paymentAccounts.cardType.' + t), value: t })),
  );

  protected readonly saving = signal(false);
  protected readonly editingId = signal<string | null>(null);

  protected form: AccountForm = this.blank('card');

  ngOnInit(): void {
    this.store.load(true);
  }

  protected namePlaceholder(): string {
    const k = this.form.kind[0].toUpperCase() + this.form.kind.slice(1);
    return 'paymentAccounts.namePlaceholder' + k;
  }

  private blank(kind: PaymentAccountKind, parentId?: string): AccountForm {
    return { kind, parentId, name: '', network: '', cardType: '', last4: '', color: '', archived: false };
  }

  protected startNew(kind: PaymentAccountKind, parentId?: string): void {
    this.editingId.set(null);
    this.form = this.blank(kind, parentId);
  }

  protected edit(a: PaymentAccount): void {
    this.editingId.set(a.id ?? null);
    this.form = this.toForm(a);
  }

  private toForm(a: PaymentAccount): AccountForm {
    return {
      kind: a.kind ?? 'card',
      parentId: a.parentId,
      name: a.name ?? '',
      network: a.network ?? '',
      cardType: a.cardType ?? '',
      last4: a.last4 ?? '',
      color: a.color ?? '',
      archived: !!a.archived,
    };
  }

  protected cancel(): void {
    this.startNew('card');
  }

  protected save(): void {
    if (!this.form.name.trim() || this.saving()) {
      return;
    }
    this.saving.set(true);
    const id = this.editingId();
    const req = id ? this.api.updatePaymentAccount(id, this.form) : this.api.createPaymentAccount(this.form);
    req.subscribe({
      next: () => {
        this.saving.set(false);
        this.toast(id ? 'paymentAccounts.updated' : 'paymentAccounts.created');
        this.startNew(this.form.kind as PaymentAccountKind);
        this.store.load(true);
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        this.error(err);
      },
    });
  }

  protected remove(a: PaymentAccount): void {
    this.confirmation.confirm({
      header: this.translate.instant('paymentAccounts.deleteConfirmHeader'),
      message: this.translate.instant('paymentAccounts.deleteConfirm', { name: a.name }),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () =>
        this.api.deletePaymentAccount(a.id!).subscribe({
          next: () => {
            this.toast('paymentAccounts.deleted');
            this.store.load(true);
          },
          error: (err: ApiError) => (err.status === 409 ? this.suggestArchive(a) : this.error(err)),
        }),
    });
  }

  /** The account is used by payments: offer to archive it instead of deleting it. */
  private suggestArchive(a: PaymentAccount): void {
    this.confirmation.confirm({
      header: this.translate.instant('paymentAccounts.inUseHeader'),
      message: this.translate.instant('paymentAccounts.inUseMessage', { name: a.name }),
      icon: 'pi pi-box',
      acceptLabel: this.translate.instant('paymentAccounts.archive'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => {
        if (!a.archived) {
          this.toggleArchived(a);
        }
      },
    });
  }

  protected toggleArchived(a: PaymentAccount): void {
    this.api.updatePaymentAccount(a.id!, { ...this.toForm(a), archived: !a.archived }).subscribe({
      next: () => {
        this.toast(a.archived ? 'paymentAccounts.unarchivedToast' : 'paymentAccounts.archivedToast');
        this.store.load(true);
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected onLogoSelected(event: Event, a: PaymentAccount): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file || !a.id) {
      return;
    }
    this.api.uploadPaymentAccountLogo(a.id, file).subscribe({
      next: () => {
        this.toast('paymentAccounts.logoUploaded');
        this.store.load(true);
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected removeLogo(a: PaymentAccount): void {
    if (!a.id) {
      return;
    }
    this.api.deletePaymentAccountLogo(a.id).subscribe({
      next: () => this.store.load(true),
      error: (err: ApiError) => this.error(err),
    });
  }

  private toast(key: string): void {
    this.messages.add({ severity: 'success', summary: this.translate.instant('toast.success'), detail: this.translate.instant(key) });
  }
  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: apiErrorMessage(this.translate, err) });
  }
}
