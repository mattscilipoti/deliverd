// A hybrid logical clock. Every record is stamped with one when it changes, so that when devices
// sync (phase 3) the later change wins field by field without trusting that their clocks agree.
// A stamp is a string that sorts in time order: wall milliseconds, a counter for changes within
// one millisecond, and the device id to break the last tie.

const pad = (n, w) => n.toString(36).padStart(w, '0');

export const parseStamp = (s) => {
  const [ms, c, ...device] = s.split('-');
  return { ms: parseInt(ms, 36), counter: parseInt(c, 36), device: device.join('-') };
};

export function createClock(device, wall = Date.now) {
  let ms = 0;
  let counter = 0;
  const stamp = () => `${pad(ms, 9)}-${pad(counter, 4)}-${device}`;
  return {
    // now is a new stamp, later than every one this clock has made or seen.
    now() {
      const w = wall();
      if (w > ms) {
        ms = w;
        counter = 0;
      } else {
        counter++;
      }
      return stamp();
    },
    // receive folds in a stamp from another device, so the next one made here is later than it.
    receive(s) {
      const o = parseStamp(s);
      if (o.ms > ms || (o.ms === ms && o.counter > counter)) {
        ms = o.ms;
        counter = o.counter;
      }
    },
  };
}
