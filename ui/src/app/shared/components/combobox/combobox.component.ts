import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  input,
  model,
  signal,
  viewChild,
} from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { PurchasesSharedReference } from '@core/api';
import { ReferenceLogoComponent } from '@shared/components/reference-logo/reference-logo.component';
import { SharedReferenceKind } from '@shared/vocab/vocab';

/**
 * Click-and-type combobox (Notion/Linear style): type to filter existing options,
 * pick one, or create a new value by name — the backend resolves/creates by name
 * on save, so "create" just adds the typed value locally. Works in single mode
 * (bind `value`) or multiple mode (bind `values`, chips). Ported (trimmed) from
 * flav-ui's `ComboboxComponent`.
 */
@Component({
  selector: 'app-combobox',
  imports: [ReferenceLogoComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './combobox.component.html',
})
export class ComboboxComponent {
  private readonly translate = inject(TranslateService);

  readonly multiple = input(false);
  readonly options = input<string[]>([]);
  readonly placeholder = input('');
  /** Shared-reference kind + catalogue: when set, each option shows its logo. */
  readonly logoKind = input<SharedReferenceKind | undefined>();
  readonly logoRefs = input<PurchasesSharedReference[]>([]);

  private readonly refByName = computed(() => {
    const m = new Map<string, PurchasesSharedReference>();
    for (const r of this.logoRefs()) {
      if (r.name) {
        m.set(r.name.toLowerCase(), r);
      }
    }
    return m;
  });

  /** Catalogue entry matching a name (case-insensitive), for its logo. */
  protected refFor(name: string): PurchasesSharedReference | undefined {
    return this.refByName().get(name.trim().toLowerCase());
  }

  /** Single-mode value (free text). */
  readonly value = model<string>('');
  /** Multiple-mode values (chips). */
  readonly values = model<string[]>([]);

  protected readonly open = signal(false);
  protected readonly query = signal('');

  private readonly inputEl = viewChild<ElementRef<HTMLInputElement>>('input');

  constructor() {
    // In single mode the text field mirrors the current value.
    effect(() => {
      if (!this.multiple()) {
        this.query.set(this.value());
      }
    });
  }

  protected readonly filtered = computed(() => {
    const q = this.query().trim().toLowerCase();
    const chosen = new Set((this.multiple() ? this.values() : []).map((s) => s.toLowerCase()));
    return this.options()
      .filter((o) => !chosen.has(o.toLowerCase()) && (!q || o.toLowerCase().includes(q)))
      .slice(0, 50);
  });

  protected readonly showCreate = computed(() => {
    const q = this.query().trim();
    if (!q) {
      return false;
    }
    const ql = q.toLowerCase();
    const inOptions = this.options().some((o) => o.toLowerCase() === ql);
    const inValues = this.multiple() && this.values().some((v) => v.toLowerCase() === ql);
    return !inOptions && !inValues;
  });

  protected createLabel(): string {
    return this.translate.instant('combobox.create', { name: this.query().trim() });
  }
  protected emptyLabel(): string {
    return this.translate.instant('common.noResults');
  }

  protected focusInput(): void {
    this.inputEl()?.nativeElement.focus();
    this.open.set(true);
  }

  protected onInput(text: string): void {
    this.query.set(text);
    this.open.set(true);
    if (!this.multiple()) {
      this.value.set(text);
    }
  }

  protected select(option: string): void {
    if (this.multiple()) {
      if (!this.values().some((v) => v.toLowerCase() === option.toLowerCase())) {
        this.values.set([...this.values(), option]);
      }
      this.query.set('');
    } else {
      this.value.set(option);
      this.query.set(option);
      this.open.set(false);
    }
  }

  protected create(): void {
    const name = this.query().trim();
    if (!name) {
      return;
    }
    this.select(name);
  }

  protected onEnter(event: Event): void {
    event.preventDefault();
    const q = this.query().trim();
    if (!q) {
      this.open.set(false);
      return;
    }
    if (this.multiple()) {
      this.select(q);
    } else {
      this.open.set(false);
    }
  }

  protected onBackspace(): void {
    if (this.multiple() && this.query() === '' && this.values().length) {
      this.values.set(this.values().slice(0, -1));
    }
  }

  protected removeAt(index: number): void {
    this.values.set(this.values().filter((_, i) => i !== index));
  }

  protected onBlur(): void {
    // Delay so a click on an option (which fires after blur) still registers.
    setTimeout(() => this.open.set(false), 120);
  }
}
