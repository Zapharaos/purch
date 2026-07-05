import { ChangeDetectionStrategy, Component, computed, inject, input, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, FormsModule, ReactiveFormsModule, Validators } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { InputText } from 'primeng/inputtext';
import { ButtonModule } from 'primeng/button';
import { Select } from 'primeng/select';

import { PermissionsPermission, RolesRole, UsersUser } from '@core/api';
import { AdminApiService, PERM } from '@core/admin';
import { ApiError, AuthService } from '@core/auth';

@Component({
  selector: 'app-admin-role-detail',
  imports: [FormsModule, ReactiveFormsModule, RouterLink, TranslatePipe, InputText, ButtonModule, Select],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="flex flex-col gap-6">
      <a routerLink="/admin/security/roles" class="inline-flex items-center gap-1.5 text-sm text-surface-500 hover:text-primary-500 w-fit">
        <i class="pi pi-arrow-left text-xs"></i>{{ 'admin.common.back' | translate }}
      </a>

      <!-- Info -->
      <section class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
        <h2 class="text-base font-semibold m-0 mb-5">{{ 'admin.roles.info' | translate }}</h2>
        <form [formGroup]="infoForm" (ngSubmit)="saveInfo()" class="flex flex-col gap-4 max-w-md">
          <div class="flex flex-col gap-1.5">
            <label for="roleName" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.roles.name' | translate }}</label>
            <input pInputText id="roleName" formControlName="name" class="w-full" [readonly]="!canUpdate" />
          </div>
          <label class="flex items-center gap-2.5 select-none" [class.cursor-pointer]="canUpdate">
            <input type="checkbox" class="h-4 w-4 rounded accent-primary-500" formControlName="isAddedByDefault" [attr.disabled]="canUpdate ? null : true" />
            <span class="text-sm">{{ 'admin.roles.isDefault' | translate }}</span>
          </label>
          @if (canUpdate) {
            <div class="flex justify-end">
              <p-button type="submit" size="small" [label]="'admin.common.save' | translate" [loading]="savingInfo()" [disabled]="savingInfo() || infoForm.invalid || infoForm.pristine" />
            </div>
          }
        </form>
      </section>

      <!-- Permissions -->
      @if (canPermsList) {
        <section class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
          <div class="flex flex-col gap-0.5 mb-5">
            <h2 class="text-base font-semibold m-0">{{ 'admin.roles.permissions' | translate }}</h2>
            <p class="text-xs text-surface-500 m-0">{{ 'admin.roles.permissionsDesc' | translate }}</p>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-x-6 gap-y-2.5 max-h-96 overflow-auto">
            @for (perm of allPermissions(); track perm.id) {
              <label class="flex items-start gap-2.5 cursor-pointer select-none">
                <input type="checkbox" class="mt-0.5 h-4 w-4 rounded accent-primary-500 shrink-0"
                  [checked]="selectedPermIds().has(perm.id!)" [disabled]="!canPermsUpdate" (change)="togglePerm(perm)" />
                <span class="flex flex-col">
                  <span class="text-xs font-mono">{{ perm.value }}</span>
                  @if (perm.description) { <span class="text-[11px] text-surface-500">{{ perm.description }}</span> }
                </span>
              </label>
            }
          </div>
          @if (canPermsUpdate) {
            <div class="flex justify-end mt-5">
              <p-button size="small" [label]="'admin.common.save' | translate" [loading]="savingPerms()" [disabled]="savingPerms()" (onClick)="savePerms()" />
            </div>
          }
        </section>
      }

      <!-- Members -->
      @if (canUsersList) {
        <section class="rounded-xl border border-surface-200 dark:border-surface-800 bg-surface-0 dark:bg-surface-900/40 p-6 sm:p-8">
          <div class="flex flex-col gap-0.5 mb-5">
            <h2 class="text-base font-semibold m-0">{{ 'admin.roles.members' | translate }}</h2>
            <p class="text-xs text-surface-500 m-0">{{ 'admin.roles.membersDesc' | translate }}</p>
          </div>

          @if (canUsersAdd && candidates().length) {
            <div class="flex gap-2 mb-5 max-w-md">
              <p-select
                [options]="candidates()"
                [(ngModel)]="selectedUserId"
                optionLabel="label"
                optionValue="id"
                [filter]="true"
                appendTo="body"
                [placeholder]="'admin.roles.addMember' | translate"
                styleClass="flex-1" />
              <p-button size="small" icon="pi pi-plus" [label]="'admin.roles.addMember' | translate" [disabled]="!selectedUserId || adding()" [loading]="adding()" (onClick)="addMember()" />
            </div>
          }

          <ul class="flex flex-col divide-y divide-surface-200 dark:divide-surface-800">
            @for (member of members(); track member.id) {
              <li class="flex items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
                <div class="flex flex-col min-w-0">
                  <span class="text-sm font-medium truncate">{{ member.firstName }} {{ member.lastName }}</span>
                  <span class="text-xs text-surface-500 truncate">{{ member.email }}</span>
                </div>
                @if (canUsersRemove) {
                  <p-button size="small" [text]="true" severity="danger" icon="pi pi-times" [label]="'admin.roles.removeMember' | translate" [loading]="removingId() === member.id" (onClick)="removeMember(member)" />
                }
              </li>
            } @empty {
              <li class="py-6 text-center text-sm text-surface-500">{{ 'admin.roles.noMembers' | translate }}</li>
            }
          </ul>
        </section>
      }
    </div>
  `,
})
export class RoleDetailComponent implements OnInit {
  private readonly api = inject(AdminApiService);
  private readonly auth = inject(AuthService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  readonly id = input.required<string>();

  protected readonly canUpdate = this.auth.hasPermission(PERM.roles.update);
  protected readonly canPermsList = this.auth.hasPermission(PERM.roles.permissionsList);
  protected readonly canPermsUpdate = this.auth.hasPermission(PERM.roles.permissionsUpdate);
  protected readonly canUsersList = this.auth.hasPermission(PERM.roles.usersList);
  protected readonly canUsersAdd = this.auth.hasPermission(PERM.roles.usersUpdate);
  protected readonly canUsersRemove = this.auth.hasPermission(PERM.roles.usersDelete);

  protected readonly allPermissions = signal<PermissionsPermission[]>([]);
  protected readonly selectedPermIds = signal<Set<string>>(new Set());
  protected readonly members = signal<UsersUser[]>([]);
  private readonly allUsers = signal<UsersUser[]>([]);
  protected selectedUserId: string | null = null;

  protected readonly savingInfo = signal(false);
  protected readonly savingPerms = signal(false);
  protected readonly adding = signal(false);
  protected readonly removingId = signal<string | null>(null);

  /** Users not already members, formatted for the add-select. */
  protected readonly candidates = computed(() => {
    const memberIds = new Set(this.members().map((m) => m.id));
    return this.allUsers()
      .filter((u) => u.id && !memberIds.has(u.id))
      .map((u) => ({ id: u.id, label: `${u.firstName} ${u.lastName} · ${u.email}` }));
  });

  protected readonly infoForm = new FormGroup({
    name: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    isAddedByDefault: new FormControl(false, { nonNullable: true }),
  });

  ngOnInit(): void {
    const id = this.id();
    this.api.getRole(id).subscribe((role) => this.patchInfo(role));
    if (this.canPermsList) {
      this.api.listPermissions().subscribe((perms) => this.allPermissions.set(perms));
      this.api.getRolePermissions(id).subscribe((perms) =>
        this.selectedPermIds.set(new Set(perms.map((p) => p.id).filter((x): x is string => !!x))),
      );
    }
    if (this.canUsersList) {
      this.loadMembers();
      if (this.canUsersAdd) {
        this.api.listUsers().subscribe((users) => this.allUsers.set(users));
      }
    }
  }

  protected togglePerm(perm: PermissionsPermission): void {
    if (!perm.id) return;
    const next = new Set(this.selectedPermIds());
    next.has(perm.id) ? next.delete(perm.id) : next.add(perm.id);
    this.selectedPermIds.set(next);
  }

  protected saveInfo(): void {
    if (this.infoForm.invalid || this.savingInfo()) return;
    this.savingInfo.set(true);
    this.api.updateRole(this.id(), this.infoForm.getRawValue()).subscribe({
      next: (role) => { this.savingInfo.set(false); this.patchInfo(role); this.toast('admin.roles.updated'); },
      error: (err: ApiError) => { this.savingInfo.set(false); this.error(err); },
    });
  }

  protected savePerms(): void {
    this.savingPerms.set(true);
    this.api.setRolePermissions(this.id(), [...this.selectedPermIds()]).subscribe({
      next: () => { this.savingPerms.set(false); this.toast('admin.roles.permissionsSaved'); },
      error: (err: ApiError) => { this.savingPerms.set(false); this.error(err); },
    });
  }

  protected addMember(): void {
    const userId = this.selectedUserId;
    if (!userId || this.adding()) return;
    this.adding.set(true);
    this.api.addRoleUsers(this.id(), [userId]).subscribe({
      next: () => { this.adding.set(false); this.selectedUserId = null; this.toast('admin.roles.memberAdded'); this.loadMembers(); },
      error: (err: ApiError) => { this.adding.set(false); this.error(err); },
    });
  }

  protected removeMember(member: UsersUser): void {
    if (!member.id) return;
    this.removingId.set(member.id);
    this.api.removeRoleUsers(this.id(), [member.id]).subscribe({
      next: () => { this.removingId.set(null); this.toast('admin.roles.memberRemoved'); this.loadMembers(); },
      error: (err: ApiError) => { this.removingId.set(null); this.error(err); },
    });
  }

  private patchInfo(role: RolesRole): void {
    this.infoForm.setValue({ name: role.name ?? '', isAddedByDefault: !!role.isAddedByDefault });
    this.infoForm.markAsPristine();
  }

  private loadMembers(): void {
    this.api.getRoleUsers(this.id()).subscribe((users) => this.members.set(users));
  }

  private toast(key: string): void {
    this.messages.add({ severity: 'success', summary: this.translate.instant('toast.success'), detail: this.translate.instant(key) });
  }
  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: err.code || this.translate.instant('errors.generic') });
  }
}
