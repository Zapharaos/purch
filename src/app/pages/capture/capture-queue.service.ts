import { Injectable, signal } from '@angular/core';

const DB_NAME = 'purch-capture';
const STORE = 'queue';

/** A capture waiting for the network, kept in IndexedDB across reloads. */
interface QueuedCapture {
  id: string;
  name: string;
  type: string;
  blob: Blob;
  createdAt: number;
}

/**
 * Offline queue of receipt captures. A photo taken without network (shop basement,
 * plane…) is stored in IndexedDB and sent as soon as the connection is back — on
 * the `online` event or the next time the capture screen opens. Captures never
 * leave this device until they are uploaded, and are removed once accepted.
 */
@Injectable({ providedIn: 'root' })
export class CaptureQueueService {
  /** Number of captures waiting to be sent. */
  readonly pending = signal(0);
  private flushing = false;

  constructor() {
    void this.refreshCount();
  }

  async enqueue(file: File): Promise<void> {
    const item: QueuedCapture = {
      id: crypto.randomUUID(),
      name: file.name,
      type: file.type,
      blob: file,
      createdAt: Date.now(),
    };
    await this.tx('readwrite', (store) => store.put(item));
    await this.refreshCount();
  }

  /**
   * Sends every queued capture through `upload`, oldest first. Stops at the first
   * failure (still offline) and keeps the rest for later. Returns how many were sent.
   */
  async flush(upload: (file: File) => Promise<void>): Promise<number> {
    if (this.flushing || !navigator.onLine) {
      return 0;
    }
    this.flushing = true;
    let sent = 0;
    try {
      const items = (await this.all()).sort((a, b) => a.createdAt - b.createdAt);
      for (const item of items) {
        try {
          await upload(new File([item.blob], item.name, { type: item.type }));
        } catch {
          break;
        }
        await this.tx('readwrite', (store) => store.delete(item.id));
        sent++;
      }
    } finally {
      this.flushing = false;
      await this.refreshCount();
    }
    return sent;
  }

  private async refreshCount(): Promise<void> {
    try {
      this.pending.set(await this.tx('readonly', (store) => store.count()));
    } catch {
      this.pending.set(0); // IndexedDB unavailable (private mode): no queue.
    }
  }

  private all(): Promise<QueuedCapture[]> {
    return this.tx('readonly', (store) => store.getAll() as IDBRequest<QueuedCapture[]>);
  }

  private open(): Promise<IDBDatabase> {
    return new Promise((resolve, reject) => {
      const req = indexedDB.open(DB_NAME, 1);
      req.onupgradeneeded = () => req.result.createObjectStore(STORE, { keyPath: 'id' });
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
  }

  private async tx<T>(mode: IDBTransactionMode, run: (store: IDBObjectStore) => IDBRequest<T>): Promise<T> {
    const db = await this.open();
    try {
      return await new Promise<T>((resolve, reject) => {
        const req = run(db.transaction(STORE, mode).objectStore(STORE));
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => reject(req.error);
      });
    } finally {
      db.close();
    }
  }
}
