import { PaymentsPayment, PaymentsPaymentInput } from '@core/api';

/**
 * An article a refund / resale / debt can target. `value` is the item id, or a
 * temporary key for an article not saved yet (purchase form).
 */
export interface MoneyFormItem {
  value: string;
  label: string;
  /** Units of the article (quantity picker shown when > 1). */
  quantity: number;
  /** Units already taken by explicit refund / resale quantities on the article. */
  usedUnits?: number;
  /** Thumbnail: an image attachment of the item, if any. */
  purchaseId?: string;
  imageId?: string;
}

/** Amount typed in a form (unit) → cents; null stays null. */
export function toCents(v: number | null | undefined): number | undefined {
  return v == null ? undefined : Math.round(v * 100);
}

/** Cents → amount for a form field. */
export function fromCents(v: number | null | undefined): number | null {
  return v == null ? null : v / 100;
}

/** A payment as the user sees it: a single debit or a whole instalment plan. */
export interface PaymentEntry {
  /** Id of the first row (used to edit / delete the entry). */
  id: string;
  rows: PaymentsPayment[];
}

/** Groups the instalments of a plan into one entry (single payments stay alone). */
export function groupPayments(list: PaymentsPayment[]): PaymentEntry[] {
  const out: PaymentEntry[] = [];
  const plans = new Map<string, PaymentEntry>();
  for (const p of list) {
    if (p.planId && (p.installmentCount ?? 1) > 1) {
      const e = plans.get(p.planId);
      if (e) {
        e.rows.push(p);
        continue;
      }
      const n: PaymentEntry = { id: p.id!, rows: [p] };
      plans.set(p.planId, n);
      out.push(n);
    } else {
      out.push({ id: p.id!, rows: [p] });
    }
  }
  for (const e of out) {
    e.rows.sort((a, b) => (a.installmentIndex ?? 0) - (b.installmentIndex ?? 0));
    e.id = e.rows[0].id!;
  }
  return out;
}

/** The creation payload equivalent to existing payment rows (edit form values). */
export function paymentInputOf(rows: PaymentsPayment[]): PaymentsPaymentInput {
  const first = rows[0] ?? {};
  const n = rows.length;
  let intervalDays = 0;
  if (n > 1 && first.dueDate && rows[1].dueDate) {
    const days = Math.round((Date.parse(rows[1].dueDate) - Date.parse(first.dueDate)) / 86400000);
    intervalDays = days === 14 || days === 30 ? days : 0;
  }
  return {
    amountCents: rows.reduce((s, r) => s + (r.amountCents ?? 0), 0),
    dueDate: first.dueDate,
    accountId: first.accountId,
    methodId: first.methodId,
    channel: first.channel || undefined,
    installments: n > 1 ? n : undefined,
    intervalDays: n > 1 ? intervalDays : undefined,
    note: first.note || undefined,
    baseAmountCents: n === 1 ? first.baseAmountCents : undefined,
    paid: first.paid,
  };
}

/** A refund / resale as far as article units go. */
export interface UnitEvent {
  itemId?: string;
  itemIds?: string[];
  quantity?: number;
}

/** The article an event takes units of (a refund's item, a single-article resale). */
export function unitItem(e: UnitEvent): string | undefined {
  return e.itemId ?? (e.itemIds?.length === 1 ? e.itemIds[0] : undefined);
}

/** Explicit units taken on each article by the given refunds and resales. */
export function usedUnitsByItem(events: UnitEvent[]): Map<string, number> {
  const out = new Map<string, number>();
  for (const e of events) {
    const id = unitItem(e);
    if (id && e.quantity) {
      out.set(id, (out.get(id) ?? 0) + e.quantity);
    }
  }
  return out;
}

/**
 * Most units an event may take on `it`: its quantity minus what the other
 * refunds / resales already take (the edited event's own units given back).
 */
export function unitsLeft(it: MoneyFormItem, editing?: UnitEvent | null): number {
  const own = editing && unitItem(editing) === it.value ? (editing.quantity ?? 0) : 0;
  return Math.max(1, it.quantity - (it.usedUnits ?? 0) + own);
}
