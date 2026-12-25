"""
The web server from outside: TradingView's webhook, the other services' signals, the trader's long poll.

Each test uses an index of its own name, so that they share one server.
"""

import json
import re
import threading
import time
import uuid
from datetime import datetime, timedelta, timezone

import httpx
import pytest

from conformance.harness import ONE_EACH

ROLE = "web_server"
WEBHOOK, WEBHOOK_BEFORE, INTERNAL = "webhook-token-of-the-tests", "webhook-token-of-before", "internal-token-of-the-tests"
UUID = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")


@pytest.fixture(scope="module")
def server(place):
    now = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    place.seal("webhook.token", {"token": WEBHOOK, "previous": WEBHOOK_BEFORE, "rotated_at": now})
    place.seal("internal.token", {"token": INTERNAL})
    return place.start(ROLE, changes={
        "trade.rules.allowed_indices.indice_ids": {"theirs": "1", "alerts": "2"},
        "trade.config.signal_sources": {"theirs": "engine", "alerts": "tradingview"},
    }).listening()


@pytest.fixture(scope="module")
def web(server):
    with httpx.Client(base_url=server.url, timeout=10, limits=ONE_EACH) as client:
        yield client


def moment(seconds: float = 0) -> str:
    return (datetime.now(timezone.utc) + timedelta(seconds=seconds)).strftime("%Y-%m-%dT%H:%M:%SZ")


def signal(indice: str, action: str = "long", at: float = 0, **more) -> dict:
    return {"action": action, "indice": indice, "signal_timestamp": moment(at), "alert_timestamp": moment(), **more}


def alert(web, body, token: str | None = WEBHOOK, **settings):
    return web.post("/webhook", params={} if token is None else {"token": token}, json=body, **settings)


def bearer(token: str = INTERNAL, **headers) -> dict:
    return {"Authorization": f"Bearer {token}", **headers}


def sent(web, body, **headers):
    return web.post("/internal/signal", json=body, headers=bearer(**headers))


def latest(web, **params) -> list[dict]:
    answer = web.get("/latest-signals", params=params, headers=bearer())
    assert answer.status_code == 200
    return answer.json()


def kept(web, indice: str) -> list[dict]:
    return [found for found in latest(web) if found["indice"] == indice]


def the_newest(web) -> int:
    return max((found["seq"] for found in latest(web)), default=0)


# ── TradingView's webhook ──


def test_an_alert_is_stored_and_read_as_it_came(web):
    body = signal("été-1", confidence=1.5)
    answer = alert(web, body)
    assert answer.status_code == 200 and answer.headers["content-type"] == "application/json"
    signal_uuid = answer.json()["signal_uuid"]
    assert UUID.fullmatch(signal_uuid) and answer.text == f'{{"status":"success","signal_uuid":"{signal_uuid}"}}'
    [found] = kept(web, "été-1")
    assert list(found) == ["action", "indice", "signal_uuid", "signal_timestamp", "alert_timestamp", "received_timestamp", "confidence", "seq"]
    assert re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z", found["received_timestamp"])
    assert found == {**body, "signal_uuid": signal_uuid, "received_timestamp": found["received_timestamp"], "seq": found["seq"]}
    raw = web.get("/latest-signals", headers=bearer()).text  # written in UTF-8, without a space
    assert json.dumps(found, ensure_ascii=False, separators=(",", ":")) in raw


@pytest.mark.parametrize("more", [{}, {"confidence": None}])
def test_a_confidence_not_given_is_left_out(web, more):
    if more:  # null is not a number: refused, never kept as none
        assert alert(web, signal("no-confidence", **more)).status_code == 400
        return
    alert(web, signal("no-confidence"))
    [found] = kept(web, "no-confidence")
    assert "confidence" not in found


@pytest.mark.parametrize("token, status, said", [
    (None, 400, '{"error":"Missing token parameter"}'),
    ("", 400, '{"error":"Missing token parameter"}'),
    ("wrong", 401, '{"error":"Unauthorized"}'),
    ("été", 401, '{"error":"Unauthorized"}'),
    (INTERNAL, 401, '{"error":"Unauthorized"}'),
])
def test_an_alert_without_its_token_is_refused(web, token, status, said):
    answer = alert(web, signal("no-token"), token=token)
    assert (answer.status_code, answer.text) == (status, said)
    assert kept(web, "no-token") == []


def test_the_token_of_before_is_taken_for_its_hour(web):
    assert alert(web, signal("token-before"), token=WEBHOOK_BEFORE).status_code == 200


@pytest.mark.parametrize("wrong", [
    {"action": "buy"}, {"action": None}, {"indice": 5}, {"confidence": 2.5}, {"confidence": -0.1}, {"confidence": True}, {"confidence": "1"},
    {"signal_timestamp": "2026-12-23 10:00:00"}, {"signal_timestamp": 5}, {"alert_timestamp": "2026-12-23T10:00:00+00:00"},
])
def test_what_is_no_signal_is_refused(web, wrong):
    answer = alert(web, {**signal("wrong"), **wrong})
    assert (answer.status_code, answer.text) == (400, '{"error":"Bad Request"}')
    assert kept(web, "wrong") == []


@pytest.mark.parametrize("missing", ["action", "indice", "signal_timestamp", "alert_timestamp"])
def test_a_signal_lacks_nothing(web, missing):
    body = signal("lacking")
    del body[missing]
    assert (alert(web, body).status_code, alert(web, [body]).status_code) == (400, 400)


def test_a_body_that_is_no_json_is_an_error_of_the_server(web):
    answer = web.post("/webhook", params={"token": WEBHOOK}, content=b"long us100")
    assert (answer.status_code, answer.text) == (500, "Internal Server Error")
    assert answer.headers["content-type"].startswith("text/plain")


def test_what_surrounds_a_timestamp_is_let_through_where_it_is_only_kept(web, runtime):
    assert alert(web, {**signal("around"), "alert_timestamp": "at 2026-12-23T10:00:00Z, sharp"}).status_code == 200
    assert kept(web, "around")[0]["alert_timestamp"] == "at 2026-12-23T10:00:00Z, sharp"
    # Its signal_timestamp is read to be compared: there it is a failure of the Python's, refused by the Go; nothing is stored.
    assert alert(web, {**signal("around-2"), "signal_timestamp": "at 2026-12-23T10:00:00Z, sharp"}).status_code == (500 if runtime.name == "python" else 400)
    assert kept(web, "around-2") == []


def test_what_is_added_to_a_signal_is_not_kept(web):
    alert(web, signal("more", price=25_000.5, signal_uuid="mine"))
    [found] = kept(web, "more")
    assert "price" not in found and found["signal_uuid"] != "mine"


def test_a_signal_of_the_future_is_refused(web):
    answer = alert(web, signal("future", at=310))
    assert (answer.status_code, answer.text) == (400, '{"error":"signal_timestamp is ahead of the server\'s clock"}')
    assert alert(web, signal("future", at=280)).status_code == 200


def test_an_older_signal_never_replaces_a_newer(web):
    first = alert(web, signal("older", "long")).json()["signal_uuid"]
    answer = alert(web, signal("older", "short", at=-60))
    said = answer.json()
    assert answer.text == f'{{"status":"superseded","signal_uuid":"{said["signal_uuid"]}","reason":"a newer signal of older is kept"}}'
    assert [found["signal_uuid"] for found in kept(web, "older")] == [first] and said["signal_uuid"] != first


def test_at_one_moment_an_entry_wins_over_a_close(web):
    at = moment()
    same = {"signal_timestamp": at}
    assert alert(web, {**signal("moment", "close-position"), **same}).json()["status"] == "success"
    assert alert(web, {**signal("moment", "short"), **same}).json()["status"] == "success"
    assert alert(web, {**signal("moment", "close-position"), **same}).json()["status"] == "superseded"
    assert kept(web, "moment")[0]["action"] == "short"
    again = alert(web, {**signal("moment", "short"), **same}).json()  # sent again, it is the newest of the two
    assert kept(web, "moment")[0]["signal_uuid"] == again["signal_uuid"]


def test_an_index_of_the_engine_takes_no_alert_and_counts_them(web):
    answer = alert(web, signal("theirs", "short"))
    assert (answer.status_code, answer.text) == (200, '{"status":"ignored","reason":"theirs takes the TA engine\'s signals"}')
    alert(web, signal("theirs", "long"))
    assert kept(web, "theirs") == []
    state = web.get("/internal/webhook", headers=bearer()).json()
    assert state["sources"] == {"theirs": "engine", "alerts": "tradingview"} and list(state) == ["sources", "ignored"]
    counted = state["ignored"]["theirs"]
    assert list(counted) == ["count", "first_at", "last_at", "last_action"]
    assert (counted["count"], counted["last_action"]) == (2, "long") and counted["first_at"] <= counted["last_at"]
    assert sent(web, signal("theirs")).json()["status"] == "success"  # the engine's own, which come inside


@pytest.mark.parametrize("path", ["/webhook", "/nowhere"])
def test_an_address_of_nobody_s_is_refused(web, path):
    for forwarded, status in (("203.0.113.9", 500), ("203.0.113.9, 127.0.0.1", 500), ("127.0.0.1, 203.0.113.9", None)):
        answer = web.post(path, params={"token": WEBHOOK}, json=signal("address"), headers={"X-Forwarded-For": forwarded})
        if status:
            assert (answer.status_code, answer.text) == (status, "Internal Server Error")
        else:
            assert answer.status_code in (200, 404)


# ── The other services ──


@pytest.mark.parametrize("method, path", [("GET", "/latest-signals"), ("POST", "/internal/signal"), ("POST", "/internal/warm"), ("GET", "/internal/webhook")])
def test_the_inside_asks_for_its_own_token(web, method, path):
    body = {"json": signal("bearer")} if method == "POST" else {}
    away = {"X-Forwarded-For": "203.0.113.9"}  # the address is not looked at inside
    for headers, said in ((away, '{"detail":"Not authenticated"}'), ({**away, "Authorization": "Basic x"}, '{"detail":"Not authenticated"}'),
                          (bearer("wrong") | away, '{"detail":"Unauthorized"}'), (bearer(WEBHOOK) | away, '{"detail":"Unauthorized"}')):
        answer = web.request(method, path, headers=headers, **body)
        assert (answer.status_code, answer.text) == (401, said)
    assert web.request(method, path, headers=bearer() | away, **body).status_code == 200


def test_a_signal_sent_again_under_its_key_is_stored_once(web):
    first = sent(web, signal("keyed", "long"), **{"X-WATA-Signal-Key": "a1b2:17"}).json()
    assert list(first) == ["status", "signal_uuid"]
    answer = sent(web, signal("keyed", "long"), **{"x-wata-signal-key": "a1b2:17"})
    assert answer.text == f'{{"status":"success","signal_uuid":"{first["signal_uuid"]}","repeated":true}}'
    [found] = kept(web, "keyed")
    assert found["signal_uuid"] == first["signal_uuid"]
    assert sent(web, signal("keyed", "long"), **{"X-WATA-Signal-Key": "a1b2:18"}).json()["signal_uuid"] != first["signal_uuid"]


def test_a_key_too_long_or_empty_is_none(web):
    for key in ("k" * 201, ""):
        given = {sent(web, signal("no-key"), **{"X-WATA-Signal-Key": key}).json()["signal_uuid"] for _ in range(2)}
        assert len(given) == 2
    assert len({sent(web, signal("no-key"), **{"X-WATA-Signal-Key": "k" * 200}).json()["signal_uuid"] for _ in range(2)}) == 1


def test_a_key_whose_signal_was_not_stored_stands_for_nothing(web, runtime):
    broken = {**signal("broken"), "signal_timestamp": "at 2026-12-23T10:00:00Z"}
    assert sent(web, broken, **{"X-WATA-Signal-Key": "broken:1"}).status_code == (500 if runtime.name == "python" else 400)
    assert "repeated" not in sent(web, signal("broken"), **{"X-WATA-Signal-Key": "broken:1"}).json()


def test_the_last_256_keys_are_known(web):
    first = sent(web, signal("many"), **{"X-WATA-Signal-Key": "many:0"}).json()["signal_uuid"]
    for number in range(1, 256):
        sent(web, signal("many"), **{"X-WATA-Signal-Key": f"many:{number}"})
    assert sent(web, signal("many"), **{"X-WATA-Signal-Key": "many:0"}).json().get("repeated")  # asked again, it is the newest
    for number in range(256, 512):
        sent(web, signal("many"), **{"X-WATA-Signal-Key": f"many:{number}"})
    assert sent(web, signal("many"), **{"X-WATA-Signal-Key": "many:0"}).json()["signal_uuid"] != first


@pytest.mark.parametrize("body, status, said", [
    ({"action": "buy"}, 400, '{"error":"Bad Request"}'),
    ({"at": 310}, 400, '{"error":"signal_timestamp is ahead of the server\'s clock"}'),
])
def test_a_signal_from_inside_is_checked_too(web, body, status, said):
    answer = sent(web, signal("inside", body.pop("action", "long"), **body))
    assert (answer.status_code, answer.text) == (status, said)


def test_a_rehearsal_keeps_nothing_and_ends_no_poll(web):
    before = the_newest(web)
    found, took = [], []

    def poll():
        started = time.monotonic()
        found.append(latest(web, after=before, wait_ms=700))
        took.append(time.monotonic() - started)

    waiting = threading.Thread(target=poll)
    waiting.start()
    for _ in range(5):
        time.sleep(0.05)
        answer = web.post("/internal/warm", json=signal("warm", "daily_stats"), headers=bearer(**{"X-WATA-Signal-Key": "warm:1"}))
        assert (answer.status_code, answer.text) == (200, '{"status":"warm"}')
    waiting.join()
    assert found == [[]] and took[0] >= 0.69  # an empty answer before its time would slow the trader down for good
    assert kept(web, "warm") == [] and the_newest(web) == before
    assert web.post("/internal/warm", json={"action": "long"}, headers=bearer()).status_code == 400


# ── The trader's poll ──


def test_a_poll_is_answered_the_moment_a_signal_comes(web):
    before = the_newest(web)
    found = []

    def poll():
        found.append((latest(web, after=before, wait_ms=5000), time.monotonic()))

    waiting = threading.Thread(target=poll)
    waiting.start()
    time.sleep(0.3)
    came = time.monotonic()
    given = sent(web, signal("polled", "short")).json()["signal_uuid"]
    waiting.join()
    [(signals, answered)] = found
    assert [one["signal_uuid"] for one in signals] == [given] and signals[0]["seq"] == before + 1
    assert answered - came < 0.5


def test_a_poll_with_nothing_to_wait_for_answers_at_once(web):
    sent(web, signal("at-once"))
    newest = the_newest(web)
    started = time.monotonic()
    assert latest(web, after=newest) == [] and latest(web, after=newest, wait_ms=-5) == []
    assert [one["seq"] for one in latest(web, after=newest - 1, wait_ms=5000)] == [newest]
    # A place kept from before a restart: everything is new to it.
    assert latest(web, after=newest + 1000, wait_ms=5000) == latest(web)
    assert time.monotonic() - started < 1


def test_the_signals_come_in_the_order_their_index_was_first_seen(web):
    for indice in ("order-b", "order-a", "order-b"):
        sent(web, signal(indice))
    names = [found["indice"] for found in latest(web) if found["indice"].startswith("order-")]
    assert names == ["order-b", "order-a"]


@pytest.mark.parametrize("params, where, given", [({"after": "x"}, "after", "x"), ({"after": 1, "wait_ms": "1.5"}, "wait_ms", "1.5")])
def test_a_place_that_is_no_number_is_refused(web, params, where, given):
    answer = web.get("/latest-signals", params=params, headers=bearer())
    assert answer.status_code == 422
    assert answer.json() == {"detail": [{"type": "int_parsing", "loc": ["query", where], "input": given,
                                         "msg": "Input should be a valid integer, unable to parse string as an integer"}]}


def test_a_path_that_is_not_there_and_a_method_not_taken(web):
    answer = web.get("/nowhere")
    assert (answer.status_code, answer.text) == (404, '{"detail":"Not Found"}')
    answer = web.get("/webhook")
    assert (answer.status_code, answer.text, answer.headers["allow"]) == (405, '{"detail":"Method Not Allowed"}', "POST")


# ── What it writes down, its start, its stop ──


def test_its_log_says_what_came_and_no_token(place, server, web):
    body = signal("logged", "long")
    signal_uuid = alert(web, body).json()["signal_uuid"]
    alert(web, body, token="a-wrong-token-of-the-tests")
    log = place.log("wata-api")
    lines = log.splitlines()
    assert re.fullmatch(r"\d{4}-\d\d-\d\d \d\d:\d\d:\d\d,\d{3} - INFO - root - -{32} Started wata-api application", lines[0])
    assert " - INFO - root - WATA Web-server API is running" in log
    [stored] = {line for line in lines if signal_uuid in line}  # Python writes each line twice: its entry loads itself again
    [found] = kept(web, "logged")
    assert stored.split(" - ", 3)[1:] == ["INFO", "root", (
        f"Stored signal for indice=logged: {{'action': 'long', 'indice': 'logged', 'signal_uuid': '{signal_uuid}', "
        f"'signal_timestamp': '{body['signal_timestamp']}', 'alert_timestamp': '{body['alert_timestamp']}', "
        f"'received_timestamp': '{found['received_timestamp']}', 'seq': {found['seq']}}}")]
    assert f"Received data from 127.0.0.1 : {body}" in log and "Token verification failed: Unauthorized" in log
    for secret in (WEBHOOK, WEBHOOK_BEFORE, INTERNAL):
        assert secret not in log and secret not in server.output()


def test_without_a_token_every_request_is_refused_and_the_log_says_so(place):
    other = place.start(ROLE, environment={"WATA_KEYS_DIR": place.folder}).listening()  # no key there: the rows cannot be opened
    with httpx.Client(base_url=other.url) as web:
        assert alert(web, signal("closed")).status_code == 401
        assert web.get("/latest-signals", headers=bearer()).status_code == 401
    log = place.log("wata-api")
    assert "No token for TradingView's webhook: every request of theirs is refused until one is set" in log
    assert "cannot be opened by the web_server service" in log


def test_it_stops_at_once(place):
    other = place.start(ROLE).listening()
    with httpx.Client(base_url=other.url) as web:
        assert web.get("/latest-signals", headers=bearer()).status_code == 200  # its connection stays open
        _, took = other.stop()
    assert took < 3


def test_its_stop_never_answers_a_poll_early(place):
    """The trader takes an empty answer that came too soon for a server that cannot wait, and polls slowly until it restarts."""
    other = place.start(ROLE).listening()
    ended = []

    def poll():
        started = time.monotonic()
        try:
            how = httpx.get(f"{other.url}/latest-signals", params={"after": 0, "wait_ms": 2000}, headers=bearer(), timeout=10).text
        except httpx.TransportError:
            how = "cut"
        ended.append((how, time.monotonic() - started))

    waiting = threading.Thread(target=poll)
    waiting.start()
    time.sleep(0.3)
    other.stop()
    waiting.join()
    [(how, after)] = ended
    assert how == "cut" or (how == "[]" and after >= 1.99)
