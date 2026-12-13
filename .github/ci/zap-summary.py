"""Validate coverage before publishing a short GitHub Actions summary."""
from collections import Counter
import json
import os
from pathlib import Path
import re
import sys

report = Path(sys.argv[1])
data = json.loads(report.read_text())
obs = data["observation"]
checks = obs["http_checks"]
routes = {(c["method"], re.sub(r"/[0-9]+(?=/|$)", "/{id}", c["path"])) for c in checks}
if (obs["mode"] != "safe" or obs["passive_queue_remaining"] != 0
        or obs["proxy_messages"] < len(checks) or obs["alert_count"] != len(obs["alerts"])
        or (len(checks), len(routes)) != (int(sys.argv[2]), int(sys.argv[3]))):
    raise SystemExit("ZAP did not finish the expected API scenario")

sha = os.environ.get("GITHUB_SHA")
if sha:
    if data.get("git_head", sha) != sha:
        raise SystemExit("The ZAP report belongs to a different commit")
    data["git_head"] = sha
    report.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n")

risks = Counter(a["risk"] for a in obs["alerts"])
levels = ("High", "Medium", "Low", "Informational")
if set(risks).difference(levels):
    raise SystemExit("Unexpected ZAP alert level")
summary = (f"### ZAP · пассивная проверка API\n\n"
           f"Запросов — {len(checks)}. Маршрутов — {len(routes)}. Очередь обработки пуста.\n\n"
           "| High | Medium | Low | Informational |\n|---:|---:|---:|---:|\n"
           + "| " + " | ".join(str(risks[k]) for k in levels) + " |\n")
print(summary)
if "GITHUB_STEP_SUMMARY" in os.environ:
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as output:
        output.write(summary)
if risks["High"]:
    raise SystemExit("ZAP reported a high-risk alert. Review the attached report.")
