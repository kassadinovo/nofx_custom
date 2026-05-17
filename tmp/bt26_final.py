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

trade_entries = {}
for sym, side, pnl, entry_str in trades:
    entry_utc = (datetime.strptime(entry_str, "%Y-%m-%d %H:%M:%S") - cst).replace(tzinfo=utc)
    key = (sym, entry_str)
    trade_entries[key] = (sym, side, pnl, entry_utc, entry_str)

def parse_ts(ts_str):
    m = re.match(r'(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})', ts_str)
    return datetime.strptime(m.group(1), "%Y-%m-%d %H:%M:%S").replace(tzinfo=utc)

cur.execute("""
    SELECT cycle_number, timestamp, input_prompt
    FROM decision_records
    WHERE cycle_number >= 1500 AND input_prompt IS NOT NULL AND input_prompt != ''
    ORDER BY cycle_number
""")
all_rows = cur.fetchall()

cycle_prompts = {}
cycle_symbols = {}
for cyc, ts_str, prompt in all_rows:
    rec_dt = parse_ts(ts_str)
    cycle_prompts[cyc] = (rec_dt, prompt)
    found_syms = re.findall(r'=== (\w+USDT) (?:结构化信号摘要|Structured Signal Summary) ===', prompt)
    cycle_symbols[cyc] = found_syms

def find_best_cycle(symbol, entry_utc):
    candidates = []
    for cyc, syms in cycle_symbols.items():
        if symbol in syms:
            rec_dt, prompt = cycle_prompts[cyc]
            diff = (entry_utc - rec_dt).total_seconds()
            if 0 <= diff <= 1200:
                candidates.append((diff, cyc, prompt))
    if not candidates:
        return None, None
    candidates.sort()
    return candidates[0][1], candidates[0][2]

def parse_label(label_str):
    """Extract direction from label string"""
    label = label_str.strip()
    if label in ("多头", "BULLISH"):
        return 1, label
    elif label in ("空头", "BEARISH"):
        return -1, label
    elif "偏多" in label or "bias up" in label:
        return 1, label
    elif "偏空" in label or "bias down" in label:
        return -1, label
    return 0, label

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
    lines = block.split('\n')

    for tf in ["1h", "15m", "1m"]:
        direction = 0
        has_score = 0
        label = ""
        for line in lines:
            line_s = line.strip()
            if line_s.startswith(tf + ':'):
                # Parse: tf: ... → LABEL [SCORING]
                if '→' in line_s:
                    after_arrow = line_s.split('→', 1)[1].strip()
                    # Check scoring
                    if after_arrow.endswith('+1分') or after_arrow.endswith('+1pt'):
                        has_score = 1
                        raw_label = after_arrow[:-4].strip()
                    elif after_arrow.endswith('(偏方向不计分)') or after_arrow.endswith('(no pt)'):
                        raw_label = after_arrow[:-8].strip() if after_arrow.endswith('(偏方向不计分)') else after_arrow[:-7].strip()
                    else:
                        raw_label = after_arrow
                    direction, label = parse_label(raw_label)
                break
        scores[tf] = {"direction": direction, "score": has_score, "label": label}

    # Score summary
    total_match = re.search(r"(?:【总分|【Score):\s*(\d+)/(\d+)", block)
    if total_match:
        scores["display_score"] = int(total_match.group(1))
        scores["max_score"] = int(total_match.group(2))

    # Momentum from 1H EMA20
    mom_match = re.search(r"([+-]\d+\.\d+)%", block)
    if mom_match:
        scores["momentum_pct"] = float(mom_match.group(1))

    return scores

# Match trades
extracted = []
errors = []
for key in sorted(trade_entries.keys()):
    sym, side, pnl, entry_utc, entry_str = trade_entries[key]
    cycle_num, prompt = find_best_cycle(sym, entry_utc)
    if cycle_num:
        sig = parse_structured_signal(prompt, sym)
        if sig:
            h1 = sig.get("1h", {}); m15 = sig.get("15m", {}); m1 = sig.get("1m", {})
            h1d, h1s = h1.get("direction", 0), h1.get("score", 0)
            m15d, m15s = m15.get("direction", 0), m15.get("score", 0)
            m1d, m1s = m1.get("direction", 0), m1.get("score", 0)
            mom = sig.get("momentum_pct", 999)

            scoring_dirs = []
            if h1s: scoring_dirs.append(h1d)
            if m15s: scoring_dirs.append(m15d)
            if m1s: scoring_dirs.append(m1d)
            dir_conflict = False
            if len(scoring_dirs) >= 2:
                pos = sum(1 for d in scoring_dirs if d > 0)
                neg = sum(1 for d in scoring_dirs if d < 0)
                dir_conflict = (pos > 0 and neg > 0)

            all_dirs = [h1d, m15d, m1d]
            all_conflict = False
            pos_all = sum(1 for d in all_dirs if d > 0)
            neg_all = sum(1 for d in all_dirs if d < 0)
            all_conflict = (pos_all > 0 and neg_all > 0)

            extracted.append({
                "cycle": cycle_num, "symbol": sym, "trade_dir": side, "pnl": pnl,
                "h1d": h1d, "h1s": h1s, "m15d": m15d, "m15s": m15s,
                "m1d": m1d, "m1s": m1s,
                "display": sig.get("display_score", 0),
                "momentum_pct": mom,
                "dir_conflict": dir_conflict,
                "all_conflict": all_conflict,
            })

            td = 1 if side == "LONG" else -1
            print(f"{sym:>10s} {side:>5s} PnL={pnl:>+8.4f} cyc={cycle_num} | "
                  f"1H={h1d:+d}({h1s}) 15M={m15d:+d}({m15s}) 1M={m1d:+d}({m1s}) "
                  f"score={sig.get('display_score','?')}/3 "
                  f"mom={mom:>+5.1f}% conflict={dir_conflict}")
        else:
            errors.append(f"{sym} cyc={cycle_num}: parse failed")
    else:
        errors.append(f"{sym} entry={entry_str}: no cycle")

print(f"\nMatched: {len(extracted)}/{len(trade_entries)} Errors: {len(errors)}")

# ============ COMPARISON ============
print("\n\n" + "=" * 95)
print("=========== BACKTEST: OLD vs OPTIMIZED STRATEGY ===========")
print("=" * 95)

def run_backtest(extracted, name, condition_fn):
    """Run a backtest rule.
    condition_fn(t) returns one of:
      - None: trade is filtered out (not entered)
      - True: entered, trade direction matches AI signal → count as win/loss based on PnL
      - False: entered, trade direction OPPOSITE AI signal → count as loss
      - or a tuple (side, bool): side=1 for LONG, -1 for SHORT; bool=matched direction
    """
    wins, losses, total_pnl = 0, 0, 0.0
    entered = []
    for t in extracted:
        result = condition_fn(t)
        if result is None:
            continue
        if isinstance(result, bool):
            side_correct = result
        elif isinstance(result, tuple):
            side_correct = result[1]
        else:
            side_correct = result

        td = 1 if t["trade_dir"] == "LONG" else -1
        if not side_correct:
            losses += 1
            total_pnl += t["pnl"]
            entered.append((t, "WRONG_SIDE"))
        elif td == 1:  # AI LONG
            if t["pnl"] > 0:
                wins += 1
            else:
                losses += 1
            total_pnl += t["pnl"]
            entered.append((t, "WIN" if t["pnl"] > 0 else "LOSS"))
        else:  # AI SHORT
            if t["pnl"] > 0:
                wins += 1
            else:
                losses += 1
            total_pnl += t["pnl"]
            entered.append((t, "WIN" if t["pnl"] > 0 else "LOSS"))

    n = wins + losses
    wr = wins / n * 100 if n > 0 else 0
    print(f"{name:<50s}  W={wins:>2d} L={losses:>2d}  WR={wr:>5.1f}%  N={n:>2d}  PnL={total_pnl:>+8.4f}")
    return entered

# Rule helpers
def get_ai_signal_dir(t):
    """Return the direction the AI signal indicates (based on scored timeframes)"""
    dirs = []
    if t["h1s"]: dirs.append(t["h1d"])
    if t["m15s"]: dirs.append(t["m15d"])
    if t["m1s"]: dirs.append(t["m1d"])
    sd = sum(dirs)
    if sd > 0: return 1
    elif sd < 0: return -1
    return 0

# ========= ACTUAL RESULTS (baseline truth) =========
w_actual = sum(1 for t in extracted if t["pnl"] > 0)
l_actual = sum(1 for t in extracted if t["pnl"] < 0)
p_actual = sum(t["pnl"] for t in extracted)
print(f"\n--- ACTUAL RESULTS (what really happened, 13 trades) ---")
print(f"  Wins={w_actual} Losses={l_actual} WR={w_actual/(w_actual+l_actual)*100:.1f}%  PnL={p_actual:+.4f}")

# ========= RULE 1: OLD CODE (BUGGY SCORING) =========
print(f"\n--- OLD CODE (current buggy scoring) ---")
def rule_1_baseline(t):
    total = t["h1s"] + t["m15s"] + t["m1s"]
    if total < 2:
        return None
    # The bug: totalScore >= 2 enters, no direction check
    # AI could enter opposite direction
    ai_dir = get_ai_signal_dir(t)
    if ai_dir == 0:
        return None
    td = 1 if t["trade_dir"] == "LONG" else -1
    return ai_dir == td  # True if AI side matches actual trade
run_backtest(extracted, "1. OLD: enter if score>=2 (no dir check)", rule_1_baseline)

# ========= RULE 2: P0 ONLY =========
print(f"\n--- OPTIMIZED RULES ---")
def rule_2_p0(t):
    total = t["h1s"] + t["m15s"] + t["m1s"]
    if total < 2:
        return None
    if t["dir_conflict"]:
        return None  # FILTER: scored timeframes disagree
    ai_dir = get_ai_signal_dir(t)
    if ai_dir == 0:
        return None
    td = 1 if t["trade_dir"] == "LONG" else -1
    return ai_dir == td
run_backtest(extracted, "2. P0: fix direction split + scoring unanimity", rule_2_p0)

# ========= RULE 3: P0 + P3 (momentum ±2%) =========
def rule_3_p0p3(t):
    if abs(t["momentum_pct"]) > 2.0:
        return None  # FILTER by P3
    return rule_2_p0(t)
run_backtest(extracted, "3. P0+P3: + momentum ±2%", rule_3_p0p3)

# ========= RULE 4: P0 + 1H must score =========
def rule_4_1h_score(t):
    if t["h1s"] == 0:
        return None  # 1H didn't score
    return rule_2_p0(t)
run_backtest(extracted, "4. P0+1H-score: require 1H to have strong trend", rule_4_1h_score)

# ========= RULE 5: P0 + all-timeframe unanimity (including bias) =========
def rule_5_all_unanimity(t):
    if t["all_conflict"]:
        return None
    return rule_1_baseline(t)  # uses old entry but with all-dir filter
run_backtest(extracted, "5. All-dir unanimity (inc. bias signals)", rule_5_all_unanimity)

# ========= RULE 6: ALL optimizations combined =========
def rule_6_all(t):
    if t["h1s"] == 0:
        return None
    if abs(t["momentum_pct"]) > 2.0:
        return None
    return rule_2_p0(t)
run_backtest(extracted, "6. ALL: P0 + P3 + 1H-score", rule_6_all)

# ========= DETAILED FILTER ANALYSIS =========
print("\n" + "=" * 95)
print("DETAILED FILTER ANALYSIS")
print("=" * 95)

print("\n--- Filtered by direction conflict (scored timeframes disagree) ---")
conf_trades = [t for t in extracted if t["dir_conflict"]]
if conf_trades:
    for t in conf_trades:
        print(f"  {t['symbol']:10s} {t['trade_dir']:5s} PnL={t['pnl']:>+8.4f}")
    avoided_loss = sum(t['pnl'] for t in conf_trades if t['pnl'] < 0)
    missed_win = sum(t['pnl'] for t in conf_trades if t['pnl'] > 0)
    print(f"  Avoided losses: {avoided_loss:.4f}  Missed wins: {missed_win:.4f}")
else:
    print("  (none in this dataset)")

print("\n--- Filtered by momentum ±2% ---")
mom_trades = [t for t in extracted if abs(t["momentum_pct"]) > 2.0]
if mom_trades:
    for t in mom_trades:
        print(f"  {t['symbol']:10s} {t['trade_dir']:5s} PnL={t['pnl']:>+8.4f}  mom={t['momentum_pct']:>+.1f}%")
    avoided_loss = sum(t['pnl'] for t in mom_trades if t['pnl'] < 0)
    missed_win = sum(t['pnl'] for t in mom_trades if t['pnl'] > 0)
    print(f"  Avoided losses: {avoided_loss:.4f}  Missed wins: {missed_win:.4f}")
    net = abs(avoided_loss) - missed_win
    print(f"  Net PnL impact: {net:+.4f} (negative = worse, positive = better)")
else:
    print("  (none beyond ±2%)")

print("\n--- Trades where 1H has no strong score ---")
h1ns = [t for t in extracted if t["h1s"] == 0]
for t in h1ns:
    print(f"  {t['symbol']:10s} {t['trade_dir']:5s} PnL={t['pnl']:>+8.4f}  1H={t['h1d']:+d}({t['h1s']})")

# Raw data table
print("\n" + "=" * 95)
print("RAW SIGNAL DATA")
print("=" * 95)
print(f"{'Symbol':>10s} {'Side':>5s} {'PnL':>8s} {'1H':>8s} {'15M':>8s} {'1M':>8s} {'M%':>6s} {'Conf':>5s} {'AllC':>5s}")
print("-" * 65)
for t in extracted:
    h1 = f"{t['h1d']:+d}({t['h1s']})"
    m15 = f"{t['m15d']:+d}({t['m15s']})"
    m1 = f"{t['m1d']:+d}({t['m1s']})"
    mom = f"{t['momentum_pct']:>+.1f}" if abs(t['momentum_pct']) < 999 else "N/A"
    c = "CONF" if t['dir_conflict'] else "ok"
    ac = "CONF" if t['all_conflict'] else "ok"
    print(f"{t['symbol']:>10s} {t['trade_dir']:>5s} {t['pnl']:>+8.4f} {h1:>8s} {m15:>8s} {m1:>8s} {mom:>6s} {c:>5s} {ac:>5s}")

conn.close()
