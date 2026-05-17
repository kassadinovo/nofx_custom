import sqlite3, json, re
from datetime import datetime, timezone, timedelta

conn = sqlite3.connect("data/data.db")
conn.text_factory = str
cur = conn.cursor()

cst = timedelta(hours=8)
utc = timezone.utc

trades = [
    ("HYPEUSDT", "SHORT", -0.1181, "2026-05-12 01:16:52", "2026-05-12 01:36:45"),
    ("LAYERUSDT", "SHORT", -0.6956, "2026-05-12 01:06:32", "2026-05-12 01:46:27"),
    ("ASTERUSDT", "SHORT", -0.2482, "2026-05-12 01:02:10", "2026-05-12 01:46:31"),
    ("ENAUSDT", "LONG", -0.0028, "2026-05-12 01:41:24", "2026-05-12 01:51:16"),
    ("VVVUSDT", "LONG", 0.9833, "2026-05-12 02:01:32", "2026-05-12 02:13:24"),
    ("UNIUSDT", "SHORT", -0.126, "2026-05-12 02:25:56", "2026-05-12 02:51:07"),
    ("SEIUSDT", "LONG", -0.129, "2026-05-12 02:11:32", "2026-05-12 03:01:20"),
    ("CHIPUSDT", "SHORT", 0.6199, "2026-05-12 01:41:33", "2026-05-12 03:31:03"),
    ("LDOUSDT", "SHORT", -0.5216, "2026-05-12 03:26:18", "2026-05-12 04:06:13"),
    ("ONDOUSDT", "LONG", 0.5225, "2026-05-12 03:11:10", "2026-05-12 04:20:59"),
    ("ENAUSDT", "LONG", -0.1642, "2026-05-12 03:35:59", "2026-05-12 04:21:03"),
    ("ONDOUSDT", "LONG", -0.9344, "2026-05-12 04:25:54", "2026-05-12 04:57:04"),
    ("CHIPUSDT", "SHORT", 0.2051, "2026-05-12 04:11:15", "2026-05-12 05:11:00"),
    ("TONUSDT", "LONG", -0.5227, "2026-05-12 05:01:02", "2026-05-12 05:20:40"),
    ("WLDUSDT", "LONG", -1.5848, "2026-05-12 05:16:10", "2026-05-12 06:23:33"),
    ("PAXGUSDT", "LONG", 0.0855, "2026-05-12 06:26:10", "2026-05-12 07:05:54"),
    ("LAYERUSDT", "SHORT", 0.3324, "2026-05-12 06:00:50", "2026-05-12 07:25:38"),
    ("LDOUSDT", "SHORT", -0.1924, "2026-05-12 05:56:23", "2026-05-12 07:25:40"),
    ("LINKUSDT", "SHORT", -0.2387, "2026-05-12 07:10:36", "2026-05-12 07:40:28"),
    ("AVAXUSDT", "LONG", -0.03, "2026-05-12 07:45:54", "2026-05-12 08:00:38"),
    ("NEARUSDT", "SHORT", -0.021, "2026-05-12 08:06:12", "2026-05-12 08:35:48"),
    ("DOGEUSDT", "LONG", 0.0393, "2026-05-12 07:40:36", "2026-05-12 08:50:49"),
    ("ENAUSDT", "SHORT", 0.3593, "2026-05-12 07:31:01", "2026-05-12 08:50:51"),
    ("SUIUSDT", "LONG", -0.4122, "2026-05-12 09:01:21", "2026-05-12 09:06:18"),
    ("XRPUSDT", "LONG", -0.0314, "2026-05-12 09:10:59", "2026-05-12 09:26:04"),
    ("HYPEUSDT", "SHORT", 1.3075, "2026-05-12 08:41:01", "2026-05-12 11:27:10"),
]

# Parse entry times to UTC datetime
trade_data = {}
for sym, side, pnl, entry_str, exit_str in trades:
    entry_dt = datetime.strptime(entry_str, "%Y-%m-%d %H:%M:%S") - cst
    entry_dt = entry_dt.replace(tzinfo=utc)
    trade_data[sym] = (entry_dt, side, pnl, entry_str, exit_str)

# Get all decision_records with decisions
cur.execute("""
    SELECT cycle_number, timestamp, decisions, input_prompt
    FROM decision_records
    WHERE cycle_number >= 1500 AND decisions IS NOT NULL AND decisions != '[]'
    ORDER BY cycle_number
""")

rows = cur.fetchall()
print(f"Total records with decisions: {len(rows)}")

# Match trades to cycles
trade_to_cycle = {}
cycle_to_trade = {}  # reverse

for cyc, ts_str, decisions_json, prompt in rows:
    try:
        decs = json.loads(decisions_json)
    except:
        continue
    if not isinstance(decs, list):
        continue

    # Parse timestamp: '2026-05-11 17:06:35.3617187+00:00'
    import re as re2
    m = re2.match(r'(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})\.?\d*', ts_str)
    rec_dt = datetime.strptime(m.group(1), "%Y-%m-%d %H:%M:%S").replace(tzinfo=utc)

    for d in decs:
        if not isinstance(d, dict):
            continue
        sym = d.get("symbol", "")
        action = d.get("action", "")
        if action in ("open_long", "open_short") and sym in trade_data:
            entry_dt, tside, pnl, entry_str, exit_str = trade_data[sym]
            diff = (entry_dt - rec_dt).total_seconds()
            if 0 <= diff <= 900:
                if sym not in trade_to_cycle or diff < trade_to_cycle[sym][0]:
                    trade_to_cycle[sym] = (diff, cyc, action, prompt)
                    cycle_to_trade[cyc] = sym

print("\n=== Trade → Cycle Mapping ===")
print(f"{'Symbol':>10s} {'Side':>5s} {'PnL':>10s} {'Cycle':>6s} {'Delta':>6s}")
print("-" * 45)
for sym in sorted(trade_to_cycle.keys(), key=lambda s: trade_data[s][0]):
    diff, cyc, action, prompt = trade_to_cycle[sym]
    entry_dt, side, pnl, entry_str, exit_str = trade_data[sym]
    print(f"{sym:>10s} {side:>5s} {pnl:>+10.4f} {cyc:>6d} {diff:>5.0f}s")

print(f"\nMatched: {len(trade_to_cycle)}/{len(trades)}")
missed = [s for s in trade_data if s not in trade_to_cycle]
for sym in missed:
    entry_dt, side, pnl, entry_str, exit_str = trade_data[sym]
    print(f"MISSED: {sym:>10s} {side:>5s} pnl={pnl:>+8.4f} entry={entry_str}")

conn.close()
