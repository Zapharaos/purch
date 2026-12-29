import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule, Validators } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { ConfirmationService, MessageService } from 'primeng/api';
import { TableModule } from 'primeng/table';
import { ButtonModule } from 'primeng/button';
import { Dialog } from 'primeng/dialog';
import { InputText } from 'primeng/inputtext';

import { PermissionsPermission } from '@core/api';
import { AdminApiService, PERM } from '@core/admin';
import { ApiError, AuthService } from '@core/auth';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';

@Component({
  selector: 'app-admin-permissions-list',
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
  templateUrl: './permissions-list.component.html',
})
export class PermissionsListComponent implements OnInit {
  private readonly api = inject(AdminApiService);
  private readonly auth = inject(AuthService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  private readonly confirmation = inject(ConfirmationService);

  protected readonly canCreate = this.auth.hasPermission(PERM.permissions.create);
  protected readonly canUpdate = this.auth.hasPermission(PERM.permissions.update);
  protected readonly canDelete = this.auth.hasPermission(PERM.permissions.delete);

  protected readonly permissions = signal<PermissionsPermission[]>([]);
  protected readonly loading = signal(true);
  protected readonly dialogOpen = signal(false);
  protected readonly editingId = signal<string | null>(null);
  protected readonly saving = signal(false);

  protected readonly form = new FormGroup({
    value: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    scope: new FormControl('', { nonNullable: true, validators: [Validators.required] }),
    description: new FormControl('', { nonNullable: true }),
  });

  ngOnInit(): void {
    this.load();
  }

  protected openCreate(): void {
    this.editingId.set(null);
    this.form.reset({ value: '', scope: '', description: '' });
    this.dialogOpen.set(true);
  }

  protected openEdit(perm: PermissionsPermission): void {
    this.editingId.set(perm.id ?? null);
    this.form.setValue({ value: perm.value ?? '', scope: perm.scope ?? '', description: perm.description ?? '' });
    this.dialogOpen.set(true);
  }

  protected save(): void {
    if (this.form.invalid || this.saving()) return;
    this.saving.set(true);
    const data = this.form.getRawValue();
    const id = this.editingId();
    const req$ = id ? this.api.updatePermission(id, data) : this.api.createPermission(data);
    req$.subscribe({
      next: () => {
        this.saving.set(false);
        this.dialogOpen.set(false);
        this.toast(id ? 'admin.permissions.updated' : 'admin.permissions.created');
        this.load();
      },
      error: (err: ApiError) => { this.saving.set(false); this.error(err); },
    });
  }

  protected confirmDelete(perm: PermissionsPermission): void {
    this.confirmation.confirm({
      header: this.translate.instant('admin.permissions.deleteConfirmHeader'),
      message: this.translate.instant('admin.permissions.deleteConfirm'),
      icon: 'pi pi-exclamation-triangle',
      acceptButtonStyleClass: 'p-button-danger',
      acceptLabel: this.translate.instant('admin.common.delete'),
      rejectLabel: this.translate.instant('admin.common.cancel'),
      accept: () => {
        this.api.deletePermission(perm.id!).subscribe({
          next: () => { this.toast('admin.permissions.deleted'); this.load(); },
          error: (err: ApiError) => this.error(err),
        });
      },
    });
  }

  private load(): void {
    this.api.listPermissions().subscribe({
      next: (perms) => {
        this.permissions.set(perms);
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
