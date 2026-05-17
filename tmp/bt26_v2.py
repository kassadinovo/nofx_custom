import sqlite3, json, re
from datetime import datetime, timezone, timedelta

conn = sqlite3.connect("data/data.db")
conn.text_factory = str
cur = conn.cursor()

cst = timedelta(hours=8)
utc = timezone.utc

trades = [
    ("HYPEUSDT", "SHORT", -0.1181, "2026-05-12 01:16:52"),
    ("LAYERUSDT", "SHORT", -0.6956, "2026-05-12 01:06:32"),
    ("ASTERUSDT", "SHORT", -0.2482, "2026-05-12 01:02:10"),
    ("ENAUSDT", "LONG", -0.0028, "2026-05-12 01:41:24"),
    ("VVVUSDT", "LONG", 0.9833, "2026-05-12 02:01:32"),
    ("UNIUSDT", "SHORT", -0.126, "2026-05-12 02:25:56"),
    ("SEIUSDT", "LONG", -0.129, "2026-05-12 02:11:32"),
    ("CHIPUSDT", "SHORT", 0.6199, "2026-05-12 01:41:33"),
    ("LDOUSDT", "SHORT", -0.5216, "2026-05-12 03:26:18"),
    ("ONDOUSDT", "LONG", 0.5225, "2026-05-12 03:11:10"),
    ("ENAUSDT", "LONG", -0.1642, "2026-05-12 03:35:59"),
    ("ONDOUSDT", "LONG", -0.9344, "2026-05-12 04:25:54"),
    ("CHIPUSDT", "SHORT", 0.2051, "2026-05-12 04:11:15"),
    ("TONUSDT", "LONG", -0.5227, "2026-05-12 05:01:02"),
    ("WLDUSDT", "LONG", -1.5848, "2026-05-12 05:16:10"),
    ("PAXGUSDT", "LONG", 0.0855, "2026-05-12 06:26:10"),
    ("LAYERUSDT", "SHORT", 0.3324, "2026-05-12 06:00:50"),
    ("LDOUSDT", "SHORT", -0.1924, "2026-05-12 05:56:23"),
    ("LINKUSDT", "SHORT", -0.2387, "2026-05-12 07:10:36"),
    ("AVAXUSDT", "LONG", -0.03, "2026-05-12 07:45:54"),
    ("NEARUSDT", "SHORT", -0.021, "2026-05-12 08:06:12"),
    ("DOGEUSDT", "LONG", 0.0393, "2026-05-12 07:40:36"),
    ("ENAUSDT", "SHORT", 0.3593, "2026-05-12 07:31:01"),
    ("SUIUSDT", "LONG", -0.4122, "2026-05-12 09:01:21"),
    ("XRPUSDT", "LONG", -0.0314, "2026-05-12 09:10:59"),
    ("HYPEUSDT", "SHORT", 1.3075, "2026-05-12 08:41:01"),
]

# Build a lookup from CST entry time to trade info
trade_lookup = {}
for sym, side, pnl, entry_str in trades:
    entry_utc = (datetime.strptime(entry_str, "%Y-%m-%d %H:%M:%S") - cst).replace(tzinfo=utc)
    trade_lookup[sym.upper()] = (entry_utc, side, pnl, entry_str)

# Parse timestamp
def parse_ts(ts_str):
    m = re.match(r'(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})', ts_str)
    return datetime.strptime(m.group(1), "%Y-%m-%d %H:%M:%S").replace(tzinfo=utc)

# Get all decision_records with input_prompt from relevant range
cur.execute("""
    SELECT cycle_number, timestamp, input_prompt, decisions
    FROM decision_records
    WHERE cycle_number >= 1500 AND input_prompt IS NOT NULL AND input_prompt != ''
    ORDER BY cycle_number
""")
rows = cur.fetchall()

# For each trade, find the cycle whose input_prompt contains the symbol's structured signal
def parse_structured_signal(prompt_text, symbol):
    pattern = rf'=== {re.escape(symbol)}.*?结构化信号摘要 ===(.+?)(?=====|$)'
    match = re.search(pattern, prompt_text, re.DOTALL)
    if not match:
        return None
    block = match.group(1)
    scores = {}
    for tf in ["1h", "15m", "1m"]:
        tfp = rf'{tf}:.*?→\s*(\S+).*?((?:\+1分|\(偏方向不计分\)))'
        m = re.search(tfp, block)
        if m:
            label = m.group(1)
            scoring = m.group(2)
            direction = 0
            if label in ("多头", "BULLISH"):
                direction = 1
            elif label in ("空头", "BEARISH"):
                direction = -1
            elif "偏多" in label or "bias up" in label:
                direction = 1
            elif "偏空" in label or "bias down" in label:
                direction = -1
            has_score = 1 if ("+1分" in scoring or "+1pt" in scoring) else 0
            scores[tf] = {"direction": direction, "score": has_score, "label": label}
    total_match = re.search(r"【总分:\s*(\d+)/(\d+)", block)
    if total_match:
        scores["display_score"] = int(total_match.group(1))
        scores["max_score"] = int(total_match.group(2))
    # Check for momentum info
    mom_match = re.search(r"动量距1H EMA20:.*?([+-]\d+\.\d+)%.*?([✅❌])", block)
    if mom_match:
        scores["momentum_pct"] = float(mom_match.group(1))
        scores["momentum_ok"] = mom_match.group(2) == "✅"
    return scores

# Match trades
results = []
errors = []

for sym in sorted(trade_lookup.keys()):
    entry_utc, side, pnl, entry_str = trade_lookup[sym]

    # Find cycle closest to entry time (within 15 min before)
    best_cycle = None
    best_diff = 9999
    best_prompt = None

    for cyc, ts_str, prompt, dec_json in rows:
        rec_dt = parse_ts(ts_str)
        diff = (entry_utc - rec_dt).total_seconds()
        if 0 <= diff <= 900:  # within 15 min before entry
            if sym in prompt:
                if diff < best_diff:
                    best_diff = diff
                    best_cycle = cyc
                    best_prompt = prompt

    if best_cycle:
        signals = parse_structured_signal(best_prompt, sym)
        if signals:
            results.append((sym, side, pnl, best_cycle, signals, entry_str))
        else:
            errors.append(f"{sym}: cycle {best_cycle} has prompt but parse failed")
    else:
        errors.append(f"{sym}: no matching cycle found")

# Print results
print(f"\n=== Matched {len(results)}/{len(trades)} ===")
print(f"{'Symbol':>10s} {'Side':>5s} {'PnL':>10s} {'Cycle':>6s} {'1H':>8s} {'15M':>8s} {'1M':>8s} {'Score':>6s} {'Momentum':>9s}")
print("-" * 75)
for sym, side, pnl, cyc, sig, entry_str in results:
    h1 = sig.get("1h", {}); m15 = sig.get("15m", {}); m1 = sig.get("1m", {})
    h1s = f"{h1.get('direction',0):+d}({h1.get('score',0)})"
    m15s = f"{m15.get('direction',0):+d}({m15.get('score',0)})"
    m1s = f"{m1.get('direction',0):+d}({m1.get('score',0)})"
    sc = f"{sig.get('display_score','?')}/{sig.get('max_score','?')}"
    mom = f"{sig.get('momentum_pct','?'):>+5.1f}%" if 'momentum_pct' in sig else "?"
    print(f"{sym:>10s} {side:>5s} {pnl:>+10.4f} {cyc:>6d} {h1s:>8s} {m15s:>8s} {m1s:>8s} {sc:>6s} {mom:>9s}")

if errors:
    print(f"\n=== Errors ({len(errors)}) ===")
    for e in errors:
        print(f"  {e}")

conn.close()
