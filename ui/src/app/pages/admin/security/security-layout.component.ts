import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterOutlet } from '@angular/router';

/**
 * Thin passthrough: the Roles/Permissions switcher now lives inside each list's
 * header (see {@link SecurityTabsComponent}), so this layout is just the outlet.
 * Mirrors flav-ui.
 */
@Component({
  selector: 'app-admin-security-layout',
  imports: [RouterOutlet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './security-layout.component.html',
})
export class SecurityLayoutComponent {}
