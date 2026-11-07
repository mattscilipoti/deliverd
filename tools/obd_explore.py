#!/usr/bin/env python3
"""Explore a BLE ELM327-style OBD adapter (e.g. VeePeak OBDCheck BLE+).

Purpose: scan for the adapter, connect, list its GATT services/characteristics,
pick the notify + write characteristics, then give a raw-command prompt so you
can try ELM327 / OBD requests (looking for the Toyota odometer request).

Setup:   pip install bleak
Usage:   python3 tools/obd_explore.py                 # scan, pick a device
         python3 tools/obd_explore.py -a AA:BB:CC:..  # connect directly
         python3 tools/obd_explore.py --notify <uuid> --write <uuid>

At the prompt, type an ELM327 command (ATZ, 010C, ...) and Enter; the reply is
printed when the adapter sends its '>' prompt. Special commands:
  :init            ATZ, ATE0, ATL0, ATH1, ATSP6 (ISO 15765-4 CAN 11bit/500k)
  :hdr <id>        shorthand for ATSH<id>  (e.g. :hdr 7C0)
  :quit            disconnect and exit
Car must be powered (Prius: press START without brake = ignition ON, or READY).
Nothing here writes to the car beyond read requests you type yourself.
"""
import argparse
import asyncio
import sys

from bleak import BleakClient, BleakScanner

NAME_HINTS = ("obd", "veepeak", "vlink", "elm", "carista")
# Characteristic UUIDs commonly used by BLE ELM327 adapters (checked only if
# the notify/write pair is ambiguous).
LIKELY = ("fff1", "fff2", "ffe1", "bef8d6c9")

INIT = ["ATZ", "ATE0", "ATL0", "ATH1", "ATSP6"]


async def pick_device(address):
    if address:
        return address
    print("Scanning 8s for BLE devices...")
    found = await BleakScanner.discover(timeout=8.0, return_adv=True)
    devs = sorted(found.values(), key=lambda t: -(t[1].rssi or -999))
    for i, (d, adv) in enumerate(devs):
        name = d.name or adv.local_name or "?"
        flag = "*" if any(h in name.lower() for h in NAME_HINTS) else " "
        print(f"{flag}[{i}] {name:28} {d.address}  rssi={adv.rssi}")
    if not devs:
        sys.exit("No devices found. Is the adapter powered (car ignition on)?")
    choice = input("Pick index: ").strip()
    return devs[int(choice)][0].address


def pick_chars(client, notify_uuid, write_uuid):
    notify = write = None
    print("\nGATT table:")
    for svc in client.services:
        print(f"  service {svc.uuid}")
        for ch in svc.characteristics:
            props = ",".join(ch.properties)
            print(f"    char {ch.uuid}  [{props}]")
            u = ch.uuid.lower()
            if notify_uuid and u == notify_uuid.lower():
                notify = ch
            if write_uuid and u == write_uuid.lower():
                write = ch
            if not notify_uuid and notify is None and "notify" in ch.properties \
                    and any(l in u for l in LIKELY):
                notify = ch
            if not write_uuid and write is None and (
                    "write" in ch.properties or "write-without-response" in ch.properties) \
                    and any(l in u for l in LIKELY):
                write = ch
    # Fallback: first notify / first writable anywhere.
    for svc in client.services:
        for ch in svc.characteristics:
            if notify is None and not notify_uuid and "notify" in ch.properties:
                notify = ch
            if write is None and not write_uuid and (
                    "write" in ch.properties or "write-without-response" in ch.properties):
                write = ch
    return notify, write


async def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("-a", "--address")
    ap.add_argument("--notify", help="notify characteristic UUID override")
    ap.add_argument("--write", help="write characteristic UUID override")
    args = ap.parse_args()

    address = await pick_device(args.address)
    print(f"Connecting to {address} ...")
    async with BleakClient(address) as client:
        notify, write = pick_chars(client, args.notify, args.write)
        if not notify or not write:
            sys.exit("\nCould not choose notify/write characteristics; "
                     "rerun with --notify and --write.")
        print(f"\nUsing notify={notify.uuid}  write={write.uuid}")
        resp_wo = "write-without-response" in write.properties

        buf = bytearray()
        got_prompt = asyncio.Event()

        def on_data(_, data: bytearray):
            buf.extend(data)
            if b">" in buf:
                got_prompt.set()

        await client.start_notify(notify, on_data)

        async def send(cmd: str, timeout=6.0):
            buf.clear()
            got_prompt.clear()
            await client.write_gatt_char(write, (cmd + "\r").encode(), response=not resp_wo)
            try:
                await asyncio.wait_for(got_prompt.wait(), timeout)
            except asyncio.TimeoutError:
                print("(timeout, no '>' prompt; partial reply follows)")
            text = buf.decode(errors="replace").replace("\r", "\n").replace(">", "").strip()
            print(text if text else "(empty)")

        loop = asyncio.get_running_loop()
        print("Ready. Try :init, then 0100, 010C, ATDP. :quit to exit.")
        while True:
            line = (await loop.run_in_executor(None, input, "obd> ")).strip()
            if not line:
                continue
            if line == ":quit":
                break
            if line == ":init":
                for c in INIT:
                    print(f"> {c}")
                    await send(c, timeout=10.0 if c == "ATZ" else 6.0)
                continue
            if line.startswith(":hdr "):
                line = "ATSH" + line.split(None, 1)[1]
            await send(line)

        await client.stop_notify(notify)


if __name__ == "__main__":
    try:
        asyncio.run(main())
    except (KeyboardInterrupt, EOFError):
        pass
