/** Backend permission values used to gate admin UI actions. */
export const PERM = {
  users: {
    list: 'admin.users.list',
    read: 'admin.users.read',
    update: 'admin.users.update',
    delete: 'admin.users.delete',
    password: 'admin.users.password',
    search: 'users.search',
    rolesList: 'admin.users.roles.list',
    rolesUpdate: 'admin.users.roles.update',
  },
  roles: {
    list: 'admin.roles.list',
    read: 'admin.roles.read',
    create: 'admin.roles.create',
    update: 'admin.roles.update',
    delete: 'admin.roles.delete',
    permissionsList: 'admin.roles.permissions.list',
    permissionsUpdate: 'admin.roles.permissions.update',
    usersList: 'admin.roles.users.list',
    usersUpdate: 'admin.roles.users.update',
    usersDelete: 'admin.roles.users.delete',
  },
  permissions: {
    list: 'admin.permissions.list',
    read: 'admin.permissions.read',
    create: 'admin.permissions.create',
    update: 'admin.permissions.update',
    delete: 'admin.permissions.delete',
  },
  audit: {
    read: 'admin.audit.read',
  },
  settings: {
    read: 'admin.settings.read',
    update: 'admin.settings.update',
  },
  references: {
    list: 'admin.references.list',
    read: 'admin.references.read',
    create: 'admin.references.create',
    update: 'admin.references.update',
    delete: 'admin.references.delete',
  },
} as const;
