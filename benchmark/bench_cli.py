"""Wall time of each checker CLI on the same files, from process start to exit."""
import statistics, subprocess, sys, time
files = open(sys.argv[1]).read().split()
cwd = sys.argv[2]
runs = int(sys.argv[3])
for label, cmd in [a.split("=", 1) for a in sys.argv[4:]]:
    argv = cmd.split() + ["--json"] + files
    subprocess.run(argv, cwd=cwd, capture_output=True)  # warm-up
    ts = []
    for _ in range(runs):
        a = time.perf_counter(); subprocess.run(argv, cwd=cwd, capture_output=True); ts.append(time.perf_counter() - a)
    print(f"{label:7} mediaani {statistics.median(ts)*1000:8.1f} ms  min {min(ts)*1000:8.1f} ms  max {max(ts)*1000:8.1f} ms  ajoja {runs}")
