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
  templateUrl: './role-detail.component.html',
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
