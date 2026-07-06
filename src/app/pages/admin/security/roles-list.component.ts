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
import { SecurityTabsComponent } from './security-tabs.component';

@Component({
  selector: 'app-admin-roles-list',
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
          <p-button size="small" icon="pi pi-plus" [label]="'admin.roles.create' | translate" (onClick)="openCreate()" />
        }
      </div>

      <div class="rounded-xl border border-surface-200 dark:border-surface-800 overflow-hidden">
        <p-table [value]="roles()" [rowHover]="true" [tableStyle]="{ 'min-width': '32rem' }">
          <ng-template pTemplate="header">
            <tr>
              <th>{{ 'admin.roles.name' | translate }}</th>
              <th>{{ 'admin.roles.default' | translate }}</th>
              <th></th>
            </tr>
          </ng-template>
          <ng-template pTemplate="body" let-role>
            <tr class="cursor-pointer" (click)="open(role)">
              <td class="font-medium">{{ role.name }}</td>
              <td class="text-surface-500">{{ (role.isAddedByDefault ? 'admin.roles.yes' : 'admin.roles.no') | translate }}</td>
              <td class="text-right whitespace-nowrap" (click)="$event.stopPropagation()">
                @if (canUpdate) {
                  <p-button size="small" [text]="true" severity="secondary" icon="pi pi-pencil" (onClick)="openEdit(role)" />
                }
                @if (canDelete) {
                  <p-button size="small" [text]="true" severity="danger" icon="pi pi-trash" (onClick)="confirmDelete(role)" />
                }
              </td>
            </tr>
          </ng-template>
          <ng-template pTemplate="emptymessage">
            <tr><td colspan="3" class="text-center text-surface-500 py-8">{{ 'admin.roles.empty' | translate }}</td></tr>
          </ng-template>
        </p-table>
      </div>
    </div>

    <p-dialog
      [visible]="dialogOpen()"
      (visibleChange)="dialogOpen.set($event)"
      [modal]="true"
      [style]="{ width: '26rem' }"
      [header]="(editingId() ? 'admin.roles.edit' : 'admin.roles.create') | translate">
      <form [formGroup]="form" (ngSubmit)="save()" class="flex flex-col gap-4 pt-2">
        <div class="flex flex-col gap-1.5">
          <label for="roleName" class="text-xs font-medium uppercase tracking-wide text-surface-500">{{ 'admin.roles.name' | translate }}</label>
          <input pInputText id="roleName" formControlName="name" class="w-full" />
        </div>
        <label class="flex items-center gap-2.5 cursor-pointer select-none">
          <input type="checkbox" class="h-4 w-4 rounded accent-primary-500" formControlName="isAddedByDefault" />
          <span class="text-sm">{{ 'admin.roles.isDefault' | translate }}</span>
        </label>
        <div class="flex justify-end gap-2 pt-2">
          <p-button type="button" size="small" severity="secondary" [text]="true" [label]="'admin.common.cancel' | translate" (onClick)="dialogOpen.set(false)" />
          <p-button type="submit" size="small" [label]="'admin.common.save' | translate" [loading]="saving()" [disabled]="saving() || form.invalid" />
        </div>
      </form>
    </p-dialog>
  `,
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
    this.api.listRoles().subscribe((roles) => this.roles.set(roles));
  }

  private toast(key: string): void {
    this.messages.add({ severity: 'success', summary: this.translate.instant('toast.success'), detail: this.translate.instant(key) });
  }
  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: err.code || this.translate.instant('errors.generic') });
  }
}
