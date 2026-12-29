import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { InputText } from 'primeng/inputtext';
import { ButtonModule } from 'primeng/button';

import { UsersUserUpdateSelf } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { UserAvatarComponent } from '@shared/components/user-avatar/user-avatar.component';
import { applyServerFieldError } from '@shared/utils/server-errors';

@Component({
  selector: 'app-account',
  imports: [ReactiveFormsModule, RouterLink, TranslatePipe, InputText, ButtonModule, UserAvatarComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './account.component.html',
})
export class AccountComponent {
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  protected readonly saving = signal(false);
  protected readonly deleting = signal(false);
  protected readonly loggingOut = signal(false);
  protected readonly uploadingAvatar = signal(false);

  protected readonly user = this.auth.currentUser;
  protected readonly avatarVersion = this.auth.avatarVersion;
  protected readonly roles = signal<string[]>([]);
  protected readonly isSso = this.auth.isSso;

  protected readonly form = new FormGroup({
    firstName: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    lastName: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
  });

  constructor() {
    const user = this.auth.currentUser();
    if (user) {
      this.form.setValue({
        firstName: user.firstName ?? '',
        lastName: user.lastName ?? '',
      });
      this.roles.set((user.roles ?? []).map((r) => r.name ?? '').filter((n) => n.length > 0));
    }
  }

  protected isInvalid(control: 'firstName' | 'lastName'): boolean {
    const c = this.form.controls[control];
    return c.invalid && (c.touched || c.dirty);
  }

  protected save(): void {
    if (this.form.invalid || this.saving()) {
      this.form.markAllAsTouched();
      return;
    }
    this.saving.set(true);
    const update: UsersUserUpdateSelf = this.form.getRawValue();

    this.auth.updateProfile(update).subscribe({
      next: () => {
        this.saving.set(false);
        this.form.markAsPristine();
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('profile.updated'),
        });
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        if (!applyServerFieldError(this.form, err, this.translate)) {
          this.messages.add({
            severity: 'error',
            summary: this.translate.instant('toast.error'),
            detail: apiErrorMessage(this.translate, err),
          });
        }
      },
    });
  }

  protected displayName(): string {
    const u = this.user();
    return `${u?.firstName ?? ''} ${u?.lastName ?? ''}`.trim();
  }

  /** Handle a file picked from the hidden <input type="file">. */
  protected onAvatarSelected(event: Event): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // allow re-selecting the same file later
    if (!file || this.uploadingAvatar()) {
      return;
    }
    this.uploadingAvatar.set(true);
    this.auth.uploadAvatar(file).subscribe({
      next: () => {
        this.uploadingAvatar.set(false);
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('profile.avatarUpdated'),
        });
      },
      error: (err: ApiError) => {
        this.uploadingAvatar.set(false);
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail: apiErrorMessage(this.translate, err),
        });
      },
    });
  }

  protected removeAvatar(): void {
    if (this.uploadingAvatar()) {
      return;
    }
    this.uploadingAvatar.set(true);
    this.auth.deleteAvatar().subscribe({
      next: () => {
        this.uploadingAvatar.set(false);
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant('profile.avatarRemoved'),
        });
      },
      error: (err: ApiError) => {
        this.uploadingAvatar.set(false);
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail: apiErrorMessage(this.translate, err),
        });
      },
    });
  }

  protected logout(): void {
    if (this.loggingOut()) {
      return;
    }
    this.loggingOut.set(true);
    this.auth.logout().subscribe({
      next: () => this.leave('shell.loggedOut'),
      error: () => this.leave('shell.loggedOut'),
    });
  }

  protected confirmDelete(): void {
    this.confirmation.confirm({
      header: this.translate.instant('profile.deleteConfirmHeader'),
      message: this.translate.instant('profile.deleteConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('common.delete'),
      rejectLabel: this.translate.instant('common.cancel'),
      accept: () => this.deleteAccount(),
    });
  }

  private deleteAccount(): void {
    this.deleting.set(true);
    this.auth.deleteAccount().subscribe({
      next: () => this.leave('profile.deleted'),
      error: () => this.leave('profile.deleted'),
    });
  }

  private leave(detailKey: string): void {
    this.messages.add({
      severity: 'info',
      summary: this.translate.instant('toast.info'),
      detail: this.translate.instant(detailKey),
    });
    void this.router.navigateByUrl('/login');
  }
}
