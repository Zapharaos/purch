import {
  Directive,
  HostListener,
  Injectable,
  inject,
  input,
} from '@angular/core';
import { Location } from '@angular/common';
import {
  NavigationEnd,
  NavigationStart,
  Router,
  UrlTree,
} from '@angular/router';
import { filter } from 'rxjs';

/**
 * Tracks the in-app history of this tab session, so a back link knows whether
 * the previous entry belongs to the app (go back) or not (page opened
 * directly, reloaded or from a shared link: use the fallback route).
 */
@Injectable({ providedIn: 'root' })
export class InAppHistory {
  private readonly stack: string[] = [];
  private trigger: NavigationStart['navigationTrigger'] = 'imperative';
  private replace = false;

  constructor() {
    const router = inject(Router);
    router.events
      .pipe(filter((e) => e instanceof NavigationStart))
      .subscribe((e) => {
        this.trigger = e.navigationTrigger;
        this.replace = !!router.getCurrentNavigation()?.extras.replaceUrl;
      });
    router.events
      .pipe(filter((e) => e instanceof NavigationEnd))
      .subscribe((e) => {
        const url = e.urlAfterRedirects;
        if (this.trigger === 'popstate') {
          const i = this.stack.lastIndexOf(url);
          if (i >= 0) {
            this.stack.length = i + 1; // went back to a known entry
          } else {
            this.stack.length = 0; // forward / unknown entry: start over
            this.stack.push(url);
          }
        } else if (this.replace && this.stack.length) {
          this.stack[this.stack.length - 1] = url;
        } else if (this.stack[this.stack.length - 1] !== url) {
          this.stack.push(url);
        }
      });
  }

  get canGoBack(): boolean {
    return this.stack.length > 1;
  }
}

/** Back link: history back when the previous page is in the app, else the fallback route. */
@Directive({ selector: 'a[appBackLink]', host: { '[attr.href]': 'href()' } })
export class BackLinkDirective {
  private readonly location = inject(Location);
  private readonly router = inject(Router);
  private readonly history = inject(InAppHistory);

  /** Fallback route: commands, a URL, or a URL tree (for query params). */
  readonly appBackLink = input.required<unknown[] | string | UrlTree>();

  private tree(): UrlTree {
    const v = this.appBackLink();
    return v instanceof UrlTree
      ? v
      : this.router.createUrlTree(Array.isArray(v) ? v : [v]);
  }
  protected href(): string {
    return this.router.serializeUrl(this.tree());
  }

  @HostListener('click', ['$event'])
  onClick(event: MouseEvent): boolean {
    if (
      event.button !== 0 ||
      event.ctrlKey ||
      event.metaKey ||
      event.shiftKey ||
      event.altKey
    ) {
      return true; // let the browser open the fallback in a new tab
    }
    event.preventDefault();
    if (this.history.canGoBack) {
      this.location.back();
    } else {
      void this.router.navigateByUrl(this.tree());
    }
    return false;
  }
}

/**
 * After saving a form: an edit reached in-app goes back to the page it came
 * from (which reloads); otherwise the form is replaced by `target` in history,
 * so "back" from there does not reopen the form.
 */
export function leaveForm(
  history: InAppHistory,
  location: Location,
  router: Router,
  editing: boolean,
  target: unknown[],
): void {
  if (editing && history.canGoBack) {
    location.back();
  } else {
    void router.navigate(target, { replaceUrl: true });
  }
}
