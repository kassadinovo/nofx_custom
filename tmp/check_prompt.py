import sqlite3, re

conn = sqlite3.connect("data/data.db")
conn.text_factory = str
cur = conn.cursor()

# Check a few failed cycles
cycles = [1578, 1538, 1560, 1596]
for cyc in cycles:
    cur.execute("SELECT cycle_number, input_prompt FROM decision_records WHERE cycle_number = ?", (cyc,))
    row = cur.fetchone()
    if not row:
        print(f"Cycle {cyc}: no record")
        continue
    prompt = row[1]
    # Check if it has structured signal
    has_structured = "结构化信号摘要" in prompt or "Structured Signal Summary" in prompt
    # Find the symbol sections
    symbols_found = re.findall(r'=== (\w+USDT)', prompt)
    # Check a specific symbol
    print(f"Cycle {cyc}: has_structured={has_structured}, symbols={symbols_found[:5]}")
    if has_structured:
        # Check if input_prompt is in Chinese
        is_zh = "结构化信号摘要" in prompt
        print(f"  Language: {'ZH' if is_zh else 'EN'}")

        # Try parsing with the alternative format
        if is_zh:
            marker = "=== ENAUSDT 结构化信号摘要 ==="
        else:
            marker = "=== ENAUSDT Structured Signal Summary ==="

        idx = prompt.find(marker)
        if idx >= 0:
            snippet = prompt[idx:idx+300]
            print(f"  Found section: {repr(snippet[:200])}")
        else:
            print(f"  Section not found, looking for ENAUSDT...")
            idx2 = prompt.find("ENAUSDT")
            if idx2 >= 0:
                print(f"  At index {idx2}: {repr(prompt[idx2:idx2+200])}")
    print()

conn.close()
