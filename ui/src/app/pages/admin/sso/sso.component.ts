import { ChangeDetectionStrategy, Component, inject, OnInit, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { TranslatePipe, TranslateService } from '@ngx-translate/core';
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { InputText } from 'primeng/inputtext';
import { Message } from 'primeng/message';
import { Textarea } from 'primeng/textarea';
import { ToggleSwitch } from 'primeng/toggleswitch';
import { map } from 'rxjs';

import { SettingsService, SsoSettingsView } from '@core/api';
import { ApiError, AuthService } from '@core/auth';
import { apiErrorMessage } from '@core/i18n/error-message';
import { FormDetailSkeletonComponent } from '@shared/components/form-detail-skeleton/form-detail-skeleton.component';

const CALLBACK_PATH = '/api/v1/auth/sso/panel/callback';

const text = () => new FormControl('', { nonNullable: true });
const lines = (value: string) => value.split('\n').map((v) => v.trim()).filter(Boolean);

/** Single sign-on (OpenID Connect) provider of the instance. */
@Component({
  selector: 'app-admin-sso',
  imports: [ReactiveFormsModule, TranslatePipe, ButtonModule, InputText, Message, Textarea, ToggleSwitch, FormDetailSkeletonComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './sso.component.html',
})
export class AdminSsoComponent implements OnInit {
  private readonly api = inject(SettingsService);
  private readonly translate = inject(TranslateService);
  private readonly messages = inject(MessageService);

  /** Super administrators only: the provider decides who logs in and with which roles. */
  protected readonly canUpdate = inject(AuthService).hasPermission('*');
  protected readonly settings = signal<SsoSettingsView | null>(null);
  protected readonly loading = signal(true);
  protected readonly saving = signal(false);

  /** The list settings are edited as one entry per line. */
  protected readonly form = new FormGroup({
    enabled: new FormControl(false, { nonNullable: true }),
    providerName: text(),
    iconUrl: text(),
    issuerUrl: text(),
    clientId: text(),
    clientSecret: text(), // write only: empty keeps the stored one
    redirectUrl: text(),
    createAccounts: new FormControl(false, { nonNullable: true }),
    additionalScopes: text(),
    roleClaim: text(),
    allowedRoles: text(),
    adminRoles: text(),
    roleMapping: text(),
  });

  /** Nothing restricts who gets an account. */
  protected readonly openToAll = toSignal(
    this.form.valueChanges.pipe(
      map(() => {
        const v = this.form.getRawValue();
        return v.createAccounts && !lines(v.allowedRoles).length;
      }),
    ),
    { initialValue: false },
  );

  ngOnInit(): void {
    this.api.getSSOSettings().subscribe({
      next: (settings) => this.show(settings),
      error: (err: ApiError) => {
        this.loading.set(false);
        this.fail(err);
      },
    });
  }

  protected save(): void {
    if (this.saving()) return;
    this.saving.set(true);
    const v = this.form.getRawValue();
    this.api
      .updateSSOSettings({
        ...v,
        clientSecret: v.clientSecret || undefined,
        additionalScopes: lines(v.additionalScopes),
        allowedRoles: lines(v.allowedRoles),
        adminRoles: lines(v.adminRoles),
        roleMapping: lines(v.roleMapping),
      })
      .subscribe({
        next: (settings) => {
          this.saving.set(false);
          this.show(settings);
          this.messages.add({
            severity: 'success',
            summary: this.translate.instant('toast.success'),
            detail: this.translate.instant('admin.sso.saved'),
          });
        },
        error: (err: ApiError) => {
          this.saving.set(false);
          this.fail(err);
        },
      });
  }

  private show(s: SsoSettingsView): void {
    const join = (list?: string[]) => (list ?? []).join('\n');
    this.settings.set(s);
    this.form.reset({
      enabled: !!s.enabled,
      providerName: s.providerName ?? '',
      iconUrl: s.iconUrl ?? '',
      issuerUrl: s.issuerUrl ?? '',
      clientId: s.clientId ?? '',
      redirectUrl: s.redirectUrl || location.origin + CALLBACK_PATH,
      createAccounts: !!s.createAccounts,
      additionalScopes: join(s.additionalScopes),
      roleClaim: s.roleClaim ?? '',
      allowedRoles: join(s.allowedRoles),
      adminRoles: join(s.adminRoles),
      roleMapping: join(s.roleMapping),
    });
    if (!this.canUpdate) this.form.disable();
    this.loading.set(false);
  }

  private fail(err: ApiError): void {
    this.messages.add({
      severity: 'error',
      summary: this.translate.instant('toast.error'),
      detail: apiErrorMessage(this.translate, err),
    });
  }
}
