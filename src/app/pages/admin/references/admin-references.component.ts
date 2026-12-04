import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Tag } from 'primeng/tag';

import { PurchasesSharedReferenceWithUsage, ReferencesService } from '@core/api';
import { PERM } from '@core/admin';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { normalize } from '@core/search/command-match';
import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { ReferenceStore } from '@shared/references/reference-store.service';
import { SHARED_REFERENCE_KINDS, SharedReferenceKind } from '@shared/vocab/vocab';

const SHARED = new Set<string>(SHARED_REFERENCE_KINDS);

/**
 * Admin curation of the shared (crowd-sourced) reference catalogues. Per kind:
 * rename, lock/unlock (freezing user mutations), merge duplicates onto a target
 * (repoints usages then deletes the source), delete, and manage the logo. Reached
 * at `/admin/references/{kind}`; gated by the `admin.references.*` permissions.
 */
@Component({
  selector: 'app-admin-references',
  imports: [FormsModule, RouterLink, TranslatePipe, ButtonModule, Dialog, InputText, Select, Tag, ReferenceLogoComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './admin-references.component.html',
})
export class AdminReferencesComponent {
  private readonly api = inject(ReferencesService);
  private readonly store = inject(ReferenceStore);
  private readonly auth = inject(AuthService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  /** Route param; falls back to the first shared kind if an unknown value is hit. */
  readonly kind = input.required<string>();
  protected readonly currentKind = computed<SharedReferenceKind>(() =>
    SHARED.has(this.kind()) ? (this.kind() as SharedReferenceKind) : SHARED_REFERENCE_KINDS[0],
  );

  protected readonly kinds = SHARED_REFERENCE_KINDS;

  protected readonly canUpdate = this.auth.hasPermission(PERM.references.update);
  protected readonly canDelete = this.auth.hasPermission(PERM.references.delete);

  protected readonly items = signal<PurchasesSharedReferenceWithUsage[]>([]);
  protected readonly loading = signal(false);
  /** Free-text filter over the current catalogue (accent/case-insensitive). */
  protected readonly filter = signal('');
  protected readonly filtered = computed(() => {
    const q = normalize(this.filter()).trim();
    return q ? this.items().filter((r) => normalize(r.name ?? '').includes(q)) : this.items();
  });
  protected readonly busyId = signal<string | null>(null);

  // Rename dialog
  protected readonly renameOpen = signal(false);
  protected readonly renameTarget = signal<PurchasesSharedReferenceWithUsage | null>(null);
  protected renameName = '';

  // Merge dialog
  protected readonly mergeOpen = signal(false);
  protected readonly mergeSource = signal<PurchasesSharedReferenceWithUsage | null>(null);
  protected mergeTargetId: string | null = null;
  protected readonly mergeSaving = signal(false);
  /** Every other reference of the same kind — candidate merge targets. */
  protected readonly mergeCandidates = computed(() =>
    this.items()
      .filter((r) => r.id && r.id !== this.mergeSource()?.id)
      .map((r) => ({ id: r.id, label: r.name ?? '' })),
  );

  constructor() {
    // Reload whenever the route's kind changes (component is reused across kinds).
    effect(() => {
      this.currentKind();
      this.filter.set('');
      this.load();
    });
  }

  private load(): void {
    this.loading.set(true);
    this.api.adminListSharedReferences(this.currentKind()).subscribe({
      next: (refs) => {
        this.items.set(refs);
        this.loading.set(false);
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.error(err);
      },
    });
  }

  protected initial(name?: string): string {
    return (name?.[0] ?? '?').toUpperCase();
  }

  // ── Rename ─────────────────────────────────────────────────────────────────
  protected openRename(ref: PurchasesSharedReferenceWithUsage): void {
    this.renameTarget.set(ref);
    this.renameName = ref.name ?? '';
    this.renameOpen.set(true);
  }

  protected saveRename(): void {
    const ref = this.renameTarget();
    const name = this.renameName.trim();
    if (!ref?.id || !name || this.busyId()) {
      return;
    }
    this.busyId.set(ref.id);
    this.api.adminUpdateSharedReference(this.currentKind(), ref.id, { name }).subscribe({
      next: () => {
        this.busyId.set(null);
        this.renameOpen.set(false);
        this.toast('admin.references.renamed');
        this.afterMutation();
      },
      error: (err: ApiError) => {
        this.busyId.set(null);
        this.error(err);
      },
    });
  }

  // ── Lock ────────────────────────────────────────────────────────────────────
  protected toggleLock(ref: PurchasesSharedReferenceWithUsage): void {
    if (!ref.id || this.busyId()) {
      return;
    }
    const locked = !ref.locked;
    this.busyId.set(ref.id);
    this.api.adminSetSharedReferenceLocked(this.currentKind(), ref.id, { locked }).subscribe({
      next: () => {
        this.busyId.set(null);
        this.toast(locked ? 'admin.references.locked' : 'admin.references.unlocked');
        this.load();
      },
      error: (err: ApiError) => {
        this.busyId.set(null);
        this.error(err);
      },
    });
  }

  // ── Merge ─────────────────────────────────────────────────────────────────
  protected openMerge(ref: PurchasesSharedReferenceWithUsage): void {
    this.mergeSource.set(ref);
    this.mergeTargetId = null;
    this.mergeOpen.set(true);
  }

  protected saveMerge(): void {
    const source = this.mergeSource();
    const targetId = this.mergeTargetId;
    if (!source?.id || !targetId || this.mergeSaving()) {
      return;
    }
    this.mergeSaving.set(true);
    this.api.adminMergeSharedReferences(this.currentKind(), source.id, { targetId }).subscribe({
      next: () => {
        this.mergeSaving.set(false);
        this.mergeOpen.set(false);
        this.toast('admin.references.merged');
        this.afterMutation();
      },
      error: (err: ApiError) => {
        this.mergeSaving.set(false);
        this.error(err);
      },
    });
  }

  // ── Delete ──────────────────────────────────────────────────────────────────
  protected confirmDelete(ref: PurchasesSharedReferenceWithUsage): void {
    if (!ref.id) {
      return;
    }
    this.confirmation.confirm({
      header: this.translate.instant('admin.references.deleteConfirmHeader'),
      message: this.translate.instant('admin.references.deleteConfirm', { name: ref.name }),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('admin.common.delete'),
      rejectLabel: this.translate.instant('admin.common.cancel'),
      accept: () => {
        this.api.adminDeleteSharedReference(this.currentKind(), ref.id!).subscribe({
          next: () => {
            this.toast('admin.references.deleted');
            this.afterMutation();
          },
          error: (err: ApiError) => this.error(err),
        });
      },
    });
  }

  // ── Logo ──────────────────────────────────────────────────────────────────
  protected onLogoSelected(event: Event, ref: PurchasesSharedReferenceWithUsage): void {
    const el = event.target as HTMLInputElement;
    const file = el.files?.[0];
    if (!file || !ref.id) {
      return;
    }
    this.api.adminUploadSharedReferenceLogo(this.currentKind(), ref.id, file).subscribe({
      next: () => {
        el.value = '';
        this.toast('admin.references.logoUploaded');
        this.load();
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected removeLogo(ref: PurchasesSharedReferenceWithUsage): void {
    if (!ref.id) {
      return;
    }
    this.confirmation.confirm({
      header: this.translate.instant('admin.references.logoRemoveHeader'),
      message: this.translate.instant('admin.references.logoRemoveConfirm', { name: ref.name }),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('admin.common.delete'),
      rejectLabel: this.translate.instant('admin.common.cancel'),
      accept: () => {
        this.api.adminDeleteSharedReferenceLogo(this.currentKind(), ref.id!).subscribe({
          next: () => {
            this.toast('admin.references.logoRemoved');
            this.load();
          },
          error: (err: ApiError) => this.error(err),
        });
      },
    });
  }

  /** Reload the list and refresh the app-wide store (names/ids may have changed). */
  private afterMutation(): void {
    this.load();
    this.store.reloadShared(this.currentKind()).subscribe();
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
