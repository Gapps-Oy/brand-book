"""Round-robin wall time: every variant once per round, so load changes hit all alike."""
import statistics, subprocess, sys, time
files = open(sys.argv[1]).read().split(); cwd = sys.argv[2]; rounds = int(sys.argv[3])
variants = [l.split("=", 1) for l in open(sys.argv[4]).read().splitlines() if l.strip()]
times = {v: [] for v, _ in variants}
for label, cmd in variants:
    subprocess.run(cmd.split() + ["--json"] + files, cwd=cwd, capture_output=True)
for _ in range(rounds):
    for label, cmd in variants:
        a = time.perf_counter(); subprocess.run(cmd.split() + ["--json"] + files, cwd=cwd, capture_output=True); times[label].append(time.perf_counter() - a)
for label, ts in sorted(times.items(), key=lambda kv: statistics.median(kv[1])):
    print(f"{label:15} mediaani {statistics.median(ts)*1000:7.1f} ms  min {min(ts)*1000:7.1f} ms")
