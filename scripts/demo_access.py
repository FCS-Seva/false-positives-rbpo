"""Show ticket ownership and session revocation on the local demonstration API."""

import json
import os
import time
from http.client import HTTPConnection


def demonstrate(api, password):
    def request(actor, method, path, expected, token=None, body=None, retry_login=False):
        headers = {"Content-Type": "application/json"}
        if token:
            headers["Authorization"] = "Bearer " + token
        payload = json.dumps(body) if body is not None else None
        attempts = 3 if retry_login else 1
        for attempt in range(attempts):
            api.request(method, path, payload, headers)
            response = api.getresponse()
            data = response.read()
            print(f"{actor:12} {method:4} {path:20} {response.status}", flush=True)
            if response.status == expected:
                return json.loads(data)
            if response.status != 503 or attempt + 1 == attempts:
                raise SystemExit(f"Ожидался HTTP {expected}")
            print("Сервис временно ответил 503. Повтор входа через 3 секунды.", flush=True)
            time.sleep(3)

    def login(actor):
        credentials = {"login": actor, "password": password}
        return request(actor, "POST", "/login", 200, body=credentials, retry_login=True)["token"]

    author = "requester_a"
    other = "requester_b"
    author_token = login(author)
    other_token = login(other)
    ticket = request(
        author, "POST", "/tickets", 201, author_token,
        {"title": "Проверка доступа", "description": "Учебное обращение"},
    )
    path = "/tickets/" + str(ticket["id"])
    request(author, "GET", path, 200, author_token)
    request(other, "GET", path, 404, other_token)
    request(author, "POST", "/logout", 200, author_token)
    request(author, "GET", path, 401, author_token)


if __name__ == "__main__":
    seed_password = os.getenv("SEED_PASSWORD")
    if not seed_password:
        raise SystemExit("Задайте SEED_PASSWORD от учебного стенда.")
    port = int(os.getenv("APP_PORT", "8080"))
    connection = HTTPConnection("127.0.0.1", port, timeout=30)
    try:
        demonstrate(connection, seed_password)
    except OSError as error:
        raise SystemExit(f"Проверьте /ready на 127.0.0.1:{port}. {error}") from None
    finally:
        connection.close()
