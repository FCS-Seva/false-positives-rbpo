"""Exercise the endpoints shared by the two PRs through a passive local proxy."""
import http.client
import json
import os
import time
from urllib.parse import urlencode

API = "http://127.0.0.1:8080"
checks = []


def exchange(method, url, status=200, body=None, token=None):
    headers = {"Accept": "application/json"}
    if url.startswith("/JSON/"):
        headers["X-ZAP-API-Key"] = os.environ["ZAP_API_KEY"]
    if token:
        headers["Authorization"] = "Bearer " + token
    if body is not None:
        headers["Content-Type"] = "application/json"
        body = json.dumps(body)
    conn = http.client.HTTPConnection("127.0.0.1", 8090, timeout=15)
    try:
        conn.request(method, url, body, headers)
        response = conn.getresponse()
        if response.status != status:
            raise RuntimeError(f"{method} {url}: expected {status}, got {response.status}")
        if url.startswith(API):
            checks.append({"method": method, "path": url[len(API):], "status": status})
        return json.loads(response.read())
    finally:
        conn.close()


def zap(path, **params):
    return exchange("GET", "/JSON/" + path + "/?" + urlencode(params))


for _ in range(90):
    try:
        version = zap("core/view/version")["version"]
        break
    except (OSError, http.client.HTTPException):
        time.sleep(1)
else:
    raise RuntimeError("ZAP did not start")

zap("core/action/setMode", mode="safe")
mode = zap("core/view/mode")["mode"]
if mode != "safe":
    raise RuntimeError("Expected ZAP Safe mode")

exchange("GET", API + "/health")
exchange("GET", API + "/ready")
exchange("GET", API + "/me", 401)
token = exchange("POST", API + "/login", body={
    "login": "requester_a", "password": os.environ["SEED_PASSWORD"],
})["token"]
exchange("GET", API + "/me", token=token)
ticket = exchange("POST", API + "/tickets", 201, {
    "title": "Library Wi-Fi", "description": "The laptop cannot connect",
}, token)
exchange("GET", API + "/tickets", token=token)
exchange("GET", API + "/tickets/" + str(int(ticket["id"])), token=token)
exchange("POST", API + "/logout", token=token)
exchange("GET", API + "/me", 401, token=token)

for _ in range(90):
    time.sleep(1)
    pending = int(zap("pscan/view/recordsToScan")["recordsToScan"])
    if pending == 0:
        break
else:
    raise RuntimeError("ZAP still has responses to process")

messages = int(zap("core/view/numberOfMessages", baseurl=API)["numberOfMessages"])
if messages < len(checks):
    raise RuntimeError("Missing requests in ZAP history")
# Keep only classification fields. Tokens and request bodies stay in memory.
alerts = zap("alert/view/alerts", baseurl=API)["alerts"]
count = int(zap("alert/view/numberOfAlerts", baseurl=API)["numberOfAlerts"])
if len(alerts) != count:
    raise RuntimeError("Incomplete alert list")
print(json.dumps({"observation": {
    "scope": API, "mode": mode, "zap_version": version, "http_checks": checks,
    "passive_queue_remaining": pending, "proxy_messages": messages, "alert_count": count,
    "alerts": [{k: a[k] for k in ("pluginId", "name", "risk")} for a in alerts],
}}, indent=2))
