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
import { SecurityTabsComponent } from './security-tabs.component';

@Component({
  selector: 'app-admin-permissions-list',
  imports: [
    ReactiveFormsModule,
    TranslatePipe,
    TableModule,
    ButtonModule,
    Dialog,
    InputText,
    SecurityTabsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="flex flex-col gap-5">
      <div class="flex items-center justify-between gap-3">
        <app-security-tabs />
        @if (canCreate) {
          <p-button size="small" icon="pi pi-plus" [label]="'admin.permissions.create' | translate" (onClick)="openCreate()" />
        }
      </div>

      <div class="rounded-xl border border-surface-200 dark:border-surface-800 overflow-hidden">
        <p-table [value]="permissions()" [tableStyle]="{ 'min-width': '40rem' }">
          <ng-template pTemplate="header">
            <tr>
              <th>{{ 'admin.permissions.value' | translate }}</th>
              <th>{{ 'admin.permissions.scope' | translate }}</th>
              <th>{{ 'admin.permissions.description' | translate }}</th>
              <th></th>
            </tr>
          </ng-template>
          <ng-template pTemplate="body" let-perm>
            <tr>
              <td class="font-mono text-xs">{{ perm.value }}</td>
              <td class="text-surface-500">{{ perm.scope }}</td>
              <td class="text-surface-600 dark:text-surface-300">{{ perm.description }}</td>
              <td class="text-right whitespace-nowrap">
                @if (canUpdate) {
                  <p-button size="small" [text]="true" severity="secondary" icon="pi pi-pencil" (onClick)="openEdit(perm)" />
                }
                @if (canDelete) {
                  <p-button size="small" [text]="true" severity="danger" icon="pi pi-trash" (onClick)="confirmDelete(perm)" />
                }
              </td>
            </tr>
          </ng-template>
          <ng-template pTemplate="emptymessage">
            <tr><td colspan="4" class="text-center text-surface-500 py-8">{{ 'admin.permissions.empty' | translate }}</td></tr>
          </ng-template>
        </p-table>
      </div>
    </div>

    <p-dialog
      [visible]="dialogOpen()"
      (visibleChange)="dialogOpen.set($event)"
      [modal]="true"
      [style]="{ width: '28rem' }"
      [header]="(editingId() ? 'admin.permissions.edit' : 'admin.permissions.create') | translate">
      <form [formGroup]="form" (ngSubmit)="save()" class="flex flex-col gap-4 pt-2">
        <div class="flex flex-col gap-1.5">
          <label for="permValue" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.permissions.value' | translate }}</label>
          <input pInputText id="permValue" formControlName="value" class="w-full font-mono" placeholder="admin.reports.read" />
        </div>
        <div class="flex flex-col gap-1.5">
          <label for="permScope" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.permissions.scope' | translate }}</label>
          <input pInputText id="permScope" formControlName="scope" class="w-full" placeholder="admin" />
        </div>
        <div class="flex flex-col gap-1.5">
          <label for="permDesc" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.permissions.description' | translate }}</label>
          <input pInputText id="permDesc" formControlName="description" class="w-full" />
        </div>
        <div class="flex justify-end gap-2 pt-2">
          <p-button type="button" size="small" severity="secondary" [text]="true" [label]="'admin.common.cancel' | translate" (onClick)="dialogOpen.set(false)" />
          <p-button type="submit" size="small" [label]="'admin.common.save' | translate" [loading]="saving()" [disabled]="saving() || form.invalid" />
        </div>
      </form>
    </p-dialog>
  `,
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
    this.api.listPermissions().subscribe((perms) => this.permissions.set(perms));
  }

  private toast(key: string): void {
    this.messages.add({ severity: 'success', summary: this.translate.instant('toast.success'), detail: this.translate.instant(key) });
  }
  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: err.code || this.translate.instant('errors.generic') });
  }
}
