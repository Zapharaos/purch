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
import { UserAvatarComponent } from '@shared/components/user-avatar/user-avatar.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { isLocked, lockedUntil } from '@shared/utils/user-lock';

@Component({
  selector: 'app-admin-users-list',
  imports: [LocalDatePipe, ReactiveFormsModule, TranslatePipe, TableModule, InputText, ProgressSpinner, UserAvatarComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './users-list.component.html',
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
