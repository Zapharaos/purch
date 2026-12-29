import { inject, Injectable } from '@angular/core';
import { Observable } from 'rxjs';
import { map } from 'rxjs/operators';

import {
  AdminService,
  AuditService,
  EventsAuthEvent,
  EventsAuthEventPage,
  EventsLoginCountryStats,
  EventsSuspiciousLoginPage,
  McptokensActionPage,
  PermissionService,
  PermissionsPermission,
  RoleService,
  RolesRole,
  RolesRoleWithPermissions,
  UsersService,
  UsersUser,
  UsersUserSession,
  TwofactorStatus,
} from '@core/api';

export interface UserInput {
  email: string;
  firstName: string;
  lastName: string;
}

export interface RoleInput {
  name: string;
  isAddedByDefault: boolean;
}

/** Date range (RFC3339, inclusive) + 1-based pagination for audit queries. */
export interface AuditFilter {
  from?: string;
  to?: string;
  page?: number;
  pageSize?: number;
}

export interface AuthEventFilter extends AuditFilter {
  userId?: string;
  types?: string[];
  status?: EventsAuthEvent.StatusEnum;
  search?: string;
}

export interface PermissionInput {
  value: string;
  scope: string;
  description: string;
}

/**
 * Thin facade over the generated admin API services. Centralizes endpoint
 * selection and payload shaping so admin components stay declarative.
 */
@Injectable({ providedIn: 'root' })
export class AdminApiService {
  private readonly usersApi = inject(UsersService);
  private readonly rolesApi = inject(RoleService);
  private readonly permsApi = inject(PermissionService);
  private readonly adminApi = inject(AdminService);
  private readonly auditApi = inject(AuditService);

  // ── Users ────────────────────────────────────────────────────────────────
  listUsers(): Observable<UsersUser[]> {
    return this.usersApi.listUsers();
  }
  countUsers(): Observable<number> {
    return this.usersApi.getUsersCount().pipe(map((r) => r.count ?? 0));
  }
  searchUsers(q: string): Observable<UsersUser[]> {
    return this.usersApi.searchUsers(q);
  }
  getUser(id: string): Observable<UsersUser> {
    return this.usersApi.getUser(id);
  }
  updateUser(id: string, data: UserInput): Observable<UsersUser> {
    return this.usersApi.updateUser(id, data);
  }
  deleteUser(id: string): Observable<unknown> {
    return this.usersApi.deleteUser(id);
  }
  blockUser(id: string): Observable<unknown> {
    return this.usersApi.blockUser(id);
  }
  unblockUser(id: string): Observable<unknown> {
    return this.usersApi.unblockUser(id);
  }
  resetPassword(id: string, password: string): Observable<unknown> {
    return this.usersApi.resetUserPassword(id, { password });
  }
  getUserTwoFactor(id: string): Observable<TwofactorStatus> {
    return this.usersApi.getAdminUserTwoFactor(id);
  }
  disableUserTwoFactor(id: string): Observable<unknown> {
    return this.usersApi.disableAdminUserTwoFactor(id);
  }
  getUserRoles(id: string): Observable<RolesRoleWithPermissions[]> {
    return this.usersApi.getUserRoles(id);
  }
  setUserRoles(id: string, roleIds: string[]): Observable<unknown> {
    return this.usersApi.setUserRoles(id, { roles: roleIds.map((rid) => ({ id: rid })) });
  }
  getUserSessions(id: string): Observable<UsersUserSession[]> {
    return this.adminApi.getAdminUserSessions(id);
  }
  revokeAllUserSessions(id: string): Observable<unknown> {
    return this.usersApi.revokeAdminUserSessions(id);
  }
  revokeUserSession(id: string, jti: string): Observable<unknown> {
    return this.adminApi.revokeAdminUserSession(id, jti);
  }

  // ── Roles ────────────────────────────────────────────────────────────────
  listRoles(): Observable<RolesRole[]> {
    return this.rolesApi.listRoles();
  }
  countRoles(): Observable<number> {
    return this.rolesApi.getRolesCount().pipe(map((r) => r.count ?? 0));
  }
  createRole(data: RoleInput): Observable<RolesRole> {
    return this.rolesApi.createRole(data);
  }
  getRole(id: string): Observable<RolesRole> {
    return this.rolesApi.getRole(id);
  }
  updateRole(id: string, data: RoleInput): Observable<RolesRole> {
    return this.rolesApi.updateRole(id, data);
  }
  deleteRole(id: string): Observable<unknown> {
    return this.rolesApi.deleteRole(id);
  }
  getRolePermissions(id: string): Observable<PermissionsPermission[]> {
    return this.rolesApi.getRolePermissions(id);
  }
  setRolePermissions(id: string, permissionIds: string[]): Observable<unknown> {
    return this.rolesApi.setRolePermissions(
      id,
      permissionIds.map((pid) => ({ id: pid })),
    );
  }
  getRoleUsers(id: string): Observable<UsersUser[]> {
    return this.rolesApi.listUsersForRole(id);
  }
  addRoleUsers(id: string, userIds: string[]): Observable<unknown> {
    return this.rolesApi.addUsersToRole(id, userIds);
  }
  removeRoleUsers(id: string, userIds: string[]): Observable<unknown> {
    return this.rolesApi.removeUsersFromRole(id, userIds);
  }

  // ── Permissions ──────────────────────────────────────────────────────────
  listPermissions(): Observable<PermissionsPermission[]> {
    return this.permsApi.listPermissions();
  }
  createPermission(data: PermissionInput): Observable<PermissionsPermission> {
    return this.permsApi.createPermission(data);
  }
  getPermission(id: string): Observable<PermissionsPermission> {
    return this.permsApi.getPermission(id);
  }
  updatePermission(id: string, data: PermissionInput): Observable<PermissionsPermission> {
    return this.permsApi.updatePermission(id, data);
  }
  deletePermission(id: string): Observable<unknown> {
    return this.permsApi.deletePermission(id);
  }

  // ── Security audit ───────────────────────────────────────────────────────
  listSuspiciousLogins(filter: AuditFilter): Observable<EventsSuspiciousLoginPage> {
    return this.auditApi.listSuspiciousLoginsAdmin(filter.from, filter.to, filter.page, filter.pageSize);
  }
  listAuthEvents(filter: AuthEventFilter): Observable<EventsAuthEventPage> {
    const types = filter.types?.length ? filter.types.join(',') : undefined;
    return this.auditApi.listAuthEventsAdmin(
      filter.userId,
      types,
      filter.status,
      filter.search,
      filter.from,
      filter.to,
      filter.page,
      filter.pageSize,
    );
  }
  listAssistantChanges(filter: AuditFilter & { search?: string }): Observable<McptokensActionPage> {
    return this.auditApi.listAssistantChangesAdmin(filter.search, filter.from, filter.to, filter.page, filter.pageSize);
  }
  loginCountryStats(userId?: string): Observable<EventsLoginCountryStats[]> {
    return this.auditApi.getLoginCountryStatsAdmin(userId);
  }
}
