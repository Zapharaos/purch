import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';

import { UsersService } from '@core/api';

/**
 * Round avatar for any user, fetched by id from the authenticated
 * `GET /user/users/{id}/avatar` endpoint (raw bytes behind a Bearer token, so
 * a plain `<img src>` can't carry the header — we fetch the blob and wrap it in
 * an object URL). Falls back to the user's initials, then a generic user icon.
 *
 * `version` is an escape hatch for the *current* user: bumping it (see
 * `AuthService.avatarVersion`) forces a re-fetch after an upload/removal.
 */
@Component({
  selector: 'app-user-avatar',
  // The host must not be an inline box: its inline-flex child would sit on the
  // baseline and add descender space, whose size depends on the content (an
  // image vs. initials), knocking stacked avatars out of vertical alignment.
  host: { class: 'inline-flex' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './user-avatar.component.html',
})
export class UserAvatarComponent {
  private readonly usersApi = inject(UsersService);

  readonly userId = input<string | undefined>();
  readonly name = input<string>('');
  /** When explicitly `false`, skip the fetch and go straight to the fallback. */
  readonly hasAvatar = input<boolean | undefined>();
  /** Tailwind sizing (dimensions + font size) for the circle. */
  readonly sizeClass = input('w-7 h-7 text-[11px]');
  /** Bump to force a re-fetch (used for the current user after upload/removal). */
  readonly version = input(0);

  protected readonly url = signal<string | null>(null);

  /** Up to two uppercase initials derived from the display name, or '' if none. */
  protected readonly initials = computed(() =>
    this.name()
      .split(/\s+/)
      .filter((p) => p.length > 0)
      .slice(0, 2)
      .map((p) => p[0])
      .join('')
      .toUpperCase(),
  );

  private currentObjectUrl: string | null = null;

  constructor() {
    const destroyRef = inject(DestroyRef);
    effect((onCleanup) => {
      const id = this.userId();
      this.version(); // dependency: re-fetch when bumped
      this.revoke();
      this.url.set(null);
      if (!id || this.hasAvatar() === false) {
        return;
      }
      const sub = this.usersApi.downloadUserAvatar(id).subscribe({
        next: (blob) => {
          this.revoke();
          this.currentObjectUrl = URL.createObjectURL(blob);
          this.url.set(this.currentObjectUrl);
        },
        error: () => this.url.set(null),
      });
      onCleanup(() => sub.unsubscribe());
    });
    destroyRef.onDestroy(() => this.revoke());
  }

  private revoke(): void {
    if (this.currentObjectUrl) {
      URL.revokeObjectURL(this.currentObjectUrl);
      this.currentObjectUrl = null;
    }
  }
}
