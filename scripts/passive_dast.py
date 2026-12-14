#!/usr/bin/env python3
"""Observe a fixed helpdesk workflow through ZAP on a private Compose network."""

import argparse
from datetime import datetime, timezone
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlencode, urlsplit


TARGET = "http://api:8080"
ZAP_IMAGE = "ghcr.io/zaproxy/zaproxy:stable@sha256:d0fa70b1d435b883ed66ab97f8b50a5406dc75e9fbaeef80a8884293c8f9437c"
PROXY_PORT = 8090
INTERNAL_COMPOSE = """\
services:
  api:
    ports: !reset []
networks:
  default:
    internal: true
"""
SOURCE_PATHS = ("cmd", "internal", "migrations", "go.mod", "go.sum", "Dockerfile",
                "compose.yaml", ".docker", ".dockerignore", "scripts/passive_dast.py")
REPORT_HEADERS = ("content-type", "cache-control", "x-content-type-options", "content-security-policy")
ALERT_FIELDS = ("id", "pluginId", "alertRef", "name", "risk", "confidence", "method", "cweid", "wascid", "messageId")


def exchange(method, path, headers=None, value=None):
    connection = http.client.HTTPConnection("127.0.0.1", PROXY_PORT, timeout=15)
    try:
        body = json.dumps(value).encode() if value is not None else None
        connection.request(method, path, body=body, headers=headers or {})
        response = connection.getresponse()
        return response.status, {key.lower(): value for key, value in response.getheaders()}, response.read()
    finally:
        connection.close()


def zap_api(path, **params):
    headers = {"X-ZAP-API-Key": os.environ["ZAP_API_KEY"]}
    status, _, body = exchange("GET", path + "?" + urlencode(params), headers)
    if status != 200:
        raise RuntimeError(f"ZAP API {path} reported HTTP {status}")
    return json.loads(body)


def observe():
    password = os.environ["SEED_PASSWORD"]
    private = [password, os.environ["ZAP_API_KEY"]]
    checks = []

    def request(method, path, status, role="anonymous", token=None, value=None):
        headers = {"Accept": "application/json"}
        if value is not None:
            headers["Content-Type"] = "application/json"
        if token:
            headers["Authorization"] = "Bearer " + token
        actual, response_headers, body = exchange(method, TARGET + path, headers, value)
        if actual != status:
            raise RuntimeError(f"{role} {method} {path}: expected HTTP {status}, got {actual}")
        checks.append({
            "role": role, "method": method, "path": path, "status": actual,
            "headers": {key: response_headers[key] for key in REPORT_HEADERS if key in response_headers},
        })
        return json.loads(body)

    def login(role, name):
        session = request("POST", "/login", 200, role, value={"login": name, "password": password})
        token = session["token"]
        if (not isinstance(token, str) or len(token) > 4096
                or not re.fullmatch(r"[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+){2}", token)):
            raise RuntimeError("The application did not issue the expected exercise JWT")
        private.append(token)
        profile = request("GET", "/me", 200, role, token)
        if profile["role"] != role:
            raise RuntimeError(f"Exercise account did not have role {role}")
        return token

    for _ in range(90):
        try:
            version = zap_api("/JSON/core/view/version/")["version"]
            break
        except (OSError, http.client.HTTPException):
            time.sleep(1)
    else:
        raise RuntimeError("ZAP did not start")
    zap_api("/JSON/core/action/setMode/", mode="safe")
    mode = zap_api("/JSON/core/view/mode/")["mode"]
    if mode.lower() != "safe":
        raise RuntimeError("Could not confirm ZAP Safe mode")

    request("GET", "/health", 200)
    request("GET", "/ready", 200)
    request("GET", "/me", 401)
    requester = login("requester", "requester_a")
    specialist = login("specialist", "specialist_1")
    ticket = request("POST", "/tickets", 201, "requester", requester, {
        "title": "Training workstation loses Wi-Fi", "description": "Connection drops after login",
    })
    ticket_id = int(ticket["id"])
    path = f"/tickets/{ticket_id}"
    queue = request("GET", "/queue", 200, "specialist", specialist)
    if not any(item["id"] == ticket_id for item in queue):
        raise RuntimeError("The new exercise ticket did not enter the queue")
    claimed = request("POST", path + "/claim", 200, "specialist", specialist, {
        "expected_version": ticket["version"],
    })
    request("GET", path, 200, "requester", requester)
    request("POST", path + "/messages", 201, "requester", requester, {"body": "This happens in the office"})
    request("GET", path + "/messages", 200, "specialist", specialist)
    request("POST", path + "/notes", 201, "specialist", specialist, {"body": "Review the local network profile"})
    request("GET", path + "/notes", 200, "specialist", specialist)
    closed = request("POST", path + "/close", 200, "specialist", specialist, {
        "expected_version": claimed["version"], "resolution": "Reconnect using the training network profile",
    })
    request("POST", path + "/reopen", 200, "requester", requester, {
        "expected_version": closed["version"], "reason": "Connection still drops",
    })
    request("GET", "/tickets", 200, "requester", requester)
    request("GET", "/tickets", 200, "specialist", specialist)
    request("GET", path + "/history", 200, "requester", requester)
    request("POST", "/logout", 200, "requester", requester)
    request("POST", "/logout", 200, "specialist", specialist)

    for _ in range(120):
        time.sleep(1)
        pending = int(zap_api("/JSON/pscan/view/recordsToScan/")["recordsToScan"])
        if pending == 0:
            break
    else:
        raise RuntimeError("ZAP passive queue did not drain")

    messages = int(zap_api("/JSON/core/view/numberOfMessages/", baseurl=TARGET)["numberOfMessages"])
    if messages < len(checks):
        raise RuntimeError(f"ZAP recorded {messages} of {len(checks)} exercise requests")
    count = int(zap_api("/JSON/alert/view/numberOfAlerts/", baseurl=TARGET)["numberOfAlerts"])
    alerts = []
    for start in range(0, count, 100):
        for alert in zap_api("/JSON/alert/view/alerts/", baseurl=TARGET, start=start, count=100)["alerts"]:
            url = urlsplit(alert["url"])
            if f"{url.scheme}://{url.netloc}" != TARGET:
                raise RuntimeError("Alert outside the fixed Compose target")
            alerts.append({"path": url.path, **{key: alert[key] for key in ALERT_FIELDS if key in alert}})
    if len(alerts) != count:
        raise RuntimeError("The number of retrieved ZAP alerts does not match the reported count")

    result = json.dumps({
        "scope": TARGET, "zap_version": version, "mode": mode, "passive_queue_remaining": pending,
        "proxy_messages": messages, "http_checks": checks, "alert_count": count, "alerts": alerts,
        "omitted": "Request/response bodies, authorization, cookies, query parameters, and alert evidence text.",
    }, ensure_ascii=False)
    if any(secret in result for secret in private):
        raise RuntimeError("The projected report contains a run credential")
    print(result)


def run_host(output, existing_image):
    root = Path(__file__).resolve().parents[1]
    os.chdir(root)
    project = "rbpo-passive-" + secrets.token_hex(4)
    target_image = existing_image or "helpdesk:" + project
    env = os.environ.copy()
    for key in ("POSTGRES_PASSWORD", "DB_PASSWORD", "SEED_PASSWORD", "ZAP_API_KEY"):
        env[key] = secrets.token_hex(24)
    env["JWT_SIGNING_KEY"] = secrets.token_hex(32)
    env["APP_IMAGE"] = target_image

    def command(*args, capture=True, **kwargs):
        return subprocess.run(
            args, env=env, check=True, text=True, stdout=subprocess.PIPE if capture else None, **kwargs,
        ).stdout

    def source_hashes():
        files = command("git", "ls-files", "-coz", "--exclude-standard", "--", *SOURCE_PATHS).split("\0")
        return {name: hashlib.sha256(Path(name).read_bytes()).hexdigest()
                for name in sorted(set(files) - {""}) if Path(name).is_file()}

    git_head = command("git", "rev-parse", "HEAD").strip()
    git_state = command("git", "status", "--porcelain", "--untracked-files=normal").strip()
    if existing_image and git_state:
        raise RuntimeError("An existing release image requires a clean checkout of its source revision")
    source_files = source_hashes()
    compose_version = command("docker", "compose", "version").strip()
    zap_platform = env.get("DOCKER_DEFAULT_PLATFORM") or command(
        "docker", "version", "--format", "{{.Server.Os}}/{{.Server.Arch}}",
    ).strip()
    command("docker", "pull", "--platform", zap_platform, ZAP_IMAGE, capture=False)
    started = datetime.now(timezone.utc).isoformat()

    with tempfile.TemporaryDirectory(prefix="rbpo-passive-") as temp:
        override = Path(temp) / "compose.passive.yaml"
        override.write_text(INTERNAL_COMPOSE, encoding="utf-8")
        compose = ("docker", "compose", "-f", "compose.yaml", "-f", str(override), "-p", project)
        zap_name = project + "-zap"
        network = project + "_default"
        try:
            if not existing_image:
                command("docker", "build", "--label", f"org.opencontainers.image.revision={git_head}",
                        "--tag", target_image, ".", capture=False)
            image = json.loads(command("docker", "image", "inspect", target_image))[0]
            expected_image = image["Id"]
            revision = (image["Config"].get("Labels") or {}).get("org.opencontainers.image.revision")
            if revision != git_head:
                raise RuntimeError("Image revision label does not match the git checkout")
            app_platform = f'{image["Os"]}/{image["Architecture"]}'
            env["DOCKER_DEFAULT_PLATFORM"] = app_platform
            command(*compose, "up", "--wait", "--wait-timeout", "90", "db", capture=False)
            command(*compose, "run", "--rm", "seed", capture=False)
            command(*compose, "up", "--no-build", "--wait", "--wait-timeout", "90", "api", capture=False)
            private_network = command("docker", "network", "inspect", "--format", "{{.Internal}}", network).strip()
            api_container = command(*compose, "ps", "-q", "api").strip()
            published = command("docker", "port", api_container).strip()
            if private_network != "true" or published:
                raise RuntimeError("Passive stand must use an internal Docker network without published ports")
            app_image_id = command("docker", "inspect", "--format", "{{.Image}}", api_container).strip()
            if app_image_id != expected_image:
                raise RuntimeError("Running API does not use the inspected image")
            db_container = command(*compose, "ps", "-q", "db").strip()
            db_image_id = command("docker", "inspect", "--format", "{{.Image}}", db_container).strip()
            command(
                "docker", "run", "-d", "--pull", "never", "--name", zap_name,
                "--network", network, "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                "--platform", zap_platform,
                "--env", "ZAP_API_KEY", "--env", "SEED_PASSWORD", "--entrypoint", "sh", ZAP_IMAGE,
                "-c", 'exec zap.sh -daemon -host 127.0.0.1 -port 8090 -config "api.key=$ZAP_API_KEY"',
            )
            zap_image_id = command("docker", "inspect", "--format", "{{.Image}}", zap_name).strip()
            captured = command("docker", "exec", "-i", zap_name, "python3", "-", "--observe",
                               input=Path(__file__).read_text(encoding="utf-8"))
            if source_hashes() != source_files or command("git", "rev-parse", "HEAD").strip() != git_head:
                raise RuntimeError("Sources changed during DAST evidence collection")
            evidence = {
                "started_at_utc": started, "git_head": git_head, "worktree_clean": not git_state,
                "app_image_id": app_image_id, "app_image_tag": target_image, "app_image_revision_label": revision,
                "app_platform": app_platform, "postgres_image_id": db_image_id,
                "zap_image": ZAP_IMAGE, "zap_image_id": zap_image_id, "zap_platform": zap_platform,
                "docker_compose": compose_version,
                "network": {"internal": True, "published_ports": [], "compose_override": INTERNAL_COMPOSE},
                "source_files_sha256": source_files,
                "observation": json.loads(captured),
            }
            output.write_text(json.dumps(evidence, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
            print(f"Saved passive DAST evidence to {output}")
        finally:
            subprocess.run(("docker", "rm", "-f", zap_name), check=False, stdout=subprocess.DEVNULL,
                           stderr=subprocess.DEVNULL)
            subprocess.run((*compose, "down", "--volumes"), env=env, check=False)


if __name__ == "__main__":
    if sys.argv[1:] == ["--observe"]:
        observe()
    else:
        parser = argparse.ArgumentParser(description=__doc__)
        parser.add_argument("output", type=Path, help="sanitized JSON evidence path")
        parser.add_argument("--image", help="use this already-built local release image")
        options = parser.parse_args()
        run_host(options.output.resolve(), options.image)
