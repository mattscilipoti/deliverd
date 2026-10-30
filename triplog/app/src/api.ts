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

async function request<T>(method: string, path: string, body?: unknown): Promise<T | null> {
  const res = await fetch(baseUrl + path, {
    method,
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (res.status === 404) return null;
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(err.error ?? res.statusText);
  }
  return res.status === 204 ? null : ((await res.json()) as T);
}

export const currentSession = () => request<Session>('GET', '/sessions/current');
export const startSession = (id: string, startOdometer: number | null) =>
  request<Session>('POST', '/sessions', { id, start_odometer: startOdometer });
export const endSession = (id: string, endOdometer: number | null) =>
  request<Session>('POST', `/sessions/${id}/end`, { end_odometer: endOdometer });
export const listEntries = (sessionId: string) =>
  request<Entry[]>('GET', `/sessions/${sessionId}/entries`);
export const sessionSummary = (sessionId: string) =>
  request<Summary>('GET', `/sessions/${sessionId}/summary`);
export const createEntry = (entry: Partial<Entry> & Pick<Entry, 'id' | 'session_id' | 'occurred_at' | 'action'>) =>
  request<Entry>('POST', '/entries', entry);
