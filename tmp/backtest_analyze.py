import sqlite3, re, json

conn = sqlite3.connect("data/data.db")
conn.text_factory = str
cur = conn.cursor()

targets = [
    (1525, "ASTERUSDT", "SHORT", -0.2482),
    (1529, "LAYERUSDT", "SHORT", -0.6956),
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
        errors.append(f"Cycle {cycle}: no prompt for {symbol}")
        continue
    signals = parse_structured_signal(row[0], symbol)
    if not signals:
        errors.append(f"Cycle {cycle}: parse failed for {symbol}")
        continue
    h1 = signals.get("1h", {}); m15 = signals.get("15m", {}); m1 = signals.get("1m", {})
    h1d, h1s = h1.get("direction", 0), h1.get("score", 0)
    m15d, m15s = m15.get("direction", 0), m15.get("score", 0)
    m1d, m1s = m1.get("direction", 0), m1.get("score", 0)

    scoring_dirs = []
    if h1s: scoring_dirs.append(h1d)
    if m15s: scoring_dirs.append(m15d)
    if m1s: scoring_dirs.append(m1d)

    all_dirs = [h1d, m15d, m1d]

    conflict_scoring = False
    if len(scoring_dirs) >= 2:
        pos = sum(1 for d in scoring_dirs if d > 0)
        neg = sum(1 for d in scoring_dirs if d < 0)
        conflict_scoring = (pos > 0 and neg > 0)

    conflict_all = False
    pos_all = sum(1 for d in all_dirs if d > 0)
    neg_all = sum(1 for d in all_dirs if d < 0)
    conflict_all = (pos_all > 0 and neg_all > 0)

    extracted.append({
        "cycle": cycle, "symbol": symbol, "trade_dir": direction, "pnl": pnl,
        "h1d": h1d, "h1s": h1s, "m15d": m15d, "m15s": m15s, "m1d": m1d, "m1s": m1s,
        "display": signals.get("display_score", 0),
        "conflict_scoring": conflict_scoring,
        "conflict_all": conflict_all,
    })

print(f"Extracted {len(extracted)}/{len(targets)} trades, errors={len(errors)}")
for e in errors:
    print(f"  ERROR: {e}")

# ===== COMPARISON =====
print("\n\n=============== COMPARISON: ENTRY RULES ===============")
print(f"{'Rule':<55s} {'Wins':>5s} {'Loss':>5s} {'WR%':>6s} {'N':>5s} {'PnL':>9s}")
print("="*90)

# Rule 1: Current baseline
r1w, r1l, r1p = 0, 0, 0.0
for t in extracted:
    total = t["h1s"] + t["m15s"] + t["m1s"]
    if total >= 2:
        md = 1 if (t["h1d"] + t["m15d"] + t["m1d"]) > 0 else -1
        td = 1 if t["trade_dir"] == "LONG" else -1
        if md == td:
            if t["pnl"] > 0: r1w += 1
            else: r1l += 1
            r1p += t["pnl"]
        else:
            r1l += 1
tr1 = r1w + r1l
print(f"1. Current baseline (total>=2, no dir check)       {r1w:>5d} {r1l:>5d} {r1w/tr1*100:>5.1f}% {tr1:>5d} {r1p:>+9.4f}")

# Rule 2: Fix scoring bug + require SCORING unanimity
r2w, r2l, r2p = 0, 0, 0.0
for t in extracted:
    if t["conflict_scoring"]: continue
    total = t["h1s"] + t["m15s"] + t["m1s"]
    if total >= 2:
        sd = []
        if t["h1s"]: sd.append(t["h1d"])
        if t["m15s"]: sd.append(t["m15d"])
        if t["m1s"]: sd.append(t["m1d"])
        md = 1 if sum(sd) > 0 else -1
        td = 1 if t["trade_dir"] == "LONG" else -1
        if md == td:
            if t["pnl"] > 0: r2w += 1
            else: r2l += 1
            r2p += t["pnl"]
        else:
            r2l += 1
tr2 = r2w + r2l
print(f"2. Fix scoring bug + scoring unanimity             {r2w:>5d} {r2l:>5d} {r2w/tr2*100:>5.1f}% {tr2:>5d} {r2p:>+9.4f}")

# Rule 3: ALL timeframes (including bias) unanimity
r3w, r3l, r3p = 0, 0, 0.0
for t in extracted:
    if t["conflict_all"]: continue
    total = t["h1s"] + t["m15s"] + t["m1s"]
    if total >= 2:
        all_d = [t["h1d"], t["m15d"], t["m1d"]]
        md = 1 if sum(all_d) > 0 else -1
        td = 1 if t["trade_dir"] == "LONG" else -1
        if md == td:
            if t["pnl"] > 0: r3w += 1
            else: r3l += 1
            r3p += t["pnl"]
        else:
            r3l += 1
tr3 = r3w + r3l
print(f"3. All-timeframe unanimity (inc. bias signals)      {r3w:>5d} {r3l:>5d} {r3w/tr3*100:>5.1f}% {tr3:>5d} {r3p:>+9.4f}")

# Rule 4: 1H must score
r4w, r4l, r4p = 0, 0, 0.0
for t in extracted:
    if t["h1s"] == 0: continue
    sd = [t["h1d"]]
    if t["m15s"]: sd.append(t["m15d"])
    if t["m1s"]: sd.append(t["m1d"])
    pos = sum(1 for d in sd if d > 0)
    neg = sum(1 for d in sd if d < 0)
    if pos > 0 and neg > 0 and pos >= 2 and neg >= 2:
        continue  # too conflicted
    total = t["h1s"] + t["m15s"] + t["m1s"]
    if total >= 2:
        md = 1 if sum(sd) > 0 else -1
        td = 1 if t["trade_dir"] == "LONG" else -1
        if md == td:
            if t["pnl"] > 0: r4w += 1
            else: r4l += 1
            r4p += t["pnl"]
        else:
            r4l += 1
tr4 = r4w + r4l
print(f"4. 1H must score + conflict filter                 {r4w:>5d} {r4l:>5d} {r4w/tr4*100:>5.1f}% {tr4:>5d} {r4p:>+9.4f}")

# Rule 5: Display fix only (split bull/bear score, still enter if 2/3 majority)
r5w, r5l, r5p = 0, 0, 0.0
for t in extracted:
    total = t["h1s"] + t["m15s"] + t["m1s"]
    if total >= 2:
        sd = []
        if t["h1s"]: sd.append(t["h1d"])
        if t["m15s"]: sd.append(t["m15d"])
        if t["m1s"]: sd.append(t["m1d"])
        pos = sum(1 for d in sd if d > 0)
        neg = sum(1 for d in sd if d < 0)
        md = 1 if sum(sd) > 0 else -1
        td = 1 if t["trade_dir"] == "LONG" else -1
        if md == td:
            size_factor = 0.5 if t["conflict_scoring"] else 1.0
            epnl = t["pnl"] * size_factor
            if epnl > 0: r5w += 1
            else: r5l += 1
            r5p += epnl
        else:
            r5l += 1
tr5 = r5w + r5l
print(f"5. Fix display, enter 2/3 majority, halve on conflict {r5w:>5d} {r5l:>5d} {r5w/tr5*100:>5.1f}% {tr5:>5d} {r5p:>+9.4f}")

print()
# Filtered trades detail
for rule_name, conflict_check in [("2) Scoring unanimity", "conflict_scoring"),
                                    ("3) All unanimity", "conflict_all")]:
    filtered = [t for t in extracted if t[conflict_check]]
    total_loss = sum(t["pnl"] for t in filtered if t["pnl"] < 0)
    total_win = sum(t["pnl"] for t in filtered if t["pnl"] > 0)
    print(f"\nFiltered by {rule_name}:")
    for t in filtered:
        print(f"  {t['cycle']} {t['symbol']:10s} {t['trade_dir']:5s} PnL={t['pnl']:>+8.4f}")
    print(f"  Avoided losses: {total_loss:.4f}, Avoided win reduction: {total_win:.4f}")

# Show which trades have 1h=0 score (LINK case)
print("\n\nTrades where 1H has NO strong score (bias only):")
for t in extracted:
    if t["h1s"] == 0:
        print(f"  {t['cycle']} {t['symbol']:10s} {t['trade_dir']:5s} PnL={t['pnl']:>+8.4f}  1H={t['h1d']:+d}({t['h1s']})")

conn.close()
