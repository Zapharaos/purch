import { ChangeDetectionStrategy, Component, effect, inject, input, model, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Checkbox } from 'primeng/checkbox';
import { ColorPicker } from 'primeng/colorpicker';
import { Dialog } from 'primeng/dialog';
import { InputNumber } from 'primeng/inputnumber';
import { InputText } from 'primeng/inputtext';
import { Select } from 'primeng/select';
import { Textarea } from 'primeng/textarea';

import { NotebooksDetail, NotebooksInput, NotebooksService, NotebooksSummary } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { BASE_CURRENCIES } from '@shared/money/currencies';
import { NOTEBOOK_DEFAULT_COLOR } from '@shared/notebooks/notebook-totals';

/**
 * Create / edit a notebook (name, description, color, budget). Pass `notebook` to
 * edit; leave it empty to create. Emits the saved detail.
 */
@Component({
  selector: 'app-notebook-form-dialog',
  imports: [FormsModule, TranslatePipe, ButtonModule, Checkbox, ColorPicker, Dialog, InputNumber, InputText, Select, Textarea],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notebook-form-dialog.component.html',
  styles: [
    `
      :host ::ng-deep .p-colorpicker,
      :host ::ng-deep .p-colorpicker-preview {
        width: 2rem;
        height: 2rem;
        display: block;
      }
    `,
  ],
})
export class NotebookFormDialogComponent {
  private readonly api = inject(NotebooksService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  readonly visible = model(false);
  readonly notebook = input<NotebooksSummary | NotebooksDetail | null>(null);
  readonly saved = output<NotebooksDetail>();

  protected readonly currencies = [...BASE_CURRENCIES];
  protected readonly saving = signal(false);

  protected name = '';
  protected description = '';
  protected color = NOTEBOOK_DEFAULT_COLOR;
  protected budget: number | null = null;
  protected currency = 'EUR';
  protected archived = false;

  constructor() {
    // Reset the fields each time the dialog opens.
    effect(() => {
      if (!this.visible()) {
        return;
      }
      const nb = this.notebook();
      this.name = nb?.name ?? '';
      this.description = nb?.description ?? '';
      this.color = nb?.color || NOTEBOOK_DEFAULT_COLOR;
      this.budget = nb?.budgetCents != null ? nb.budgetCents / 100 : null;
      this.currency = nb?.currency || 'EUR';
      this.archived = !!nb?.archivedAt;
    });
  }

  protected get pickerColor(): string {
    return this.color.replace('#', '');
  }
  protected set pickerColor(value: string) {
    this.color = value ? (value.startsWith('#') ? value : `#${value}`) : NOTEBOOK_DEFAULT_COLOR;
  }

  protected submit(): void {
    if (!this.name.trim() || this.saving()) {
      return;
    }
    const body: NotebooksInput = {
      name: this.name.trim(),
      description: this.description.trim(),
      color: this.color,
      currency: this.currency,
      budgetCents: this.budget != null ? Math.round(this.budget * 100) : undefined,
      archived: this.archived,
    };
    const id = this.notebook()?.id;
    this.saving.set(true);
    (id ? this.api.updateNotebook(id, body) : this.api.createNotebook(body)).subscribe({
      next: (d) => {
        this.saving.set(false);
        this.visible.set(false);
        this.messages.add({
          severity: 'success',
          summary: this.translate.instant('toast.success'),
          detail: this.translate.instant(id ? 'notebooks.updated' : 'notebooks.created'),
        });
        this.saved.emit(d);
      },
      error: (err: ApiError) => {
        this.saving.set(false);
        this.messages.add({
          severity: 'error',
          summary: this.translate.instant('toast.error'),
          detail: apiErrorMessage(this.translate, err),
        });
      },
    });
  }
}
