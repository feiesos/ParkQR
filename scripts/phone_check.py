#!/usr/bin/env python3
"""One-off check: phone fallback reveals only after the wait threshold, and
disabling the owner authorization hides it again. Needs local DB access."""

import json
import sqlite3
import sys
import urllib.request

BASE = "http://localhost:8080"
DB = sys.argv[1] if len(sys.argv) > 1 else "/tmp/parkqr-e2e.db"


def call(method, path, body=None, token=None):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    data = json.dumps(body, ensure_ascii=False).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method, headers=headers)
    with urllib.request.urlopen(req, timeout=10) as res:
        return res.status, json.loads(res.read() or b"{}")


_, signup = call("POST", "/api/v1/devices", {"device_name": "phone"})
token = signup["token"]
_, detail = call(
    "POST",
    "/api/v1/vehicles",
    {"plate": "沪A88888", "leave_message": ""},
    token,
)
vehicle_id = detail["vehicle"]["id"]
code = detail["qrcodes"][0]["code"]
_, v = call(
    "PUT",
    f"/api/v1/vehicles/{vehicle_id}/phone-fallback",
    {"enabled": True, "phone": "13900139000", "wait_seconds": 60},
    token,
)
assert v["phone_fallback_enabled"] and v["phone_masked"] == "****9000", v

_, created = call(
    "POST",
    f"/api/public/v1/codes/{code}/requests",
    {"reason": "挡路需要挪车", "message": ""},
)
rid, vt = created["request_id"], created["token"]
_, view = call("GET", f"/api/public/v1/requests/{rid}?token={vt}")
assert not view.get("phone"), view
assert view["phone_reveal_at"] is not None, view

# Pretend the visitor has been waiting long enough.
with sqlite3.connect(DB) as conn:
    conn.execute(
        "UPDATE contact_request SET created_at = created_at - 120 WHERE id = ?", (rid,)
    )
    conn.commit()

_, view = call("GET", f"/api/public/v1/requests/{rid}?token={vt}")
assert view.get("phone") == "13900139000", view
print("reveal after wait ok")

# Owner revokes authorization: number must disappear immediately.
_, v = call(
    "PUT",
    f"/api/v1/vehicles/{vehicle_id}/phone-fallback",
    {"enabled": False, "wait_seconds": 60},
    token,
)
assert v["phone_fallback_enabled"] is False
_, view = call("GET", f"/api/public/v1/requests/{rid}?token={vt}")
assert not view.get("phone"), view
assert view.get("phone_reveal_at") is None, view
print("revoke after disable ok")

# Close the throwaway request so the retry/escalation jobs stop.
call("POST", f"/api/v1/requests/{rid}/close", token=token)
print("PHONE FALLBACK OK")
