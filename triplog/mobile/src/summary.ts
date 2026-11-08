// Port of triplog/api/summary.go so the summary works offline.
import type { Entry, Session, Summary } from './api';

const rate = (cents: number, per: number) => (per > 0 ? cents / 100 / per : null);

// entries must be ordered by occurred_at. now stands in for the end of an open session.
export function summarize(s: Session, entries: Entry[], now: Date): Summary {
  const start = new Date(s.started_at).getTime();
  const end = s.ended_at ? new Date(s.ended_at).getTime() : now.getTime();
  const duration = Math.max(0, Math.floor((end - start) / 1000));

  let gross = 0;
  let expense = 0;
  let breakSec = 0;
  const odos: number[] = [];
  entries.forEach((e, i) => {
    gross += e.pay_cents;
    expense += e.expense_cents;
    if (e.odometer != null) odos.push(e.odometer);
    if (e.action === 'break') {
      const breakEnd = i + 1 < entries.length ? new Date(entries[i + 1].occurred_at).getTime() : end;
      breakSec += Math.max(0, Math.floor((breakEnd - new Date(e.occurred_at).getTime()) / 1000));
    }
  });
  for (const o of [s.start_odometer, s.end_odometer]) if (o != null) odos.push(o);
  const miles = odos.length ? Math.max(...odos) - Math.min(...odos) : 0;

  const net = gross - expense;
  const hours = duration / 3600;
  return {
    duration_sec: duration,
    break_sec: breakSec,
    active_sec: Math.max(0, duration - breakSec),
    gross_cents: gross,
    expense_cents: expense,
    net_cents: net,
    miles,
    gross_per_hour: rate(gross, hours),
    net_per_hour: rate(net, hours),
    gross_per_mile: rate(gross, miles),
    net_per_mile: rate(net, miles),
  };
}
