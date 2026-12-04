"""Firmware size gate.

Usage: size_gate.py HEAD_LOG [BASE_LOG] [--approved]
Exit 0 pass, 1 over an absolute budget (or a budgeted env missing), 2 growth over the limit.
"""
import os
import re
import sys

GROWTH_LIMIT = 0.02
# env: (flash %, RAM %), from docs/firmware/size-and-performance.md. Keep both in step.
BUDGETS = {
    "esp32-standard": (58.0, 50.0),
    "esp32-standard-ws": (58.0, 50.0),
    "esp32-standard-http": (58.0, 50.0),
    "esp8266-standard": (60.0, 86.5),
    "esp8266-standard-ws": (60.0, 86.5),
    "esp8266-standard-http": (60.0, 86.5),
    "esp32-minimal": (55.0, 34.0),
    "esp8266-minimal": (52.0, 79.0),
    # Loop builds: same ceiling as the full direct build. fwbuild gates every
    # recipe against the board's -standard row.
    "esp32-loop": (58.0, 50.0),
    "esp8266-loop": (60.0, 86.5),
}

ENV_RE = re.compile(r"^Processing (\S+)")
USE_RE = re.compile(r"^(RAM|Flash):\s+\[.*\]\s+[\d.]+% \(used (\d+) bytes from (\d+) bytes\)")


def parse(text):
    out, env = {}, None
    for line in text.splitlines():
        line = line.strip()
        m = ENV_RE.match(line)
        if m:
            env = m.group(1)
            continue
        m = USE_RE.match(line)
        if m and env:
            out.setdefault(env, {})[m.group(1).lower()] = (int(m.group(2)), int(m.group(3)))
    return out


def check(head, base, approved, budgets=BUDGETS):
    rows = ["| env | kind | bytes | % | budget % | vs main | result |", "|---|---|---|---|---|---|---|"]
    code = 0
    for env in sorted(set(head) | set(budgets)):
        if env not in head:
            rows.append(f"| {env} | - | - | - | - | - | missing from build log |")
            code = 1
            continue
        for i, kind in enumerate(("flash", "ram")):
            if kind not in head[env]:
                continue
            used, total = head[env][kind]
            pct = 100.0 * used / total
            budget = budgets.get(env, (100.0, 100.0))[i]
            prev = base.get(env, {}).get(kind)
            growth = (used - prev[0]) / prev[0] if prev and prev[0] else None
            result = "ok"
            if pct > budget:
                result, code = "over budget", 1
            elif growth is not None and growth > GROWTH_LIMIT and not approved:
                result = "grew"
                code = code or 2
            delta = "new" if growth is None else f"{growth * 100:+.1f}%"
            rows.append(f"| {env} | {kind} | {used} | {pct:.1f} | {budget:.1f} | {delta} | {result} |")
    return code, "\n".join(rows)


def main(argv):
    approved = "--approved" in argv
    paths = [a for a in argv if a != "--approved"]
    if not paths:
        print(__doc__, file=sys.stderr)
        return 1
    with open(paths[0], encoding="utf-8", errors="replace") as f:
        head = parse(f.read())
    base = {}
    if len(paths) > 1 and os.path.exists(paths[1]):
        with open(paths[1], encoding="utf-8", errors="replace") as f:
            base = parse(f.read())
    code, table = check(head, base, approved)
    print(f"### Firmware size\n\n{table}\n\nGrowth limit {GROWTH_LIMIT * 100:.0f}% per env"
          f"{' (waived: size-increase-approved)' if approved else ''}.")
    return code


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
