import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { TableModule } from 'primeng/table';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputText } from 'primeng/inputtext';

import { RolesRole } from '@core/api';
import { AdminApiService, PERM } from '@core/admin';
import { ApiError, AuthService } from '@core/auth';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';

@Component({
  selector: 'app-admin-roles-list',
  imports: [
    ReactiveFormsModule,
    TranslatePipe,
    TableModule,
    ButtonModule,
    Dialog,
    InputText,
    ListSkeletonComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './roles-list.component.html',
})
export class RolesListComponent implements OnInit {
  private readonly api = inject(AdminApiService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  protected readonly canCreate = this.auth.hasPermission(PERM.roles.create);
  protected readonly canUpdate = this.auth.hasPermission(PERM.roles.update);
  protected readonly canDelete = this.auth.hasPermission(PERM.roles.delete);

  protected readonly roles = signal<RolesRole[]>([]);
  protected readonly loading = signal(true);
  protected readonly dialogOpen = signal(false);
  protected readonly editingId = signal<string | null>(null);
  protected readonly saving = signal(false);

  protected readonly form = new FormGroup({
    name: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    isAddedByDefault: new FormControl(false, { nonNullable: true }),
  });

  ngOnInit(): void {
    this.load();
  }

  protected open(role: RolesRole): void {
    if (role.id) void this.router.navigate(['/admin/security/roles', role.id]);
  }

  protected openCreate(): void {
    this.editingId.set(null);
    this.form.reset({ name: '', isAddedByDefault: false });
    this.dialogOpen.set(true);
  }

  protected openEdit(role: RolesRole): void {
    this.editingId.set(role.id ?? null);
    this.form.setValue({ name: role.name ?? '', isAddedByDefault: !!role.isAddedByDefault });
    this.dialogOpen.set(true);
  }

  protected save(): void {
    if (this.form.invalid || this.saving()) return;
    this.saving.set(true);
    const data = this.form.getRawValue();
    const id = this.editingId();
    const req$ = id ? this.api.updateRole(id, data) : this.api.createRole(data);
    req$.subscribe({
      next: () => {
        this.saving.set(false);
        this.dialogOpen.set(false);
        this.toast(id ? 'admin.roles.updated' : 'admin.roles.created');
        this.load();
      },
      error: (err: ApiError) => { this.saving.set(false); this.error(err); },
    });
  }

  protected confirmDelete(role: RolesRole): void {
    this.confirmation.confirm({
      header: this.translate.instant('admin.roles.deleteConfirmHeader'),
      message: this.translate.instant('admin.roles.deleteConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('admin.common.delete'),
      rejectLabel: this.translate.instant('admin.common.cancel'),
      accept: () => {
        this.api.deleteRole(role.id!).subscribe({
          next: () => { this.toast('admin.roles.deleted'); this.load(); },
          error: (err: ApiError) => this.error(err),
        });
      },
    });
  }

  private load(): void {
    this.api.listRoles().subscribe({
      next: (roles) => {
        this.roles.set(roles);
        this.loading.set(false);
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.error(err);
      },
    });
  }

  private toast(key: string): void {
    this.messages.add({ severity: 'success', summary: this.translate.instant('toast.success'), detail: this.translate.instant(key) });
  }
  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: err.code || this.translate.instant('errors.generic') });
  }
}
