import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, OnInit, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { TranslatePipe } from '@ngx-translate/core';
import { ButtonModule } from 'primeng/button';

import { NotebooksDetail, NotebooksSummary } from '@core/api';
import { NotebookCoverComponent } from '@shared/components/notebook-cover/notebook-cover.component';
import { ListSkeletonComponent } from '@shared/components/list-skeleton/list-skeleton.component';
import { MoneyPipe } from '@shared/money/money.pipe';
import { NotebookStore } from '@shared/notebooks/notebook-store.service';
import { AmountPrivacyService } from '@shared/money/amount-privacy.service';
import { budgetPercent, headlineAmounts, NOTEBOOK_DEFAULT_COLOR } from '@shared/notebooks/notebook-totals';

import { NotebookFormDialogComponent } from './notebook-form-dialog.component';

/** `/app/notebooks`: the user's notebooks as cards (active first, then archived). */
@Component({
  selector: 'app-notebooks-list',
  imports: [ListSkeletonComponent, NotebookCoverComponent, NgTemplateOutlet, MoneyPipe, NotebookFormDialogComponent, RouterLink, TranslatePipe, ButtonModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notebooks-list.component.html',
})
export class NotebooksListComponent implements OnInit {
  private readonly router = inject(Router);
  protected readonly store = inject(NotebookStore);
  protected readonly privacy = inject(AmountPrivacyService);

  protected readonly showForm = signal(false);
  protected readonly showArchived = signal(false);
  protected readonly defaultColor = NOTEBOOK_DEFAULT_COLOR;
  protected readonly headline = headlineAmounts;

  protected readonly active = computed(() => this.store.notebooks().filter((n) => !n.archivedAt));
  protected readonly archived = computed(() => this.store.notebooks().filter((n) => n.archivedAt));

  ngOnInit(): void {
    // Always refetch: totals change as purchases are edited elsewhere.
    this.store.refresh();
  }

  protected budgetPercent(n: NotebooksSummary): number | null {
    return budgetPercent(n.budgetCents, n.budgetSpentCents);
  }

  protected onCreated(d: NotebooksDetail): void {
    this.store.refresh();
    if (d.id) {
      void this.router.navigate(['/app/notebooks', d.id]);
    }
  }
}
