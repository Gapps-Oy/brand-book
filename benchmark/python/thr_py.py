"""Python checker with files spread over threads, for the free-threaded build."""
import json, os, sys
from concurrent.futures import ThreadPoolExecutor
sys.path.insert(0, sys.argv[1]); import check_text as c
RULES = c.load_rules()
c.compiled(RULES)
def work(path):
    return c.check(path, open(path, encoding="utf-8").read(), RULES)
files = [a for a in sys.argv[2:] if a != "--json"]
with ThreadPoolExecutor(os.cpu_count()) as ex:
    out = [f for part in ex.map(work, files) for f in part]
print(json.dumps(out, ensure_ascii=False, indent=2))
