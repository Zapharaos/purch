import { formatDate } from '@angular/common';

import { NotificationsNotification } from '@core/api';
import { formatMoney, localeForLang } from '@shared/money/money';
import { countryName } from '@shared/utils/country';
import { parseUserAgent } from '@shared/utils/user-agent';

/** Everything a row needs to render a notification, resolved for one language. */
export interface NotificationView {
  icon: string;
  /** Tailwind classes for the icon bubble. */
  tone: string;
  titleKey: string;
  bodyKey: string;
  params: Record<string, string | number>;
  /** Router commands of the related screen, or null. */
  link: unknown[] | null;
}

type Data = Record<string, unknown>;

const TONES = {
  danger: 'bg-red-500/10 text-red-600 dark:text-red-400',
  warn: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
  info: 'bg-primary-500/10 text-primary-600 dark:text-primary-400',
  neutral: 'bg-surface-200/60 dark:bg-surface-700/60 text-surface-600 dark:text-surface-300',
};

/**
 * Maps a notification (type + `data` payload filled by the backend reminders job)
 * to its icon, i18n keys, message parameters and target screen. Unknown types
 * degrade to a neutral, link-less row.
 */
export function notificationView(n: NotificationsNotification, lang: string, dateFormat?: string): NotificationView {
  const d = (n.data ?? {}) as Data;
  const locale = localeForLang(lang);
  const str = (k: string) => (typeof d[k] === 'string' ? (d[k] as string) : '');
  const num = (k: string) => (typeof d[k] === 'number' ? (d[k] as number) : 0);
  const money = (k: string) => formatMoney(num(k), str('currency') || 'EUR', locale);
  const date = (k: string) => {
    const v = str(k);
    try {
      return v ? formatDate(v, dateFormat || 'mediumDate', locale) : '';
    } catch {
      return v;
    }
  };
  const purchase = n.purchaseId ? ['/app/purchases', n.purchaseId] : null;
  const base = { titleKey: `notifications.type.${n.type}.title`, bodyKey: `notifications.type.${n.type}.body` };

  switch (n.type) {
    case 'refund_overdue':
      return {
        ...base,
        icon: 'pi pi-clock',
        tone: TONES.danger,
        params: { label: n.purchaseLabel ?? '', amount: money('amountCents'), date: date('expectedRefundAt') },
        link: purchase,
      };
    case 'cashback_pending':
      return {
        ...base,
        icon: 'pi pi-wallet',
        tone: TONES.warn,
        params: { label: n.purchaseLabel ?? '', amount: money('cashbackCents'), days: num('days') },
        link: purchase,
      };
    case 'subscription_upcoming':
      return {
        ...base,
        icon: 'pi pi-calendar',
        tone: TONES.info,
        params: { label: n.subscriptionLabel ?? '', amount: money('amountCents'), date: date('nextOccurrenceAt') },
        link: n.subscriptionId ? ['/app/subscriptions', n.subscriptionId, 'edit'] : ['/app/subscriptions'],
      };
    case 'subscription_generated':
      return {
        ...base,
        icon: 'pi pi-sync',
        tone: TONES.info,
        params: { label: n.purchaseLabel || n.subscriptionLabel || '', amount: money('amountCents'), date: date('purchasedAt') },
        link: purchase,
      };
    case 'return_deadline':
      return {
        ...base,
        icon: 'pi pi-replay',
        tone: TONES.danger,
        params: { label: n.purchaseLabel ?? '', date: date('returnDeadline'), days: num('days') },
        link: purchase,
      };
    case 'warranty_expiring':
      return {
        ...base,
        icon: 'pi pi-shield',
        tone: TONES.warn,
        params: { label: n.purchaseLabel ?? '', date: date('warrantyUntil'), days: num('days') },
        link: purchase,
      };
    case 'draft_ready':
      return {
        ...base,
        icon: 'pi pi-sparkles',
        tone: TONES.info,
        params: { label: str('label') || str('subject') || str('fileName') },
        link: ['/app/documents'],
      };
    case 'household_invited':
      return {
        ...base,
        icon: 'pi pi-users',
        tone: TONES.info,
        params: { name: str('invitedBy') || '?', household: str('householdName') },
        link: ['/app/household'],
      };
    case 'household_joined':
      return {
        ...base,
        icon: 'pi pi-user-plus',
        tone: TONES.info,
        params: { name: str('memberName') || '?', household: str('householdName') },
        link: str('householdId') ? ['/app/household'] : null,
      };
    case 'login_suspicious': {
      const { browser, os } = parseUserAgent(str('userAgent'));
      return {
        ...base,
        icon: 'pi pi-shield',
        tone: TONES.danger,
        params: {
          country: countryName(str('countryCode'), lang) || str('countryCode') || '?',
          device: [browser, os].filter(Boolean).join(' · ') || '?',
          date: date('occurredAt'),
        },
        link: ['/app/profile/sessions'],
      };
    }
    default:
      return {
        titleKey: 'notifications.type.unknown.title',
        bodyKey: 'notifications.type.unknown.body',
        icon: 'pi pi-bell',
        tone: TONES.neutral,
        params: {},
        link: null,
      };
  }
}
