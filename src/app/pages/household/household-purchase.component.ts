import { BackLinkDirective } from '../../shared/utils/back-link.directive';
import { ChangeDetectionStrategy, Component, OnInit, inject, input, signal } from '@angular/core';
import { Router, RouterLink, UrlTree } from '@angular/router';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { Tag } from 'primeng/tag';

import { HandlersHouseholdPurchaseDetail, HouseholdsService, PurchasesAttachment } from '@core/api';
import { ApiError } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { FormDetailSkeletonComponent } from '@shared/components/form-detail-skeleton/form-detail-skeleton.component';
import { UserAvatarComponent } from '@shared/components/user-avatar/user-avatar.component';
import { LocalDatePipe } from '@shared/i18n/local-date.pipe';
import { MoneyPipe } from '@shared/money/money.pipe';
import { triggerBlobDownload } from '@shared/utils/download';
import { DocumentViewerComponent, ViewerSource } from '@shared/components/document-viewer/document-viewer.component';
import { VocabService } from '@shared/vocab/vocab.service';

/** A purchase shared with a household, as the other members see it (read-only). */
@Component({
  selector: 'app-household-purchase',
  imports: [
    BackLinkDirective,
    DocumentViewerComponent,
    RouterLink, TranslatePipe, ButtonModule, Tag, FormDetailSkeletonComponent, UserAvatarComponent, LocalDatePipe, MoneyPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './household-purchase.component.html',
})
export class HouseholdPurchaseComponent implements OnInit {
  private readonly backRouter = inject(Router);
  protected householdBack(): UrlTree {
    return this.backRouter.createUrlTree(['/app/household'], { queryParams: { id: this.householdId() } });
  }
  private readonly api = inject(HouseholdsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);
  protected readonly vocab = inject(VocabService);

  readonly householdId = input.required<string>();
  readonly purchaseId = input.required<string>();

  protected readonly viewer = signal<ViewerSource | null>(null);
  protected readonly loading = signal(true);
  protected readonly detail = signal<HandlersHouseholdPurchaseDetail | null>(null);

  ngOnInit(): void {
    this.api.getHouseholdPurchase(this.householdId(), this.purchaseId()).subscribe({
      next: (d) => {
        this.detail.set(d);
        this.loading.set(false);
      },
      error: (err: ApiError) => {
        this.loading.set(false);
        this.error(err);
      },
    });
  }

  protected download(att: PurchasesAttachment): void {
    if (!att.id) {
      return;
    }
    this.api.downloadHouseholdAttachment(this.householdId(), this.purchaseId(), att.id).subscribe({
      next: (blob) => triggerBlobDownload(blob, att.fileName || 'document'),
      error: (err: ApiError) => this.error(err),
    });
  }

  protected view(att: PurchasesAttachment): void {
    if (!att.id) {
      return;
    }
    const id = att.id;
    const [hh, pid] = [this.householdId(), this.purchaseId()];
    this.viewer.set({ fileName: att.fileName || 'document', mimeType: att.mimeType, load: () => this.api.downloadHouseholdAttachment(hh, pid, id) });
  }

  private error(err: ApiError): void {
    this.messages.add({ severity: 'error', summary: this.translate.instant('toast.error'), detail: apiErrorMessage(this.translate, err) });
  }
}
