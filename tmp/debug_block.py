import sqlite3, re

conn = sqlite3.connect("data/data.db")
conn.text_factory = str
cur = conn.cursor()

# Get a few samples
for cyc in [1591, 1541, 1506]:
    cur.execute("SELECT input_prompt FROM decision_records WHERE cycle_number = ?", (cyc,))
    prompt = cur.fetchone()[0]

    # Find the structured signal block for a specific symbol
    for sym in ["HYPEUSDT", "ONDOUSDT", "CHIPUSDT"]:
        if f"=== {sym} 结构化信号摘要 ===" in prompt:
            idx = prompt.find(f"=== {sym} 结构化信号摘要 ===")
            block = prompt[idx:idx+1500]
            print(f"=== Cycle {cyc} {sym} (first 800 chars) ===")
            print(repr(block[:800]))
            print("\n" + "="*80 + "\n")
            break

conn.close()
