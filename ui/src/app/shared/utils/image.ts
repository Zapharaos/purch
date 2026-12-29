/** Longest side kept for a receipt photo: plenty for reading, far below phone resolution. */
const MAX_SIDE = 2000;
/** JPEG quality of a shrunk photo. */
const QUALITY = 0.85;
/** Photos already lighter than this are sent untouched. */
const KEEP_BELOW_BYTES = 1.5 * 1024 * 1024;

/**
 * Shrinks a camera photo before upload: phones produce 4–12 MB images, while the
 * automatic reading accepts 5 MB and needs far less. Re-encodes as JPEG with the
 * longest side capped at {@link MAX_SIDE}; EXIF orientation is applied by the
 * browser when decoding. Non-images, small images and GIFs (possibly animated)
 * are returned as is, and so is anything the browser cannot decode.
 */
export async function shrinkPhoto(file: File): Promise<File> {
  if (!file.type.startsWith('image/') || file.type === 'image/gif' || file.size <= KEEP_BELOW_BYTES) {
    return file;
  }
  try {
    const bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' });
    const scale = Math.min(1, MAX_SIDE / Math.max(bitmap.width, bitmap.height));
    const width = Math.round(bitmap.width * scale);
    const height = Math.round(bitmap.height * scale);
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext('2d');
    if (!ctx) {
      return file;
    }
    ctx.drawImage(bitmap, 0, 0, width, height);
    bitmap.close();
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', QUALITY));
    if (!blob || blob.size >= file.size) {
      return file;
    }
    const name = file.name.replace(/\.[^.]+$/, '') + '.jpg';
    return new File([blob], name, { type: 'image/jpeg', lastModified: file.lastModified });
  } catch {
    return file;
  }
}

/** File name for a capture taken from the camera (they all arrive as "image.jpg"). */
export function captureFileName(file: File, now = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  const stamp = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}_${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
  const ext = file.name.includes('.') ? file.name.slice(file.name.lastIndexOf('.')) : '.jpg';
  return /^(image|photo)\.\w+$/i.test(file.name) || !file.name ? `ticket_${stamp}${ext}` : file.name;
}
