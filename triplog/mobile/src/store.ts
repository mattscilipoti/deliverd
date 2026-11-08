// Local-first state: the phone is the source of truth for the open session.
// Writes land here immediately and are queued; sync() replays the queue to the API.
import AsyncStorage from '@react-native-async-storage/async-storage';
import * as api from './api';
import type { Entry, Session } from './api';

export type Op =
  | { kind: 'startSession'; body: api.StartSessionBody }
  | { kind: 'endSession'; id: string; body: api.EndSessionBody }
  | { kind: 'createEntry'; body: Entry };

export interface State {
  session: Session | null;
  entries: Entry[];
  queue: Op[];
  // The last op the server permanently rejected (and which was dropped).
  lastError: string | null;
}

export const emptyState: State = { session: null, entries: [], queue: [], lastError: null };

const KEY = 'triplog/state/v1';

export async function load(): Promise<State> {
  try {
    const raw = await AsyncStorage.getItem(KEY);
    return raw ? { ...emptyState, ...JSON.parse(raw) } : emptyState;
  } catch {
    return emptyState;
  }
}

export const save = (s: State) => AsyncStorage.setItem(KEY, JSON.stringify(s));

const byTime = (a: Entry, b: Entry) => a.occurred_at.localeCompare(b.occurred_at);

export function startSession(s: State, id: string, startOdometer: number | null, now: Date): State {
  const body = { id, started_at: now.toISOString(), start_odometer: startOdometer };
  const session: Session = { id, started_at: body.started_at, ended_at: null, start_odometer: startOdometer, end_odometer: null };
  return { ...s, session, entries: [], queue: [...s.queue, { kind: 'startSession', body }] };
}

export function endSession(s: State, endOdometer: number | null, now: Date): State {
  if (!s.session) return s;
  const body = { ended_at: now.toISOString(), end_odometer: endOdometer };
  const queue: Op[] = [...s.queue, { kind: 'endSession', id: s.session.id, body }];
  return { ...s, session: null, entries: [], queue };
}

export function addEntry(s: State, entry: Entry): State {
  if (!s.session) return s;
  return { ...s, entries: [...s.entries, entry].sort(byTime), queue: [...s.queue, { kind: 'createEntry', body: entry }] };
}

function send(op: Op) {
  switch (op.kind) {
    case 'startSession': return api.startSession(op.body);
    case 'endSession': return api.endSession(op.id, op.body);
    case 'createEntry': return api.createEntry(op.body);
  }
}

// Replays queued ops in order and reports how many left the queue. Network
// failures and 5xx keep the op for the next attempt; other HTTP errors are
// permanent, so the op is dropped and reported in error rather than blocking
// everything behind it. The queue is append-only, so the caller removes `done`
// ops from its front even if more were added meanwhile.
export async function sync(queue: Op[]): Promise<{ done: number; error: string | null }> {
  let done = 0;
  let error: string | null = null;
  for (const op of queue) {
    try {
      await send(op);
    } catch (e) {
      if (e instanceof api.HttpError && e.status < 500) {
        error = `${op.kind}: ${e.message}`;
      } else {
        break;
      }
    }
    done++;
  }
  return { done, error };
}
