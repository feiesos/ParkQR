#!/usr/bin/env python3
"""End-to-end smoke test for the ParkQR M2 call + parking flow.

Usage:
    python3 scripts/smoke.py [base_url]

It creates a throwaway account and vehicle, then exercises the visitor flow
(short code -> create request -> nudge -> owner reply -> location sharing),
the parking/log sync API, and the code lifecycle.
"""

import base64
import json
import sys
import threading
import time
import urllib.error
import urllib.request

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://localhost:8080").rstrip("/")

# 1x1 JPEG used to exercise the photo upload path.
TINY_JPEG = base64.b64decode(
    "/9j/4AAQSkZJRgABAQEAYABgAAD/2wBDAAgGBgcGBQgHBwcJCQgKDBQNDAsLDBkSEw8UHRof"
    "Hh0aHBwgJC4nICIsIxwcKDcpLDAxNDQ0Hyc5PTgyPC4zNDL/wAALCAABAAEBAREA/8QAFAAB"
    "AAAAAAAAAAAAAAAAAAAACf/EABQQAQAAAAAAAAAAAAAAAAAAAAD/2gAIAQEAAD8AVN//2Q=="
)


def call(method: str, path: str, body=None, token=None):
    data = None
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if body is not None:
        data = json.dumps(body, ensure_ascii=False).encode()
    request = urllib.request.Request(BASE + path, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            return response.status, json.loads(response.read() or b"{}")
    except urllib.error.HTTPError as err:
        return err.code, json.loads(err.read() or b"{}")


def upload_photo(path: str, token: str, data: bytes):
    boundary = "----parkqr-smoke-boundary"
    body = b"".join(
        [
            f"--{boundary}\r\n".encode(),
            b'Content-Disposition: form-data; name="photo"; filename="parking.jpg"\r\n',
            b"Content-Type: image/jpeg\r\n\r\n",
            data,
            f"\r\n--{boundary}--\r\n".encode(),
        ]
    )
    request = urllib.request.Request(
        BASE + path,
        data=body,
        method="POST",
        headers={
            "Content-Type": f"multipart/form-data; boundary={boundary}",
            "Authorization": f"Bearer {token}",
        },
    )
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            return response.status, json.loads(response.read() or b"{}")
    except urllib.error.HTTPError as err:
        return err.code, json.loads(err.read() or b"{}")


def fetch_bytes(path: str, token: str):
    request = urllib.request.Request(
        BASE + path, headers={"Authorization": f"Bearer {token}"}
    )
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            return response.status, response.read(), response.headers.get("Content-Type")
    except urllib.error.HTTPError as err:
        return err.code, err.read(), err.headers.get("Content-Type")


def expect(condition, message):
    if not condition:
        raise SystemExit(f"FAIL: {message}")


status, signup = call("POST", "/api/v1/devices", {"device_name": "smoke"})
expect(status == 201, f"signup status {status}")
token = signup["token"]
print("signup ok, recovery code:", signup["recovery_code"])

# Push token registration: register and immediately remove a throwaway token so
# later notification jobs still fall back to the server log during the smoke run.
push_token = "ExponentPushToken[smoke-test-token]"
status, registered = call(
    "PUT",
    "/api/v1/me/push-token",
    {"token": push_token, "platform": "android"},
    token,
)
expect(status == 200 and registered["registered"] is True,
       f"register push token status {status}")
status, removed = call(
    "DELETE",
    "/api/v1/me/push-token",
    {"token": push_token},
    token,
)
expect(status == 200 and removed["registered"] is False,
       f"remove push token status {status}")
print("push token registration ok")

status, detail = call(
    "POST",
    "/api/v1/vehicles",
    {"plate": "粤B12345", "leave_message": "临时停靠，挡路请呼叫"},
    token,
)
expect(status == 201, f"create vehicle status {status}")
vehicle = detail["vehicle"]
code = detail["qrcodes"][0]["code"]
print("vehicle ok:", vehicle["id"], "code:", code)

status, info = call("GET", f"/api/public/v1/codes/{code.lower()}")
expect(status == 200, f"public code status {status}")
expect(info["masked_plate"] == "粤B***45", "plate is masked for visitors")
print("public info ok:", info["masked_plate"], info["leave_message"])

# Phone fallback is opt-in: the owner enables it before the call happens, the
# number is masked for the owner, and the visitor only gets it after the wait.
status, updated = call(
    "PUT",
    f"/api/v1/vehicles/{vehicle['id']}/phone-fallback",
    {"enabled": True, "phone": "13800138000", "wait_seconds": 60},
    token,
)
expect(status == 200 and updated["phone_fallback_enabled"] is True,
       f"enable phone fallback status {status}")
expect(updated["phone_masked"].endswith("8000"), "phone is masked for the owner")
print("phone fallback enabled, masked:", updated["phone_masked"])

status, created = call(
    "POST",
    f"/api/public/v1/codes/{code}/requests",
    {"reason": "挡路需要挪车", "message": "挡住出口了，麻烦挪一下"},
)
expect(status == 201, f"create request status {status}")
request_id = created["request_id"]
visitor_token = created["token"]
print("request created:", request_id)

# The persisted job runner should pick up the initial notification quickly.
notification_ok = False
for _ in range(24):
    status, logs = call("GET", "/api/v1/notifications", token=token)
    if status == 200 and any(
        item["request_id"] == request_id for item in logs.get("items", [])
    ):
        notification_ok = True
        break
    time.sleep(0.25)
expect(notification_ok, "initial notification job executed")
print("notification job ok")

status, view = call("GET", f"/api/public/v1/requests/{request_id}?token={visitor_token}")
expect(status == 200 and view["status"] == "pending", "visitor sees pending request")
expect(view["can_nudge"] is True, "visitor can nudge")
expect(not view.get("phone"), "phone must not be revealed before the threshold")
expect(view["phone_reveal_at"] == view["created_at"] + 60,
       "phone reveal time uses the request snapshot")
print("visitor status ok, waiting:", view["waiting_seconds"], "s")

status, nudged = call(
    "POST", f"/api/public/v1/requests/{request_id}/nudge?token={visitor_token}"
)
expect(status == 200 and nudged["nudge_count"] == 1, "nudge works")
print("nudge ok")

status, inbox = call("GET", "/api/v1/requests?status=pending", token=token)
expect(status == 200 and len(inbox["items"]) == 1, "owner inbox has the request")
expect(inbox["items"][0]["nudge_count"] == 1, "owner sees the nudge")
print("owner inbox ok")

# Real-time visitor updates: connect SSE, then reply and expect a status event.
events = []
first_event = threading.Event()


def listen():
    url = f"{BASE}/api/public/v1/requests/{request_id}/events?token={visitor_token}"
    with urllib.request.urlopen(url, timeout=15) as response:
        for line in response:
            if line.startswith(b"data:"):
                events.append(json.loads(line[5:].strip()))
                first_event.set()
                if len(events) >= 2:
                    return


listener = threading.Thread(target=listen, daemon=True)
listener.start()
expect(first_event.wait(8), "SSE initial event arrives")
expect(events[0]["status"] == "pending", "SSE initial status is pending")

status, replied = call(
    "POST",
    f"/api/v1/requests/{request_id}/reply",
    {"message": "马上下来，请稍等 3 分钟"},
    token,
)
expect(status == 200 and replied["status"] == "replied", "owner reply works")
listener.join(8)
expect(len(events) >= 2 and events[-1]["status"] == "replied", "SSE pushes replied status")
print("reply ok, SSE pushed replied status")

status, view = call("GET", f"/api/public/v1/requests/{request_id}?token={visitor_token}")
expect(status == 200 and view["status"] == "replied", "visitor sees replied status")
expect(view["can_nudge"] is False, "nudge is disabled after reply")
expect(
    any(message["sender"] == "owner" for message in view["messages"]),
    "owner reply is visible to the visitor",
)
expect(not view.get("phone"), "phone stays hidden")
expect(view.get("phone_reveal_at") is None, "phone reveal is revoked after reply")
print("visitor sees reply ok")

# Location sharing: either side can ask the other to share, both positions are
# visible inside the request, and revoking only removes that side's position.
status, shared = call(
    "POST",
    f"/api/public/v1/requests/{request_id}/location?token={visitor_token}",
    {
        "latitude": 22.543096,
        "longitude": 114.057865,
        "accuracy": 12.0,
        "note": "我在车尾",
        "ttl_seconds": 900,
    },
)
expect(status == 200, f"visitor share location status {status}")
visitor_locations = [loc for loc in shared["locations"] if loc["party"] == "visitor"]
expect(len(visitor_locations) == 1, "visitor location is visible to the visitor")
expect(visitor_locations[0]["note"] == "我在车尾", "location note is kept")

status, owner_view = call("GET", f"/api/v1/requests/{request_id}", token=token)
expect(status == 200, f"owner detail status {status}")
expect(
    any(loc["party"] == "visitor" for loc in owner_view["locations"]),
    "owner sees the visitor's location",
)

status, asked = call(
    "POST", f"/api/v1/requests/{request_id}/location-request", token=token
)
expect(status == 200 and asked["owner_requested_at"], "owner can ask the visitor")

status, view = call("GET", f"/api/public/v1/requests/{request_id}?token={visitor_token}")
expect(view["owner_requested_at"] is not None,
       "visitor sees the owner's location request")

status, asked = call(
    "POST", f"/api/public/v1/requests/{request_id}/location-request?token={visitor_token}"
)
expect(status == 200 and asked["visitor_requested_at"],
       "visitor can ask the owner")
status, owner_view = call("GET", f"/api/v1/requests/{request_id}", token=token)
expect(owner_view["visitor_requested_at"] is not None,
       "owner sees the visitor's location request")

status, owner_shared = call(
    "POST",
    f"/api/v1/requests/{request_id}/location",
    {"latitude": 22.5401, "longitude": 114.0502, "note": "我在楼上"},
    token,
)
expect(status == 200 and len(owner_shared["locations"]) == 2,
       "owner share adds a second location")
status, view = call("GET", f"/api/public/v1/requests/{request_id}?token={visitor_token}")
expect(len(view["locations"]) == 2, "visitor sees both locations")

status, revoked = call(
    "DELETE", f"/api/public/v1/requests/{request_id}/location?token={visitor_token}"
)
expect(status == 200, f"visitor revoke status {status}")
expect([loc["party"] for loc in revoked["locations"]] == ["owner"],
       "revoking removes only the visitor's location")
print("location sharing ok")

# Closing also revokes the fallback, and the visitor can start a new call.
status, created2 = call(
    "POST",
    f"/api/public/v1/codes/{code}/requests",
    {"reason": "堵住通道", "message": "麻烦再挪一下"},
)
expect(status == 201, f"second request status {status}")
request_id2 = created2["request_id"]
visitor_token2 = created2["token"]

status, closed = call(
    "POST", f"/api/v1/requests/{request_id2}/close", token=token
)
expect(status == 200 and closed["status"] == "closed", "owner can close a request")
status, view2 = call("GET", f"/api/public/v1/requests/{request_id2}?token={visitor_token2}")
expect(status == 200 and view2["status"] == "closed", "visitor sees closed status")
expect(not view2.get("phone") and view2.get("phone_reveal_at") is None,
       "phone fallback is hidden after close")
print("close ok, phone fallback hidden")

status, late = call(
    "POST",
    f"/api/public/v1/requests/{request_id2}/location?token={visitor_token2}",
    {"latitude": 22.5, "longitude": 114.0},
)
expect(status == 409, f"closed request rejects location sharing, got {status}")
print("closed request rejects new locations")

# M2 parking records: ids come from the phone, so replaying an offline payload
# is idempotent instead of creating duplicates.
started_at = int(time.time()) - 120
session_id = "sess_smoke_000001"
status, parked = call(
    "POST",
    "/api/v1/parking/sessions",
    {
        "id": session_id,
        "vehicle_id": vehicle["id"],
        "started_at": started_at,
        "floor_note": "B2 靠近 3 号电梯",
        "latitude": 22.543096,
        "longitude": 114.057865,
        "accuracy": 15.0,
        "fee": {
            "name": "万象城 B2",
            "free_minutes": 30,
            "unit_minutes": 60,
            "price_cents": 600,
            "daily_cap_cents": 4000,
            "note": "夜间 10 元",
        },
    },
    token,
)
expect(status == 200 and parked["status"] == "active", f"park status {status}")
expect(parked["floor_note"].startswith("B2"), "floor note is saved")
expect(parked["masked_plate"] == "粤B***45", "parking list masks the plate")
expect(parked["fee"]["price_cents"] == 600 and parked["fee"]["name"] == "万象城 B2",
       "fee snapshot is stored on the session")

status, parked_again = call(
    "POST",
    "/api/v1/parking/sessions",
    {"id": session_id, "vehicle_id": vehicle["id"], "started_at": started_at},
    token,
)
expect(status == 200 and parked_again["id"] == session_id, "replay stays idempotent")

status, sessions = call(
    "GET", f"/api/v1/parking/sessions?vehicle_id={vehicle['id']}", token=token
)
expect(status == 200, f"parking list status {status}")
expect(sum(1 for item in sessions["items"] if item["id"] == session_id) == 1,
       "parking list has exactly one synced record")
expect(sessions["items"][0]["photos"] == [], "empty photo list is an array")

status, photo = upload_photo(
    f"/api/v1/parking/sessions/{session_id}/photos", token, TINY_JPEG
)
expect(status == 201 and photo["url"].startswith("/api/v1/parking/photos/"),
       f"photo upload status {status}")
status, raw, content_type = fetch_bytes(photo["url"], token)
expect(status == 200 and raw[:2] == b"\xff\xd8", "photo is served as a JPEG")
expect(content_type == "image/jpeg", f"photo content type {content_type}")

status, detail = call("GET", f"/api/v1/parking/sessions/{session_id}", token=token)
expect(len(detail["photos"]) == 1, "photo is attached to the session")
expect(detail["fee"]["daily_cap_cents"] == 4000, "fee snapshot survives the detail read")

status, ended = call(
    "PATCH",
    f"/api/v1/parking/sessions/{session_id}",
    {"status": "ended"},
    token,
)
expect(status == 200 and ended["status"] == "ended" and ended["ended_at"],
       "parking can be ended")
status, ended_again = call(
    "PATCH",
    f"/api/v1/parking/sessions/{session_id}",
    {"status": "ended"},
    token,
)
expect(ended_again["ended_at"] == ended["ended_at"], "ending is idempotent")

status, _ = call("DELETE", photo["url"], token=token)
expect(status == 204, f"photo delete status {status}")
print("parking records ok")

# M4 backups: status is readable, a manual snapshot is created, and the new
# file appears in the list.
status, backups = call("GET", "/api/v1/backups", token=token)
expect(status == 200 and isinstance(backups.get("items"), list),
       f"backup status {status}")
expect(isinstance(backups.get("keep"), int) and backups["keep"] >= 1,
       "backup keep is reported")
status, snapshot = call("POST", "/api/v1/backups", token=token)
expect(status == 201 and snapshot.get("name", "").startswith("parkqr-"),
       f"create backup status {status}")
status, backups = call("GET", "/api/v1/backups", token=token)
expect(any(item["name"] == snapshot["name"] for item in backups["items"]),
       "created backup is listed")
print("backups ok")

# Code lifecycle: rotate invalidates the old QR, disable/enable works, and the
# vehicle-wide pause hides the public page without deleting data.
status, rotated = call(
    "POST", f"/api/v1/vehicles/{vehicle['id']}/qrcodes/rotate", token=token
)
expect(status == 200 or status == 201, f"rotate status {status}")
new_code = rotated["code"]
expect(new_code != code, "rotate issues a new code")
status, _ = call("GET", f"/api/public/v1/codes/{code}")
expect(status == 404, "rotated-out code is no longer public")
status, _ = call("GET", f"/api/public/v1/codes/{new_code}")
expect(status == 200, "new code is public")

status, disabled = call(
    "PATCH",
    f"/api/v1/vehicles/{vehicle['id']}/qrcodes/{new_code}",
    {"status": "disabled"},
    token,
)
expect(status == 200 and disabled["status"] == "disabled", "owner can disable a code")
status, _ = call("GET", f"/api/public/v1/codes/{new_code}")
expect(status == 404, "disabled code is not public")
status, enabled = call(
    "PATCH",
    f"/api/v1/vehicles/{vehicle['id']}/qrcodes/{new_code}",
    {"status": "active"},
    token,
)
expect(status == 200 and enabled["status"] == "active", "owner can re-enable a code")
status, _ = call("GET", f"/api/public/v1/codes/{new_code}")
expect(status == 200, "re-enabled code is public again")

status, paused = call(
    "PATCH", f"/api/v1/vehicles/{vehicle['id']}", {"call_enabled": False}, token
)
expect(status == 200 and paused["vehicle"]["call_enabled"] is False,
       "owner can pause scanning")
status, _ = call("GET", f"/api/public/v1/codes/{new_code}")
expect(status == 404, "paused vehicle hides its codes")
status, resumed = call(
    "PATCH", f"/api/v1/vehicles/{vehicle['id']}", {"call_enabled": True}, token
)
expect(status == 200 and resumed["vehicle"]["call_enabled"] is True,
       "owner can resume scanning")
print("code lifecycle ok")

status, bad = call("GET", f"/api/public/v1/requests/{request_id}?token=wrong")
expect(status == 404, "wrong visitor token is rejected")
print("visitor token check ok")

print("ALL OK")
