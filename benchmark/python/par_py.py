"""Python checker with files spread over processes, for timing only."""
import json, os, sys
from concurrent.futures import ProcessPoolExecutor
import multiprocessing
sys.path.insert(0, sys.argv[1]); import check_text as c
RULES = c.load_rules()
def work(path):
    rules = RULES
    return c.check(path, open(path, encoding="utf-8").read(), rules)
if __name__ == "__main__":
    files = [a for a in sys.argv[2:] if a != "--json"]
    n = os.cpu_count()
    chunk = max(1, len(files) // (n * 2))
    with ProcessPoolExecutor(n, mp_context=multiprocessing.get_context('fork')) as ex:
        out = [f for part in ex.map(work, files, chunksize=chunk) for f in part]
    print(json.dumps(out, ensure_ascii=False, indent=2))
