import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { Tag } from 'primeng/tag';

import { HouseholdDetail, HouseholdInvitation, HouseholdMember, HouseholdsService } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { UserAvatarComponent } from '@shared/components/user-avatar/user-avatar.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';

/** Errors of the invite endpoint with a dedicated message. */
const INVITE_ERRORS: Record<string, string> = {
  'household-invitee-not-found': 'household.errors.inviteeNotFound',
  'household-cannot-invite-self': 'household.errors.inviteSelf',
  'household-already-member': 'household.errors.alreadyMember',
  'household-invitation-already-pending': 'household.errors.alreadyPending',
};

/** Members of a household, their roles, and invitations (managed by owner/admins). */
@Component({
  selector: 'app-household-members',
  imports: [FormsModule, TranslatePipe, ButtonModule, InputText, Tag, UserAvatarComponent, LocalDatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './household-members.component.html',
})
export class HouseholdMembersComponent {
  private readonly api = inject(HouseholdsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  readonly household = input.required<HouseholdDetail>();
  readonly me = input('');
  /** Emitted after any change so the page reloads the household. */
  readonly changed = output<void>();

  protected email = '';
  protected readonly canManage = computed(() => ['owner', 'admin'].includes(this.household().myRole ?? ''));

  protected invite(): void {
    const email = this.email.trim();
    const id = this.household().id;
    if (!email || !id) {
      return;
    }
    this.api.inviteToHousehold(id, { email }).subscribe({
      next: () => {
        this.email = '';
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('household.invited', { email }),
        });
        this.changed.emit();
      },
      error: (err: ApiError) => this.error(err, INVITE_ERRORS[err.code ?? '']),
    });
  }

  protected cancelInvitation(inv: HouseholdInvitation): void {
    const id = this.household().id;
    if (!id || !inv.id) {
      return;
    }
    this.api.cancelHouseholdInvitation(id, inv.id).subscribe({
      next: () => this.changed.emit(),
      error: (err: ApiError) => this.error(err),
    });
  }

  protected toggleAdmin(m: HouseholdMember): void {
    const id = this.household().id;
    if (!id || !m.userId) {
      return;
    }
    this.api.setHouseholdMemberRole(id, m.userId, { role: m.role === 'admin' ? 'member' : 'admin' }).subscribe({
      next: () => this.changed.emit(),
      error: (err: ApiError) => this.error(err),
    });
  }

  protected removeMember(m: HouseholdMember): void {
    const id = this.household().id;
    this.confirmation.confirm({
      header: this.translate.instant('household.removeHeader'),
      message: this.translate.instant('household.removeConfirm', { name: m.userName }),
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.remove'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () =>
        id &&
        m.userId &&
        this.api.removeHouseholdMember(id, m.userId).subscribe({
          next: () => this.changed.emit(),
          error: (err: ApiError) => this.error(err),
        }),
    });
  }

  private error(err: ApiError, key?: string): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: key ? this.translate.instant(key) : apiErrorMessage(this.translate, err),
    });
  }
}
