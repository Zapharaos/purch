import { EventsAuthEvent, EventsEventType } from '@core/api';

type TagSeverity = 'success' | 'info' | 'warn' | 'danger' | 'secondary';

/** Color of the events that stand out. */
const EVENT_SEVERITY: Partial<Record<EventsEventType, TagSeverity>> = {
  login_success: 'success',
  login_failure: 'warn',
  login_suspicious: 'danger',
  two_factor_disabled: 'warn',
  user_delete: 'warn',
  user_block: 'warn',
};

/** Tag color of an event type. */
export function auditSeverity(type: EventsEventType | undefined): TagSeverity {
  return (type && EVENT_SEVERITY[type]) || 'secondary';
}

/** A refused or failed action, whose label alone would read as done. "Failed login" already says so. */
export function auditFailed(e: EventsAuthEvent): boolean {
  return e.status === 'failure' && e.eventType !== 'login_failure';
}
