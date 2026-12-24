"""A web server that does not say which signals an index takes (before v0.48.0, or gone): no rule goes live beside it."""

from conformance.admin import ta
from conformance.admin.test_ta import SETTINGS, Rules  # noqa: F401 (the bench reads SETTINGS)
from conformance.fakes.scripted import Answer


def made(place):
    ta.files(place)
    ta.feed(place)


def answering(bench, answer):
    """The next question of each side about its webhook."""
    for side in (bench.python, bench.go):
        side.web_server.answers("webhook", answer)


def test_a_rule_does_not_go_live(bench):
    rules = Rules(bench)
    # No such address: what it takes is not known, TradingView's alerts for all the admin can tell.
    answering(bench, Answer(404, {"detail": "Not Found"}))
    said = rules.switch("ready", "live", status=409, body={"force": True}).json()["detail"]
    assert "takes TradingView's signals" in said, said
    answering(bench, Answer(500, {"detail": "broken"}))
    said = rules.switch("ready", "live", status=409, body={"force": True}).json()["detail"]
    assert "does not say which signals" in said, said
