import { HttpResponse } from '@angular/common/http';

/** Parse the filename from a Content-Disposition header, if present. */
function filenameFromResponse(res: HttpResponse<Blob>, fallback: string): string {
  const disposition = res.headers.get('Content-Disposition') ?? '';
  const utf8 = /filename\*=UTF-8''([^;]+)/i.exec(disposition);
  if (utf8?.[1]) {
    return decodeURIComponent(utf8[1]);
  }
  const plain = /filename="?([^";]+)"?/i.exec(disposition);
  return plain?.[1] ?? fallback;
}

/** Trigger a browser download for a blob HTTP response. */
export function downloadResponse(res: HttpResponse<Blob>, fallbackName: string): void {
  const blob = res.body;
  if (!blob) {
    return;
  }
  triggerBlobDownload(blob, filenameFromResponse(res, fallbackName));
}

/** Trigger a browser download for a raw blob. */
export function triggerBlobDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}
