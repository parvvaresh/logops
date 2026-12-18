#!/usr/bin/env python3
"""Exercise the running gateway using only the Python standard library."""
import json
import os
import time
import urllib.error
import urllib.request
import uuid

BASE = os.getenv("BASE_URL", "http://127.0.0.1:8080")
PREFIX = "smoke-" + uuid.uuid4().hex[:12]

def api(method, path, expected, data=None, token=None, trace=None):
    headers = {"Accept": "application/json"}
    if data is not None:
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = "Bearer " + token
    if trace:
        headers["X-Trace-ID"] = trace
    request = urllib.request.Request(
        BASE + path, method=method, headers=headers,
        data=json.dumps(data).encode() if data is not None else None,
    )
    try:
        response = urllib.request.urlopen(request, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        payload = json.load(response)
        assert response.status == expected, (method, path, response.status, payload)
        if trace:
            assert response.headers["X-Trace-ID"] == trace
        return payload

def main():
    for _ in range(40):
        try:
            api("GET", "/readyz", 200)
            break
        except (OSError, AssertionError):
            time.sleep(1)
    else:
        raise RuntimeError("Services are not ready")

    api("GET", "/healthz", 200)
    api("POST", "/api/v1/auth/login", 401, {"username":"bad", "password":"bad"})
    api("POST", "/api/v1/orders", 401, {"product":"book", "quantity":1})
    login = api("POST", "/api/v1/auth/login", 200, {
        "username": os.getenv("DEMO_USERNAME", "demo"),
        "password": os.getenv("DEMO_PASSWORD", "logops-demo-only"),
    })
    token = login["access_token"]
    assert login["expires_in"] == 3600 and len(token) == 64
    api("POST", "/api/v1/orders", 400, {"product":"book", "quantity":0}, token)
    api("POST", "/api/v1/orders", 400, {"product":"book", "quantity":1, "extra":"no"}, token)
    api("GET", "/api/v1/orders/nonexistent", 404, token=token)
    for mode, status in (
        ("success", "paid"),
        ("decline", "payment_failed"),
        ("timeout", "payment_unknown"),
    ):
        trace = PREFIX + "-" + mode
        order = api("POST", "/api/v1/orders", 201, {
            "product":"book", "quantity":2, "payment_mode":mode
        }, token, trace)
        assert order["status"] == status, order
        assert order["amount_cents"] == 2000 and order["currency"] == "EUR"
        saved = api("GET", "/api/v1/orders/" + order["id"], 200, token=token, trace=trace)
        assert saved == order
        print(f"PASS {mode}: {status}; trace_id={trace}")
    print("PASS: readiness, authentication, bad input, order lookup, payment scenarios and trace headers")

if __name__ == "__main__":
    main()
