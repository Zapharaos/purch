import { Routes } from '@angular/router';

import { adminGuard } from '@core/admin';
import { authGuard, guestGuard } from '@core/auth';

export const routes: Routes = [
  {
    // Public home page; a signed-in user goes straight to the app.
    path: '',
    pathMatch: 'full',
    canActivate: [guestGuard],
    loadComponent: () => import('@pages/landing/landing.component').then((m) => m.LandingComponent),
  },
  {
    path: 'login',
    canActivate: [guestGuard],
    loadComponent: () => import('@pages/auth/login/login.component').then((m) => m.LoginComponent),
  },
  {
    path: 'register',
    canActivate: [guestGuard],
    loadComponent: () =>
      import('@pages/auth/register/register.component').then((m) => m.RegisterComponent),
  },
  {
    path: 'auth/callback',
    loadComponent: () =>
      import('@pages/auth/sso-callback/sso-callback.component').then((m) => m.SsoCallbackComponent),
  },
  {
    // Public wishlist reached through its share link: no account, no shell.
    path: 'w/:token',
    loadComponent: () =>
      import('@pages/public-wishlist/public-wishlist.component').then((m) => m.PublicWishlistComponent),
  },
  {
    // Authenticated shell (sidebar) hosting both the user area and the admin panel.
    path: '',
    canActivate: [authGuard],
    loadComponent: () => import('@pages/shell/shell.component').then((m) => m.ShellComponent),
    children: [
      {
        path: 'app/profile',
        loadComponent: () =>
          import('@pages/profile/profile-layout.component').then((m) => m.ProfileLayoutComponent),
        children: [
          {
            path: 'account',
            loadComponent: () =>
              import('@pages/profile/account/account.component').then((m) => m.AccountComponent),
          },
          {
            path: 'security',
            loadComponent: () =>
              import('@pages/profile/security/security.component').then(
                (m) => m.ProfileSecurityComponent,
              ),
          },
          {
            path: 'security/email',
            loadComponent: () =>
              import('@pages/profile/security/change-email.component').then(
                (m) => m.ChangeEmailComponent,
              ),
          },
          {
            path: 'security/password',
            loadComponent: () =>
              import('@pages/profile/security/change-password.component').then(
                (m) => m.ChangePasswordComponent,
              ),
          },
          {
            path: 'security/two-factor',
            loadComponent: () =>
              import('@pages/profile/security/two-factor-setup.component').then(
                (m) => m.TwoFactorSetupComponent,
              ),
          },
          {
            path: 'sessions',
            loadComponent: () =>
              import('@pages/profile/sessions/sessions.component').then(
                (m) => m.ProfileSessionsComponent,
              ),
          },
          {
            path: 'mcp',
            loadComponent: () =>
              import('@pages/profile/mcp/mcp-tokens.component').then(
                (m) => m.ProfileMcpTokensComponent,
              ),
          },
          { path: '', pathMatch: 'full', redirectTo: 'account' },
        ],
      },
      {
        path: 'app/dashboard',
        loadComponent: () =>
          import('@pages/dashboard/dashboard.component').then((m) => m.DashboardComponent),
      },
      {
        path: 'app/documents',
        loadComponent: () =>
          import('@pages/documents/documents-page.component').then((m) => m.DocumentsPageComponent),
      },
      {
        path: 'app/capture',
        loadComponent: () =>
          import('@pages/capture/capture-page.component').then((m) => m.CapturePageComponent),
      },
      {
        path: 'app/household',
        loadComponent: () =>
          import('@pages/household/household-page.component').then((m) => m.HouseholdPageComponent),
      },
      {
        path: 'app/household/:householdId/purchases/:purchaseId',
        loadComponent: () =>
          import('@pages/household/household-purchase.component').then(
            (m) => m.HouseholdPurchaseComponent,
          ),
      },
      {
        path: 'app/notifications',
        loadComponent: () =>
          import('@pages/notifications/notifications-page.component').then(
            (m) => m.NotificationsPageComponent,
          ),
      },
      {
        path: 'app/purchases',
        loadComponent: () =>
          import('@pages/purchases/purchases-list.component').then((m) => m.PurchasesListComponent),
      },
      {
        path: 'app/purchases/new',
        loadComponent: () =>
          import('@pages/purchases/purchase-form.component').then((m) => m.PurchaseFormComponent),
      },
      {
        path: 'app/purchases/:id',
        loadComponent: () =>
          import('@pages/purchases/purchase-detail.component').then((m) => m.PurchaseDetailComponent),
      },
      {
        path: 'app/purchases/:id/edit',
        loadComponent: () =>
          import('@pages/purchases/purchase-form.component').then((m) => m.PurchaseFormComponent),
      },
      {
        path: 'app/notebooks',
        loadComponent: () =>
          import('@pages/notebooks/notebooks-list.component').then((m) => m.NotebooksListComponent),
      },
      {
        path: 'app/notebooks/:id',
        loadComponent: () =>
          import('@pages/notebooks/notebook-detail.component').then((m) => m.NotebookDetailComponent),
      },
      {
        path: 'app/wishlists',
        loadComponent: () =>
          import('@pages/wishlists/wishlists-list.component').then((m) => m.WishlistsListComponent),
      },
      {
        path: 'app/wishlists/:id',
        loadComponent: () =>
          import('@pages/wishlists/wishlist-detail.component').then((m) => m.WishlistDetailComponent),
      },
      {
        path: 'app/subscriptions',
        loadComponent: () =>
          import('@pages/subscriptions/subscriptions-list.component').then(
            (m) => m.SubscriptionsListComponent,
          ),
      },
      {
        path: 'app/subscriptions/new',
        loadComponent: () =>
          import('@pages/subscriptions/subscription-form.component').then(
            (m) => m.SubscriptionFormComponent,
          ),
      },
      {
        path: 'app/subscriptions/:id',
        loadComponent: () =>
          import('@pages/subscriptions/subscription-detail.component').then(
            (m) => m.SubscriptionDetailComponent,
          ),
      },
      {
        path: 'app/subscriptions/:id/edit',
        loadComponent: () =>
          import('@pages/subscriptions/subscription-form.component').then(
            (m) => m.SubscriptionFormComponent,
          ),
      },
      {
        path: 'app/debts',
        loadComponent: () => import('@pages/debts/debts.component').then((m) => m.DebtsComponent),
      },
      {
        path: 'app/references',
        loadComponent: () =>
          import('@pages/references/references.component').then((m) => m.ReferencesComponent),
      },
      {
        path: 'app/analytics',
        loadComponent: () =>
          import('@pages/analytics/analytics.component').then((m) => m.AnalyticsComponent),
      },
      {
        path: 'app/settings',
        loadComponent: () =>
          import('@pages/settings/settings.component').then((m) => m.SettingsComponent),
      },
      {
        path: 'admin',
        canActivate: [adminGuard],
        loadComponent: () =>
          import('@pages/admin/admin-layout.component').then((m) => m.AdminLayoutComponent),
        children: [
          {
            path: '',
            pathMatch: 'full',
            loadComponent: () =>
              import('@pages/admin/overview/overview.component').then((m) => m.AdminOverviewComponent),
          },
          {
            path: 'users',
            loadComponent: () =>
              import('@pages/admin/users/users-list.component').then((m) => m.UsersListComponent),
          },
          {
            path: 'users/:id',
            loadComponent: () =>
              import('@pages/admin/users/user-detail.component').then((m) => m.UserDetailComponent),
          },
          {
            path: 'security',
            children: [
              {
                path: 'roles',
                loadComponent: () =>
                  import('@pages/admin/security/roles-list.component').then(
                    (m) => m.RolesListComponent,
                  ),
              },
              {
                path: 'roles/:id',
                loadComponent: () =>
                  import('@pages/admin/security/role-detail.component').then(
                    (m) => m.RoleDetailComponent,
                  ),
              },
              {
                path: 'permissions',
                loadComponent: () =>
                  import('@pages/admin/security/permissions-list.component').then(
                    (m) => m.PermissionsListComponent,
                  ),
              },
              {
                path: 'audit',
                loadComponent: () =>
                  import('@pages/admin/security/audit.component').then((m) => m.AuditComponent),
              },
              { path: '', pathMatch: 'full', redirectTo: 'roles' },
            ],
          },
          {
            path: 'sso',
            loadComponent: () =>
              import('@pages/admin/sso/sso.component').then((m) => m.AdminSsoComponent),
          },
          {
            path: 'references/:kind',
            loadComponent: () =>
              import('@pages/admin/references/admin-references.component').then(
                (m) => m.AdminReferencesComponent,
              ),
          },
          { path: 'references', pathMatch: 'full', redirectTo: 'references/brand' },
        ],
      },
    ],
  },
  { path: '**', redirectTo: 'app/dashboard' },
];
