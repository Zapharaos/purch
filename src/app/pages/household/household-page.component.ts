import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { ToggleSwitch } from 'primeng/toggleswitch';

import { HouseholdDetail, HouseholdInvitation, HouseholdsService } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { FormDetailSkeletonComponent } from '@shared/components/form-detail-skeleton/form-detail-skeleton.component';

import { HouseholdFeedComponent } from './household-feed.component';
import { HouseholdMembersComponent } from './household-members.component';

/**
 * Households: users supervising their purchases together (ported from flav's family
 * groups). Each member chooses which purchases are shared — all new ones by default
 * — and sees the others' shared purchases read-only, with per-member totals.
 */
@Component({
  selector: 'app-household-page',
  imports: [
    FormsModule,
    TranslatePipe,
    ButtonModule,
    InputText,
    ToggleSwitch,
    FormDetailSkeletonComponent,
    HouseholdFeedComponent,
    HouseholdMembersComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './household-page.component.html',
})
export class HouseholdPageComponent implements OnInit {
  private readonly api = inject(HouseholdsService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  /** `?id=` deep link to one household. */
  readonly idParam = input<string>(undefined, { alias: 'id' });

  protected readonly loading = signal(true);
  protected readonly households = signal<HouseholdDetail[]>([]);
  protected readonly invitations = signal<HouseholdInvitation[]>([]);
  protected readonly selectedId = signal<string | null>(null);
  protected readonly creating = signal(false);
  protected readonly renaming = signal(false);
  protected newName = '';
  protected rename = '';

  protected readonly me = computed(() => this.auth.currentUser()?.id ?? '');
  protected readonly selected = computed<HouseholdDetail | null>(
    () => this.households().find((h) => h.id === this.selectedId()) ?? this.households()[0] ?? null,
  );
  protected readonly canManage = computed(() => ['owner', 'admin'].includes(this.selected()?.myRole ?? ''));
  protected readonly isOwner = computed(() => this.selected()?.myRole === 'owner');
  protected readonly myMembership = computed(() => this.selected()?.members?.find((m) => m.userId === this.me()));

  ngOnInit(): void {
    this.selectedId.set(this.idParam() ?? null);
    this.load();
  }

  protected select(id: string | undefined): void {
    if (!id) {
      return;
    }
    this.selectedId.set(id);
    this.renaming.set(false);
    void this.router.navigate([], { relativeTo: this.route, queryParams: { id }, replaceUrl: true });
  }

  protected create(): void {
    const name = this.newName.trim();
    if (!name) {
      return;
    }
    this.api.createHousehold({ name }).subscribe({
      next: (h) => {
        this.newName = '';
        this.creating.set(false);
        this.households.update((list) => [...list, h]);
        this.select(h.id);
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected startRename(): void {
    this.rename = this.selected()?.name ?? '';
    this.renaming.set(true);
  }

  protected saveRename(): void {
    const h = this.selected();
    const name = this.rename.trim();
    if (!h?.id || !name) {
      return;
    }
    this.api.renameHousehold(h.id, { name }).subscribe({
      next: () => {
        this.renaming.set(false);
        this.replace({ ...h, name });
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected setShareNew(share: boolean): void {
    const h = this.selected();
    if (!h?.id) {
      return;
    }
    this.api.setHouseholdPreferences(h.id, { shareNewPurchases: share }).subscribe({
      next: () =>
        this.replace({
          ...h,
          members: h.members?.map((m) => (m.userId === this.me() ? { ...m, shareNewPurchases: share } : m)),
        }),
      error: (err: ApiError) => this.error(err),
    });
  }

  protected leave(): void {
    const h = this.selected();
    this.confirmation.confirm({
      header: this.translate.instant('household.leaveHeader'),
      message: this.translate.instant('household.leaveConfirm', { name: h?.name }),
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('household.leave'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () =>
        h?.id &&
        this.api.leaveHousehold(h.id).subscribe({
          next: () => this.removeLocal(h.id!),
          error: (err: ApiError) =>
            this.error(err, err.code === 'household-last-admin-cannot-leave' ? 'household.errors.lastAdmin' : undefined),
        }),
    });
  }

  protected remove(): void {
    const h = this.selected();
    this.confirmation.confirm({
      header: this.translate.instant('household.deleteHeader'),
      message: this.translate.instant('household.deleteConfirm', { name: h?.name }),
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () =>
        h?.id &&
        this.api.deleteHousehold(h.id).subscribe({
          next: () => this.removeLocal(h.id!),
          error: (err: ApiError) => this.error(err),
        }),
    });
  }

  protected accept(inv: HouseholdInvitation): void {
    if (!inv.id) {
      return;
    }
    this.api.acceptHouseholdInvitation(inv.id).subscribe({
      next: (h) => {
        this.invitations.update((list) => list.filter((i) => i.id !== inv.id));
        this.households.update((list) => [...list, h]);
        this.select(h.id);
        this.toast('household.joined', { name: h.name });
      },
      error: (err: ApiError) => this.error(err),
    });
  }

  protected decline(inv: HouseholdInvitation): void {
    if (!inv.id) {
      return;
    }
    this.api.declineHouseholdInvitation(inv.id).subscribe({
      next: () => this.invitations.update((list) => list.filter((i) => i.id !== inv.id)),
      error: (err: ApiError) => this.error(err),
    });
  }

  /** Members panel changed something: reload the household. */
  protected refresh(): void {
    const id = this.selected()?.id;
    if (id) {
      this.api.getHousehold(id).subscribe({ next: (h) => this.replace(h), error: (err: ApiError) => this.error(err) });
    }
  }

  private load(): void {
    this.api.listHouseholds().subscribe({
      next: (list) => {
        this.households.set(list);
        this.loading.set(false);
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.error(err);
      },
    });
    this.api.listMyHouseholdInvitations().subscribe({ next: (i) => this.invitations.set(i), error: () => undefined });
  }

  private replace(h: HouseholdDetail): void {
    this.households.update((list) => list.map((x) => (x.id === h.id ? h : x)));
  }

  private removeLocal(id: string): void {
    this.households.update((list) => list.filter((h) => h.id !== id));
    this.selectedId.set(this.households()[0]?.id ?? null);
  }

  private toast(key: string, params?: Record<string, unknown>): void {
    this.messages.add({ severity: 'success', summary: this.translate.instant('toast.success'), detail: this.translate.instant(key, params) });
  }

  private error(err: ApiError, key?: string): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: key ? this.translate.instant(key) : apiErrorMessage(this.translate, err),
    });
  }
}
