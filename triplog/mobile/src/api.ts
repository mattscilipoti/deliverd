// Client for the triplog API. Configure with EXPO_PUBLIC_API_URL and EXPO_PUBLIC_API_TOKEN.
const baseUrl = process.env.EXPO_PUBLIC_API_URL ?? 'http://localhost:8080';
const token = process.env.EXPO_PUBLIC_API_TOKEN ?? '';

export type Action = 'pickup' | 'deliver' | 'break' | 'gas' | 'home';
export type Vendor = 'roadie' | 'doordash' | 'other';

export interface Session {
  id: string;
  started_at: string;
  ended_at: string | null;
  start_odometer: number | null;
  end_odometer: number | null;
}

export interface Entry {
  id: string;
  session_id: string;
  occurred_at: string;
  odometer: number | null;
  action: Action;
  vendor: Vendor | null;
  latitude: number | null;
  longitude: number | null;
  address: string | null;
  pay_cents: number;
  expense_cents: number;
  note: string | null;
}

export interface Summary {
  duration_sec: number;
  break_sec: number;
  active_sec: number;
  gross_cents: number;
  expense_cents: number;
  net_cents: number;
  miles: number;
  gross_per_hour: number | null;
  net_per_hour: number | null;
  gross_per_mile: number | null;
  net_per_mile: number | null;
}

export class HttpError extends Error {
  constructor(public status: number, message: string) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(baseUrl + path, {
    method,
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }));
    throw new HttpError(res.status, err.error ?? res.statusText);
  }
  return (await res.json()) as T;
}

// All writes are idempotent on their ids, so a queued op can be retried safely.
export interface StartSessionBody {
  id: string;
  started_at: string;
  start_odometer: number | null;
}
export interface EndSessionBody {
  ended_at: string;
  end_odometer: number | null;
}

export const startSession = (b: StartSessionBody) => request<Session>('POST', '/sessions', b);
export const endSession = (id: string, b: EndSessionBody) =>
  request<Session>('POST', `/sessions/${id}/end`, b);
export const createEntry = (e: Entry) => request<Entry>('POST', '/entries', e);
