import { StatusBar } from 'expo-status-bar';
import * as Crypto from 'expo-crypto';
import * as Location from 'expo-location';
import NetInfo from '@react-native-community/netinfo';
import { useCallback, useEffect, useRef, useState } from 'react';
import { AppState, Pressable, ScrollView, StyleSheet, Text, TextInput, View } from 'react-native';
import { emptyState, load, save, sync, startSession, endSession, addEntry } from './src/store';
import type { State } from './src/store';
import { summarize } from './src/summary';
import type { Action, Entry, Session, Summary, Vendor } from './src/api';

const ACTIONS: Action[] = ['pickup', 'deliver', 'break', 'gas', 'home'];
const VENDORS: Vendor[] = ['roadie', 'doordash', 'other'];

const dollars = (cents: number) => `$${(cents / 100).toFixed(2)}`;
const num = (s: string) => (s.trim() === '' || isNaN(Number(s)) ? null : Number(s));
const cents = (s: string) => Math.round((num(s) ?? 0) * 100);

export default function App() {
  const [state, setState] = useState<State>(emptyState);
  const [loaded, setLoaded] = useState(false);
  const [now, setNow] = useState(new Date());
  const [odometer, setOdometer] = useState('');
  const [vendor, setVendor] = useState<Vendor>('roadie');
  const [pay, setPay] = useState('');
  const [expense, setExpense] = useState('');
  const [note, setNote] = useState('');
  const syncing = useRef(false);
  const stateRef = useRef(state);
  stateRef.current = state;
  const { session, entries } = state;

  // Apply a local change and persist it before anything touches the network.
  const update = useCallback((fn: (s: State) => State) => {
    const next = fn(stateRef.current);
    stateRef.current = next;
    setState(next);
    save(next).catch(() => {});
    return next;
  }, []);

  const flush = useCallback(async () => {
    if (syncing.current || stateRef.current.queue.length === 0) return;
    syncing.current = true;
    try {
      const { done, error } = await sync(stateRef.current.queue);
      if (done > 0) update(s => ({ ...s, queue: s.queue.slice(done), lastError: error ?? s.lastError }));
    } finally {
      syncing.current = false;
    }
  }, [update]);

  useEffect(() => {
    load().then(s => {
      stateRef.current = s;
      setState(s);
      setLoaded(true);
      flush();
    });
  }, [flush]);

  // Retry when the app returns to the foreground, connectivity comes back, and periodically.
  useEffect(() => {
    const sub = AppState.addEventListener('change', st => st === 'active' && flush());
    const net = NetInfo.addEventListener(st => st.isConnected && flush());
    const timer = setInterval(() => { setNow(new Date()); flush(); }, 30_000);
    return () => { sub.remove(); net(); clearInterval(timer); };
  }, [flush]);

  const summary = session ? summarize(session, entries, now) : null;

  const start = () => {
    update(s => startSession(s, Crypto.randomUUID(), num(odometer), new Date()));
    setOdometer('');
    flush();
  };

  const end = () => {
    update(s => endSession(s, num(odometer), new Date()));
    setOdometer('');
    flush();
  };

  const log = async (action: Action) => {
    if (!session) return;
    const entry: Entry = {
      id: Crypto.randomUUID(),
      session_id: session.id,
      occurred_at: new Date().toISOString(),
      action,
      odometer: num(odometer),
      vendor: action === 'pickup' || action === 'deliver' ? vendor : null,
      latitude: null,
      longitude: null,
      address: null,
      pay_cents: cents(pay),
      expense_cents: cents(expense),
      note: note.trim() || null,
    };
    // Save first, then add the location if it arrives quickly; never block logging on GPS.
    update(s => addEntry(s, entry));
    setOdometer(''); setPay(''); setExpense(''); setNote('');
    try {
      const perm = await Location.requestForegroundPermissionsAsync();
      if (perm.granted) {
        const pos = await Promise.race([
          Location.getLastKnownPositionAsync().then(p => p ?? Location.getCurrentPositionAsync({})),
          new Promise<null>(r => setTimeout(() => r(null), 3000)),
        ]);
        if (pos) entry.latitude = pos.coords.latitude, entry.longitude = pos.coords.longitude;
      }
    } catch {
      // Location is optional.
    }
    // The entry is still queued (flush hasn't run), so patch both copies before syncing.
    update(s => ({
      ...s,
      entries: s.entries.map(e => (e.id === entry.id ? entry : e)),
      queue: s.queue.map(op => (op.kind === 'createEntry' && op.body.id === entry.id ? { ...op, body: entry } : op)),
    }));
    flush();
  };

  const busy = !loaded;

  return (
    <ScrollView style={styles.screen} contentContainerStyle={styles.content}>
      <Text style={styles.title}>triplog</Text>
      {state.queue.length > 0 && <Text style={styles.muted}>{state.queue.length} change(s) waiting to sync</Text>}
      {state.lastError && <Text style={styles.error} onPress={() => update(s => ({ ...s, lastError: null }))}>Sync rejected {state.lastError} (tap to dismiss)</Text>}
      <Text style={styles.muted}>{session ? `Session started ${new Date(session.started_at).toLocaleTimeString()}` : 'No open session'}</Text>

      <TextInput style={styles.input} placeholder="Odometer" keyboardType="decimal-pad" value={odometer} onChangeText={setOdometer} />

      {!session ? (
        <Button label="Start session" onPress={start} disabled={busy} />
      ) : (
        <>
          <View style={styles.row}>
            {VENDORS.map(v => (
              <Pressable key={v} style={[styles.chip, v === vendor && styles.chipOn]} onPress={() => setVendor(v)}>
                <Text style={v === vendor ? styles.chipTextOn : undefined}>{v}</Text>
              </Pressable>
            ))}
          </View>
          <View style={styles.row}>
            <TextInput style={[styles.input, styles.flex]} placeholder="Pay $" keyboardType="decimal-pad" value={pay} onChangeText={setPay} />
            <TextInput style={[styles.input, styles.flex]} placeholder="Expense $" keyboardType="decimal-pad" value={expense} onChangeText={setExpense} />
          </View>
          <TextInput style={styles.input} placeholder="Note" value={note} onChangeText={setNote} />
          <View style={styles.row}>
            {ACTIONS.map(a => <Button key={a} label={a} onPress={() => log(a)} disabled={busy} />)}
          </View>
          <Button label="End session" onPress={end} disabled={busy} danger />
        </>
      )}

      {summary && (
        <View style={styles.card}>
          <Text>Gross {dollars(summary.gross_cents)} · Expenses {dollars(summary.expense_cents)} · Net {dollars(summary.net_cents)}</Text>
          <Text>{summary.miles.toFixed(1)} mi · Net/hr {summary.net_per_hour == null ? '–' : dollars(summary.net_per_hour * 100)}</Text>
        </View>
      )}

      {[...entries].reverse().map(e => (
        <View key={e.id} style={styles.entry}>
          <Text style={styles.bold}>{e.action}{e.vendor ? ` · ${e.vendor}` : ''}</Text>
          <Text style={styles.muted}>
            {new Date(e.occurred_at).toLocaleTimeString()}
            {e.pay_cents ? ` · +${dollars(e.pay_cents)}` : ''}
            {e.expense_cents ? ` · −${dollars(e.expense_cents)}` : ''}
            {e.note ? ` · ${e.note}` : ''}
          </Text>
        </View>
      ))}
      <StatusBar style="auto" />
    </ScrollView>
  );
}

function Button(p: { label: string; onPress: () => void; disabled?: boolean; danger?: boolean }) {
  return (
    <Pressable onPress={p.onPress} disabled={p.disabled} style={[styles.button, p.danger && styles.danger, p.disabled && styles.disabled]}>
      <Text style={styles.buttonText}>{p.label}</Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  screen: { flex: 1, backgroundColor: '#fff' },
  content: { padding: 16, paddingTop: 56, gap: 12 },
  title: { fontSize: 28, fontWeight: '700' },
  error: { color: '#b91c1c' },
  muted: { color: '#666' },
  bold: { fontWeight: '600' },
  input: { borderWidth: 1, borderColor: '#ccc', borderRadius: 8, padding: 10 },
  flex: { flex: 1 },
  row: { flexDirection: 'row', flexWrap: 'wrap', gap: 8 },
  chip: { borderWidth: 1, borderColor: '#ccc', borderRadius: 16, paddingVertical: 6, paddingHorizontal: 12 },
  chipOn: { backgroundColor: '#2563eb', borderColor: '#2563eb' },
  chipTextOn: { color: '#fff' },
  button: { backgroundColor: '#2563eb', borderRadius: 8, paddingVertical: 12, paddingHorizontal: 16 },
  danger: { backgroundColor: '#b91c1c' },
  disabled: { opacity: 0.5 },
  buttonText: { color: '#fff', fontWeight: '600', textTransform: 'capitalize' },
  card: { backgroundColor: '#f3f4f6', borderRadius: 8, padding: 12, gap: 4 },
  entry: { borderBottomWidth: StyleSheet.hairlineWidth, borderColor: '#ccc', paddingVertical: 6 },
});
