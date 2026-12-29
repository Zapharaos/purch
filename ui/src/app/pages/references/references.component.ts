import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { ColorPicker } from 'primeng/colorpicker';
import { InputText } from 'primeng/inputtext';
import { Tag } from 'primeng/tag';

import { PurchasesReference, PurchasesSharedReference, ReferencesService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { normalize } from '@core/search/command-match';
import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { PaymentAccountsComponent } from './payment-accounts.component';
import { ReferenceStore } from '@shared/references/reference-store.service';
import {
  PRIVATE_REFERENCE_KINDS,
  PrivateReferenceKind,
  SHARED_REFERENCE_KINDS,
  SharedReferenceKind,
} from '@shared/vocab/vocab';

type ReferenceKind = PrivateReferenceKind | SharedReferenceKind;

/** All reference kinds in one tab bar (private first, then the shared catalogues). */
const ALL_KINDS: readonly ReferenceKind[] = [...PRIVATE_REFERENCE_KINDS, ...SHARED_REFERENCE_KINDS];
const PRIVATE = new Set<ReferenceKind>(PRIVATE_REFERENCE_KINDS);

const DEFAULT_COLOR = '#6366f1';

/**
 * Reference management. Private kinds (category, tag) are per-user with a colour
 * and full CRUD; shared kinds (brand, platform, cashbacker, payment_method) are
 * the global catalogue — listed here with find-or-create and logo upload (curated
 * further by admins). Shared refs can also be created inline from the forms.
 */
@Component({
  selector: 'app-references',
  imports: [FormsModule, TranslatePipe, ButtonModule, ColorPicker, InputText, Tag, ReferenceLogoComponent, PaymentAccountsComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './references.component.html',
  styles: [
    `
      /* Make the color swatch match the height of the adjacent input/button. */
      :host ::ng-deep .p-colorpicker,
      :host ::ng-deep .p-colorpicker-preview {
        width: 2rem;
        height: 2rem;
        display: block;
      }
    `,
  ],
})
export class ReferencesComponent implements OnInit {
  private readonly api = inject(ReferencesService);
  private readonly store = inject(ReferenceStore);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  protected readonly defaultColor = DEFAULT_COLOR;
  protected readonly kinds = ALL_KINDS;

  protected readonly kind = signal<ReferenceKind>('category');
  protected readonly showAccounts = signal(false);
  protected readonly isPrivate = computed(() => PRIVATE.has(this.kind()));

  protected readonly privateItems = signal<PurchasesReference[]>([]);
  protected readonly sharedItems = signal<PurchasesSharedReference[]>([]);
  protected readonly saving = signal(false);
  /** Free-text filter over the current tab's list (accent/case-insensitive). */
  protected readonly filter = signal('');
  protected readonly filteredPrivate = computed(() => filterByName(this.privateItems(), this.filter()));
  protected readonly filteredShared = computed(() => filterByName(this.sharedItems(), this.filter()));

  protected newName = '';
  protected newColor = DEFAULT_COLOR;

  /** PrimeNG's color picker omits the leading `#`; the backend expects `#RRGGBB`. */
  protected get pickerColor(): string {
    return this.newColor.replace('#', '');
  }
  protected set pickerColor(value: string) {
    this.newColor = value ? (value.startsWith('#') ? value : `#${value}`) : DEFAULT_COLOR;
  }

  ngOnInit(): void {
    this.load();
  }

  protected selectKind(kind: ReferenceKind): void {
    const wasAccounts = this.showAccounts();
    this.showAccounts.set(false);
    this.filter.set('');
    if (this.kind() === kind && !wasAccounts) {
      return;
    }
    this.kind.set(kind);
    this.newName = '';
    this.load();
  }

  private load(): void {
    if (this.isPrivate()) {
      this.api
        .listReferences(this.kind() as PrivateReferenceKind)
        .subscribe((refs) => this.privateItems.set(refs));
    } else {
      this.api
        .listSharedReferences(this.kind() as SharedReferenceKind)
        .subscribe((refs) => this.sharedItems.set(refs));
    }
  }

  protected add(): void {
    const name = this.newName.trim();
    if (!name || this.saving()) {
      return;
    }
    this.saving.set(true);
    if (this.isPrivate()) {
      const kind = this.kind() as PrivateReferenceKind;
      this.api.createReference(kind, { name, color: this.newColor }).subscribe({
        next: () => {
          this.saving.set(false);
          this.newName = '';
          this.newColor = DEFAULT_COLOR;
          this.toast('references.created');
          this.load();
          this.store.reloadPrivate(kind).subscribe();
        },
        error: (err: ApiError) => {
          this.saving.set(false);
          this.error(err);
        },
      });
    } else {
      const kind = this.kind() as SharedReferenceKind;
      this.api.resolveSharedReference(kind, { name }).subscribe({
        next: () => {
          this.saving.set(false);
          this.newName = '';
          this.toast('references.resolved');
          this.load();
          this.store.reloadShared(kind).subscribe();
        },
        error: (err: ApiError) => {
          this.saving.set(false);
          this.error(err);
        },
      });
    }
  }

  protected deletePrivate(ref: PurchasesReference): void {
    this.confirmation.confirm({
      header: this.translate.instant('references.deleteConfirmHeader'),
      message: this.translate.instant('references.deleteConfirm', { name: ref.name }),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => {
        if (!ref.id) {
          return;
        }
        const kind = this.kind() as PrivateReferenceKind;
        this.api.deleteReference(kind, ref.id).subscribe({
          next: () => {
            this.toast('references.deleted');
            this.load();
            this.store.reloadPrivate(kind).subscribe();
          },
          error: (err: ApiError) => this.error(err),
        });
      },
    });
  }

  protected onLogoSelected(event: Event, ref: PurchasesSharedReference): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file || !ref.id) {
      return;
    }
    this.api.uploadSharedReferenceLogo(this.kind() as SharedReferenceKind, ref.id, file).subscribe({
      next: () => {
        input.value = '';
        this.toast('references.logoUploaded');
        this.load();
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected initial(name?: string): string {
    return (name?.[0] ?? '?').toUpperCase();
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

function filterByName<T extends { name?: string }>(items: T[], query: string): T[] {
  const q = normalize(query).trim();
  return q ? items.filter((i) => normalize(i.name ?? '').includes(q)) : items;
}
