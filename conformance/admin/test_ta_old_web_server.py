"""A web server that does not say which signals an index takes (before v0.48.0, or gone): no rule goes live beside it."""

from conformance.admin import ta
from conformance.admin.test_ta import SETTINGS, Rules  # noqa: F401 (the bench reads SETTINGS)
from conformance.fakes.scripted import Answer


def made(place):
    ta.files(place)
    ta.feed(place)


def test_a_rule_does_not_go_live(bench):
    rules = Rules(bench)
    # No such address: what it takes is not known, TradingView's alerts for all the admin can tell.
    for answer, why in ((Answer(404, {"detail": "Not Found"}), "takes TradingView's signals"), (Answer(500, {"detail": "broken"}), "does not say which signals")):
        bench.web_server.answers("webhook", answer)
        said = rules.switch("ready", "live", status=409, body={"force": True}).json()["detail"]
        assert why in said and rules.kept("ready")["mode"] == "shadow", said
