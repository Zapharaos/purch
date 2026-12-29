import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';

/** Header of the pages opened from the Security tab: back link, title and description. */
@Component({
  selector: 'app-security-page-header',
  imports: [RouterLink, TranslatePipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './security-page-header.component.html',
})
export class SecurityPageHeaderComponent {
  readonly title = input.required<string>();
  readonly description = input.required<string>();
}
