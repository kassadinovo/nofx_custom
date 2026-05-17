import sqlite3, re, json, sys

conn = sqlite3.connect("data/data.db")
conn.text_factory = str
cur = conn.cursor()

targets = [
    (1530, "LDOUSDT", "SHORT", -0.5216),
    (1532, "ENAUSDT", "LONG", -0.16422),
    (1539, "CHIPUSDT", "SHORT", 0.2051),
    (1542, "ONDOUSDT", "LONG", -0.93438),
    (1549, "TONUSDT", "LONG", -0.52272),
    (1552, "WLDUSDT", "LONG", -1.5848),
    (1560, "LDOUSDT", "SHORT", -0.1924),
    (1561, "LAYERUSDT", "SHORT", 0.332409),
    (1566, "PAXGUSDT", "LONG", 0.08552),
    (1575, "LINKUSDT", "SHORT", -0.23868),
    (1579, "ENAUSDT", "SHORT", 0.35934),
    (1581, "DOGEUSDT", "LONG", 0.0393),
    (1582, "AVAXUSDT", "LONG", -0.03),
    (1586, "NEARUSDT", "SHORT", -0.021),
    (1593, "HYPEUSDT", "SHORT", 1.30752),
    (1597, "SUIUSDT", "LONG", -0.41216),
    (1599, "XRPUSDT", "LONG", -0.03144),
]

def parse_structured_signal(prompt_text, symbol):
    pattern = rf'=== {re.escape(symbol)}.*?结构化信号摘要 ===(.+?)(?=====|$)'
    match = re.search(pattern, prompt_text, re.DOTALL)
    if not match:
        return None
    block = match.group(1)
    scores = {}
    for tf in ["1h", "15m", "1m"]:
        tf_pattern = rf'{tf}:.*?→\s*(\S+).*?((?:\+1分|\(偏方向不计分\)|no pt|\(no pt\)))'
        m = re.search(tf_pattern, block)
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
            has_score = 1 if ("+1分" in scoring or "+1pt" in scoring or scoring == "") else 0
            if scoring in ("no pt", "(no pt)"):
                has_score = 0
            scores[tf] = {"direction": direction, "score": has_score, "label": label}
    total_match = re.search(r"【总分:\s*(\d+)/(\d+)】", block)
    if total_match:
        scores["display_score"] = int(total_match.group(1))
        scores["max_score"] = int(total_match.group(2))
    return scores

extracted = []
errors = []

for cycle, symbol, direction, pnl in targets:
    cur.execute("SELECT input_prompt FROM decision_records WHERE cycle_number = ?", (cycle,))
    row = cur.fetchone()
    if not row or not row[0]:
        errors.append(f"Cycle {cycle}: no prompt")
        continue
    prompt = row[0]
    signals = parse_structured_signal(prompt, symbol)
    if not signals:
        errors.append(f"Cycle {cycle}: could not parse signal for {symbol}")
        continue
    h1 = signals.get("1h", {})
    m15 = signals.get("15m", {})
    m1 = signals.get("1m", {})
    h1_dir, h1_score = h1.get("direction", 0), h1.get("score", 0)
    m15_dir, m15_score = m15.get("direction", 0), m15.get("score", 0)
    m1_dir, m1_score = m1.get("direction", 0), m1.get("score", 0)
    scoring_dirs = []
    if h1_score: scoring_dirs.append(h1_dir)
    if m15_score: scoring_dirs.append(m15_dir)
    if m1_score: scoring_dirs.append(m1_dir)
    dir_conflict = False
    if len(scoring_dirs) >= 2:
        pos = sum(1 for d in scoring_dirs if d > 0)
        neg = sum(1 for d in scoring_dirs if d < 0)
        dir_conflict = (pos > 0 and neg > 0)
    extracted.append({
        "cycle": cycle, "symbol": symbol, "trade_dir": direction, "pnl": pnl,
        "h1_dir": h1_dir, "h1_score": h1_score,
        "m15_dir": m15_dir, "m15_score": m15_score,
        "m1_dir": m1_dir, "m1_score": m1_score,
        "display_score": signals.get("display_score", 0),
        "max_score": signals.get("max_score", 3),
        "dir_conflict": dir_conflict
    })
    print(f"Cycle {cycle:4d} {symbol:10s} PnL={pnl:>+8.4f} | "
          f"1H={h1_dir:+d}({h1_score}) 15M={m15_dir:+d}({m15_score}) 1M={m1_dir:+d}({m1_score}) "
          f"display={signals.get('display_score','?')}/{signals.get('max_score','?')} "
          f"conflict={dir_conflict}")

print(f"\n=== Errors: {len(errors)} ===")
for e in errors:
    print(f"  {e}")

# ===== WEIGHT BACKTESTING =====
print("\n\n==================== WEIGHT BACKTESTING =====================")

results = {}
weight_configs = {}
# Equal weights variants
for w1 in range(30, 71, 5):
    for w15 in range(15, 46, 5):
        w1m = 100 - w1 - w15
        if w1m < 5 or w1m > 50:
            continue
        key = f"w:w1h={w1}%_w15m={w15}%_w1m={w1m}%"
        weight_configs[key] = ("weighted", w1/100.0, w15/100.0, w1m/100.0)

# 1H-gate variants
for w15 in range(20, 51, 10):
    w1m = 100 - w15
    if w1m < 10 or w1m > 60:
        continue
    key = f"gate:1H-first_w15m={w15}%_w1m={w1m}%"
    weight_configs[key] = ("gate", w15, w15/100.0, w1m/100.0)

# Baseline variants
weight_configs["baseline:equal_weights"] = ("baseline_eq", 0, 0, 0)
weight_configs["baseline:equal_+_dircheck"] = ("baseline_dir", 0, 0, 0)

for config_name, cfg in weight_configs.items():
    method = cfg[0]
    entered_wins = 0
    entered_losses = 0
    avoided_losses = 0
    missed_wins = 0
    entered_pnl = 0.0

    for t in extracted:
        h1s = t["h1_score"]; m15s = t["m15_score"]; m1s = t["m1_score"]
        h1d = t["h1_dir"]; m15d = t["m15_dir"]; m1d = t["m1_dir"]
        pnl = t["pnl"]
        trade_dir = 1 if t["trade_dir"] == "LONG" else -1

        enter = False
        trade_side = 0

        if method == "baseline_eq":
            total = h1s + m15s + m1s
            if total >= 2:
                enter = True
                major_dir = 1 if (h1d + m15d + m1d) > 0 else -1
                trade_side = major_dir

        elif method == "baseline_dir":
            dirs_scores = []
            if h1s: dirs_scores.append(h1d)
            if m15s: dirs_scores.append(m15d)
            if m1s: dirs_scores.append(m1d)
            if len(dirs_scores) >= 2:
                pos = sum(1 for d in dirs_scores if d > 0)
                neg = sum(1 for d in dirs_scores if d < 0)
                if pos > neg and pos >= 2:
                    enter = True; trade_side = 1
                elif neg > pos and neg >= 2:
                    enter = True; trade_side = -1

        elif method == "weighted":
            w1, w15_val, w1m = cfg[1], cfg[2], cfg[3]
            weighted_score = h1s*w1 + m15s*w15_val + m1s*w1m
            weighted_dir = h1d*w1 + m15d*w15_val + m1d*w1m
            if weighted_score >= 0.5 and abs(weighted_dir) >= 0.15:
                enter = True
                trade_side = 1 if weighted_dir > 0 else -1

        elif method == "gate":
            w15_pct, w15_dec, w1m = cfg[1], cfg[2], cfg[3]
            if h1s == 0:
                enter = False
            else:
                weighted_score = h1s*0.5 + m15s*w15_dec + m1s*w1m
                weighted_dir = h1d*0.5 + m15d*w15_dec + m1d*w1m
                if abs(weighted_dir) >= 0.25 and weighted_score >= 0.5:
                    enter = True
                    trade_side = 1 if weighted_dir > 0 else -1

        if enter:
            if trade_side == trade_dir:
                if pnl > 0:
                    entered_wins += 1
                else:
                    entered_losses += 1
                entered_pnl += pnl
            else:
                entered_losses += 1
        else:
            if pnl > 0:
                missed_wins += 1
            else:
                avoided_losses += 1

    total_entered = entered_wins + entered_losses
    win_rate = entered_wins / total_entered * 100 if total_entered > 0 else 0
    results[config_name] = {
        "wins": entered_wins, "losses": entered_losses,
        "win_rate": win_rate, "total_entered": total_entered,
        "entered_pnl": entered_pnl,
        "avoided_losses": avoided_losses, "missed_wins": missed_wins
    }

sorted_results = sorted(results.items(), key=lambda x: -x[1]["win_rate"])

print(f"\n{'Config':<48s} {'Wins':>5s} {'Loss':>5s} {'WR%':>6s} {'N':>5s} {'PnL':>9s} {'AvoidL':>6s} {'MissW':>5s}")
print("="*95)
for name, r in sorted_results:
    mark = ""
    if name.startswith("baseline:"):
        mark = ">> "
    print(f"{mark}{name:<46s} {r['wins']:>5d} {r['losses']:>5d} {r['win_rate']:>5.1f}% {r['total_entered']:>5d} {r['entered_pnl']:>+8.4f} {r['avoided_losses']:>6d} {r['missed_wins']:>5d}")

print("\n\n=== RAW SIGNAL DATA ===")
print(f"{'Cycle':>5s} {'Symbol':>10s} {'Side':>5s} {'PnL':>10s} {'1H':>6s} {'15M':>6s} {'1M':>6s} {'Conflict':>8s}")
print("-"*60)
for t in extracted:
    h1 = f"{t['h1_dir']:+d}({t['h1_score']})"
    m15 = f"{t['m15_dir']:+d}({t['m15_score']})"
    m1 = f"{t['m1_dir']:+d}({t['m1_score']})"
    print(f"{t['cycle']:>5d} {t['symbol']:>10s} {t['trade_dir']:>5s} {t['pnl']:>+8.4f}  {h1:>6s} {m15:>6s} {m1:>6s} {str(t['dir_conflict']):>8s}")

conn.close()
