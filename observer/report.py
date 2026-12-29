"""Summarize the observer's private export without inferring who generated input."""
import argparse
import json
from collections import Counter, defaultdict
from itertools import groupby


def counts(values):
    return " ".join(f"{key}={n}" for key, n in sorted(Counter(values).items())) or "-"


def anomaly_counts(gestures):
    c = Counter()
    for g in gestures:
        raw = g.get("anomalies", "")
        if not raw:
            continue
        for tag in str(raw).split(","):
            if tag:
                c[tag.split(":")[0]] += 1
    return " ".join(f"{k}={n}" for k, n in sorted(c.items())) or "-"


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
            imu_vals = [g["imuState"] for g in gestures if "imuState" in g]
            imu_str = f" IMU {counts(imu_vals)}" if imu_vals else ""
            curves = [g["pressureCurve"] for g in gestures if "pressureCurve" in g]
            curve_str = f" 压力曲线 {counts(curves)}" if curves else ""
            subpx = [g["subpixelRatio"] for g in gestures if "subpixelRatio" in g]
            subpx_str = (
                f" 亚像素均值={sum(subpx)/len(subpx):.2f}" if subpx else ""
            )
            anom = anomaly_counts(gestures)
            anom_str = f" 标记[{anom}]" if anom != "-" else ""
            print(f"  组 {mark}  {page}  n={len(gestures)}", counts(g["kind"] for g in gestures),
                  counts(g["device"] for g in gestures),
                  "↓", counts(g["down"] for g in gestures), "↑", counts(g["up"] for g in gestures),
                  "接触轴", counts(g["axes"] for g in gestures),
                  "同点最长", max(g["samePointTaps"] for g in gestures),
                  f"{imu_str}{curve_str}{subpx_str}{anom_str}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("files", nargs="+", type=argparse.FileType("r", encoding="utf-8"))
    args = parser.parse_args()
    summarize(json.loads(line) for file in args.files for line in file if line.strip())
