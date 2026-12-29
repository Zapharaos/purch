/** Absolute share URL of a public wishlist (`/w/:token`). */
export function wishlistShareUrl(token: string): string {
  return `${window.location.origin}/w/${token}`;
}
