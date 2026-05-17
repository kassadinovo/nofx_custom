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

# Build unique entries (some symbols traded multiple times)
# Use (symbol, entry_time) as key
trade_entries = {}
for sym, side, pnl, entry_str in trades:
    entry_utc = (datetime.strptime(entry_str, "%Y-%m-%d %H:%M:%S") - cst).replace(tzinfo=utc)
    key = (sym, entry_str)
    trade_entries[key] = (sym, side, pnl, entry_utc, entry_str)

def parse_ts(ts_str):
    m = re.match(r'(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})', ts_str)
    return datetime.strptime(m.group(1), "%Y-%m-%d %H:%M:%S").replace(tzinfo=utc)

# Get all decision_records with input_prompt
cur.execute("""
    SELECT cycle_number, timestamp, input_prompt
    FROM decision_records
    WHERE cycle_number >= 1500 AND input_prompt IS NOT NULL AND input_prompt != ''
    ORDER BY cycle_number
""")
all_rows = cur.fetchall()
print(f"Total records: {len(all_rows)}")

# Pre-index: for each cycle, find which symbols have structured signal sections
# Pattern: === SYMBOL 结构化信号摘要 === or === SYMBOL Structured Signal Summary ===
cycle_symbols = {}
cycle_prompts = {}

for cyc, ts_str, prompt in all_rows:
    rec_dt = parse_ts(ts_str)
    cycle_prompts[cyc] = (rec_dt, prompt)

    # Find all symbols with structured signal
    found_syms = re.findall(r'=== (\w+USDT) (?:结构化信号摘要|Structured Signal Summary) ===', prompt)
    cycle_symbols[cyc] = found_syms

# For each trade, find the cycle where it was analyzed as a candidate
def find_best_cycle(symbol, entry_utc):
    """Find the cycle closest to entry time where the symbol was a candidate"""
    candidates = []
    for cyc, syms in cycle_symbols.items():
        if symbol in syms:
            rec_dt, prompt = cycle_prompts[cyc]
            diff = (entry_utc - rec_dt).total_seconds()
            if 0 <= diff <= 1200:  # within 20 min before entry
                candidates.append((diff, cyc, prompt))

    if not candidates:
        return None, None

    candidates.sort()
    return candidates[0][1], candidates[0][2]

# Parse structured signal
def parse_structured_signal(prompt_text, symbol):
    pattern = rf'=== {re.escape(symbol)}.*?结构化信号摘要 ===(.+?)(?=====|$)'
    match = re.search(pattern, prompt_text, re.DOTALL)
    if not match:
        pattern_en = rf'=== {re.escape(symbol)}.*?Structured Signal Summary ===(.+?)(?=====|$)'
        match = re.search(pattern_en, prompt_text, re.DOTALL)
    if not match:
        return None
    block = match.group(1)
    scores = {}
    for tf in ["1h", "15m", "1m"]:
        tfp = rf'{tf}:.*?→\s*(\S+).*?((?:\+1[分pt]|\(偏方向不计分\)|\(no pt\)))'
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
            has_score = 1 if ("+1" in scoring) else 0
            scores[tf] = {"direction": direction, "score": has_score, "label": label}
    total_match = re.search(r"【总分:\s*(\d+)/(\d+)】", block)
    if total_match:
        scores["display_score"] = int(total_match.group(1))
        scores["max_score"] = int(total_match.group(2))
    else:
        total_match_en = re.search(r"【Score:\s*(\d+)/(\d+)】", block)
        if total_match_en:
            scores["display_score"] = int(total_match_en.group(1))
            scores["max_score"] = int(total_match_en.group(2))
    # Momentum info
    mom_match = re.search(r"([+-]\d+\.\d+)%", block)
    if mom_match:
        scores["momentum_pct"] = float(mom_match.group(1))
    # Direction info (from optimized format)
    dir_match = re.search(r"\|\s*多:(\d+)\s*空:(\d+)", block)
    if dir_match:
        scores["bullish_score"] = int(dir_match.group(1))
        scores["bearish_score"] = int(dir_match.group(2))
    dir_match_en = re.search(r"\|\s*BULL:(\d+)\s*BEAR:(\d+)", block)
    if dir_match_en:
        scores["bullish_score"] = int(dir_match_en.group(1))
        scores["bearish_score"] = int(dir_match_en.group(2))
    # Direction conflict
    if "方向冲突" in block:
        scores["dir_conflict"] = True
    elif "dir conflict" in block:
        scores["dir_conflict"] = True
    else:
        scores["dir_conflict"] = False
    return scores

# Run matching
results = []
errors = []

for key in sorted(trade_entries.keys()):
    sym, side, pnl, entry_utc, entry_str = trade_entries[key]

    cycle_num, prompt = find_best_cycle(sym, entry_utc)

    if cycle_num:
        sig = parse_structured_signal(prompt, sym)
        if sig:
            results.append((sym, side, pnl, cycle_num, sig, entry_str))
        else:
            errors.append(f"{sym} cycle={cycle_num} entry={entry_str}: parse failed")
    else:
        errors.append(f"{sym} entry={entry_str}: no matching cycle")

# Print results
print(f"\n=== Matched {len(results)}/{len(trade_entries)} ===")
print(f"{'Symbol':>10s} {'Side':>5s} {'PnL':>10s} {'Cycle':>6s} {'1H':>10s} {'15M':>10s} {'1M':>10s} {'Score':>6s} {'M%':>6s}")
print("-" * 75)
for sym, side, pnl, cyc, sig, entry_str in results:
    h1 = sig.get("1h", {}); m15 = sig.get("15m", {}); m1 = sig.get("1m", {})
    h1s = f"{h1.get('direction',0):+d}({h1.get('score',0)})"
    m15s = f"{m15.get('direction',0):+d}({m15.get('score',0)})"
    m1s = f"{m1.get('direction',0):+d}({m1.get('score',0)})"
    sc = f"{sig.get('display_score','?')}/{sig.get('max_score','?')}"
    mom = f"{sig.get('momentum_pct','?'):>+5.1f}" if 'momentum_pct' in sig else "  ?  "
    print(f"{sym:>10s} {side:>5s} {pnl:>+10.4f} {cyc:>6d} {h1s:>10s} {m15s:>10s} {m1s:>10s} {sc:>6s} {mom:>6s}")

if errors:
    print(f"\n=== Errors ({len(errors)}) ===")
    for e in errors:
        print(f"  {e}")

# === ANALYSIS ===
print("\n\n=============== OPTIMIZED STRATEGY BACKTEST ===============")
print(f"{'Rule':<55s} {'Wins':>5s} {'Loss':>5s} {'WR%':>6s} {'N':>5s} {'PnL':>9s}")
print("=" * 90)

# Old baseline (current code logic): total >= 2, enter
w1, l1, p1 = 0, 0, 0.0
for t in results:
    sym, side, pnl, cyc, sig, entry_str = t
    h1 = sig.get("1h", {}); m15 = sig.get("15m", {}); m1 = sig.get("1m", {})
    h1s = h1.get("score", 0); m15s = m15.get("score", 0); m1s = m1.get("score", 0)
    h1d = h1.get("direction", 0); m15d = m15.get("direction", 0); m1d = m1.get("direction", 0)
    total = h1s + m15s + m1s
    td = 1 if side == "LONG" else -1
    if total >= 2:
        md = 1 if (h1d + m15d + m1d) > 0 else -1
        if md == td:
            if pnl > 0: w1 += 1
            else: l1 += 1
            p1 += pnl
        else:
            l1 += 1

n1 = w1 + l1
print(f"1. Baseline (total>=2, enter, direction=+PnL)       {w1:>5d} {l1:>5d} {w1/n1*100:>5.1f}% {n1:>5d} {p1:>+9.4f}" if n1 > 0 else f"1. Baseline (total>=2, enter, direction=+PnL)       {'NA':>5s} {'NA':>5s} {'NA':>6s} {0:>5d} {0:>+9.4f}")

conn.close()
