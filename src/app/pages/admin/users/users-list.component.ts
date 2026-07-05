import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { of } from 'rxjs';
import { debounceTime, distinctUntilChanged, switchMap } from 'rxjs/operators';
import { TableModule } from 'primeng/table';
import { InputText } from 'primeng/inputtext';
import { ProgressSpinner } from 'primeng/progressspinner';

import { UsersUser } from '@core/api';
import { AdminApiService, PERM } from '@core/admin';
import { AuthService } from '@core/auth';
import { isLocked, lockedUntil } from '@shared/utils/user-lock';

@Component({
  selector: 'app-admin-users-list',
  imports: [DatePipe, ReactiveFormsModule, TranslatePipe, TableModule, InputText, ProgressSpinner],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="flex flex-col gap-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-baseline gap-2">
          <h2 class="text-base font-semibold m-0">{{ 'admin.users.title' | translate }}</h2>
          <span class="text-sm text-surface-500 dark:text-surface-400">
            {{ 'admin.users.count' | translate: { count: count() } }}
          </span>
        </div>
        @if (canSearch) {
          <span class="relative w-full sm:w-80">
            <i class="pi pi-search absolute left-3 top-1/2 -translate-y-1/2 text-surface-400 text-xs"></i>
            <input
              pInputText
              [formControl]="search"
              [placeholder]="'admin.users.searchPlaceholder' | translate"
              class="w-full !pl-9" />
          </span>
        }
      </div>

      <div class="rounded-xl border border-surface-200 dark:border-surface-800 overflow-hidden">
        @if (loading()) {
          <div class="flex justify-center py-12">
            <p-progressspinner strokeWidth="4" [style]="{ width: '2.25rem', height: '2.25rem' }" />
          </div>
        } @else {
          <p-table [value]="users()" [rowHover]="true" [tableStyle]="{ 'min-width': '44rem' }">
            <ng-template pTemplate="header">
              <tr>
                <th>{{ 'admin.users.name' | translate }}</th>
                <th>{{ 'admin.users.email' | translate }}</th>
                <th>{{ 'admin.users.createdAt' | translate }}</th>
                <th>{{ 'admin.users.status' | translate }}</th>
              </tr>
            </ng-template>
            <ng-template pTemplate="body" let-user>
              <tr class="cursor-pointer" (click)="open(user)">
                <td class="font-medium">{{ user.firstName }} {{ user.lastName }}</td>
                <td class="text-surface-600 dark:text-surface-300">{{ user.email }}</td>
                <td class="text-surface-500">{{ user.createdAt | date: 'mediumDate' }}</td>
                <td>
                  @if (locked(user)) {
                    <span
                      class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-xs bg-amber-100 dark:bg-amber-500/15 text-amber-700 dark:text-amber-400"
                      [title]="'admin.users.lockedUntil' | translate: { date: lockLabel(user) }">
                      <i class="pi pi-lock text-[10px]"></i>{{ 'admin.users.locked' | translate }}
                    </span>
                  } @else {
                    <span class="text-xs text-surface-400">{{ 'admin.users.active' | translate }}</span>
                  }
                </td>
              </tr>
            </ng-template>
            <ng-template pTemplate="emptymessage">
              <tr>
                <td colspan="4" class="text-center text-surface-500 py-8">
                  {{ 'admin.users.empty' | translate }}
                </td>
              </tr>
            </ng-template>
          </p-table>
        }
      </div>
    </div>
  `,
})
export class UsersListComponent implements OnInit {
  private readonly api = inject(AdminApiService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);

  protected readonly canSearch = this.auth.hasPermission(PERM.users.search);
  protected readonly users = signal<UsersUser[]>([]);
  protected readonly loading = signal(false);
  protected readonly count = signal(0);
  protected readonly search = new FormControl('', { nonNullable: true });

  ngOnInit(): void {
    this.load();
    this.api.countUsers().subscribe((c) => this.count.set(c));

    this.search.valueChanges
      .pipe(
        debounceTime(300),
        distinctUntilChanged(),
        switchMap((term) => {
          const q = term.trim();
          this.loading.set(true);
          return q.length >= 2 ? this.api.searchUsers(q) : this.api.listUsers();
        }),
      )
      .subscribe({
        next: (users) => {
          this.users.set(users);
          this.loading.set(false);
        },
        error: () => this.loading.set(false),
      });
  }

  protected locked(user: UsersUser): boolean {
    return isLocked(user);
  }

  protected lockLabel(user: UsersUser): string {
    const until = lockedUntil(user);
    return until ? new Date(until).toLocaleString() : '';
  }

  protected open(user: UsersUser): void {
    if (user.id) {
      void this.router.navigate(['/admin/users', user.id]);
    }
  }

  private load(): void {
    this.loading.set(true);
    this.api.listUsers().subscribe({
      next: (users) => {
        this.users.set(users);
        this.loading.set(false);
      },
      error: () => this.loading.set(false),
    });
  }
}
