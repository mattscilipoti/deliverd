import { StatusBar } from 'expo-status-bar';
import * as Crypto from 'expo-crypto';
import * as Location from 'expo-location';
import { useCallback, useEffect, useState } from 'react';
import { Alert, Pressable, ScrollView, StyleSheet, Text, TextInput, View } from 'react-native';
import * as api from './src/api';
import type { Action, Entry, Session, Summary, Vendor } from './src/api';

const ACTIONS: Action[] = ['pickup', 'deliver', 'break', 'gas', 'home'];
const VENDORS: Vendor[] = ['roadie', 'doordash', 'other'];

const dollars = (cents: number) => `$${(cents / 100).toFixed(2)}`;
const num = (s: string) => (s.trim() === '' || isNaN(Number(s)) ? null : Number(s));
const cents = (s: string) => Math.round((num(s) ?? 0) * 100);

export default function App() {
  const [session, setSession] = useState<Session | null>(null);
  const [entries, setEntries] = useState<Entry[]>([]);
  const [summary, setSummary] = useState<Summary | null>(null);
  const [odometer, setOdometer] = useState('');
  const [vendor, setVendor] = useState<Vendor>('roadie');
  const [pay, setPay] = useState('');
  const [expense, setExpense] = useState('');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);

  const refresh = useCallback(async () => {
    const s = await api.currentSession();
    setSession(s);
    if (s) {
      setEntries((await api.listEntries(s.id)) ?? []);
      setSummary(await api.sessionSummary(s.id));
    } else {
      setEntries([]);
      setSummary(null);
    }
  }, []);

  const run = useCallback(async (fn: () => Promise<void>) => {
    setBusy(true);
    try {
      await fn();
      await refresh();
    } catch (e) {
      Alert.alert('Error', e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }, [refresh]);

  useEffect(() => { run(async () => {}); }, [run]);

  const start = () => run(async () => {
    await api.startSession(Crypto.randomUUID(), num(odometer));
    setOdometer('');
  });

  const end = () => run(async () => {
    if (session) await api.endSession(session.id, num(odometer));
    setOdometer('');
  });

  const log = (action: Action) => run(async () => {
    if (!session) return;
    let coords: { latitude: number; longitude: number } | null = null;
    try {
      const perm = await Location.requestForegroundPermissionsAsync();
      if (perm.granted) coords = (await Location.getCurrentPositionAsync({})).coords;
    } catch {
      // Location is optional; log the entry without it.
    }
    await api.createEntry({
      id: Crypto.randomUUID(),
      session_id: session.id,
      occurred_at: new Date().toISOString(),
      action,
      odometer: num(odometer),
      vendor: action === 'pickup' || action === 'deliver' ? vendor : null,
      latitude: coords?.latitude ?? null,
      longitude: coords?.longitude ?? null,
      pay_cents: cents(pay),
      expense_cents: cents(expense),
      note: note.trim() || null,
    });
    setOdometer(''); setPay(''); setExpense(''); setNote('');
  });

  return (
    <ScrollView style={styles.screen} contentContainerStyle={styles.content}>
      <Text style={styles.title}>triplog</Text>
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
