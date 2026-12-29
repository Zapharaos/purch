import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

interface ProfileTab {
  path: string;
  labelKey: string;
}

const TABS: readonly ProfileTab[] = [
  { path: 'account', labelKey: 'profile.tabs.account' },
  { path: 'security', labelKey: 'profile.tabs.security' },
  { path: 'sessions', labelKey: 'profile.tabs.sessions' },
  { path: 'mcp', labelKey: 'profile.tabs.mcp' },
];

@Component({
  selector: 'app-profile-layout',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './profile-layout.component.html',
})
export class ProfileLayoutComponent {
  protected readonly tabs = TABS;
}
