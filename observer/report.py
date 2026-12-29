"""Summarize the observer's private export without inferring who generated input."""
import argparse
import json
from collections import Counter, defaultdict
from itertools import groupby


def counts(values):
    return " ".join(f"{key}={n}" for key, n in sorted(Counter(values).items())) or "-"


def summarize(rows):
    for run, events in groupby(rows, key=lambda e: e["run"]):
        events = list(events)
        print(f"\n{run}   {events[0]['ms']}–{events[-1]['ms']} ms")
        if events[0]["event"] != "start":
            print("缺少开头，可能发生了文件轮转")
        if events[-1]["event"] != "stop":
            print("无 stop，仅统计已写入的事件")
        groups = defaultdict(list)
        environment = None
        for row in events:
            event = row["event"]
            if event == "gesture":
                groups[(row["mark"], row.get("page", "lab"))].append(row)
                continue
            if event == "click":
                continue
            fields = {k: v for k, v in row.items() if k not in ("run", "ms", "event")}
            if event == "accessibility":
                state = {k: v for k, v in fields.items() if k != "reason"}
                if state == environment and fields.get("reason") == "mark":
                    continue
                environment = state
            print(f"  {row['ms']:>6} {event}", " ".join(f"{k}={v}" for k, v in fields.items()))
        print("  点击路径", counts(e["via"] for e in events if e["event"] == "click"))
        for (mark, page), gestures in groups.items():
            print(f"  组 {mark}  {page}  n={len(gestures)}", counts(g["kind"] for g in gestures),
                  counts(g["device"] for g in gestures),
                  "↓", counts(g["down"] for g in gestures), "↑", counts(g["up"] for g in gestures),
                  "接触轴", counts(g["axes"] for g in gestures),
                  "同点最长", max(g["samePointTaps"] for g in gestures))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("files", nargs="+", type=argparse.FileType("r", encoding="utf-8"))
    args = parser.parse_args()
    summarize(json.loads(line) for file in args.files for line in file if line.strip())
