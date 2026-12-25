"""What the two consoles say otherwise on purpose is left out of both, and nothing else is."""

import re

import pytest

from conformance.admin import meant


def test_what_is_meant_to_differ_is_left_out_of_both_answers(monkeypatch):
    monkeypatch.setattr(meant, "MEANT", {"/api/positions": ("[].note", "totals.fees", "groups[].trades[].said")})
    python = [{"id": 1, "note": "a"}, {"id": 2}]
    go = [{"id": 1}, {"id": 2, "note": "b"}]

    assert meant.left_out("/api/positions?status=open", python, go) == ([{"id": 1}, {"id": 2}], [{"id": 1}, {"id": 2}])
    [answer] = meant.left_out("/api/positions", {"totals": {"fees": 1, "result": 2}, "groups": [{"trades": [{"said": "x", "n": 1}]}, {}], "note": 3})
    assert answer == {"totals": {"result": 2}, "groups": [{"trades": [{"n": 1}]}, {}], "note": 3}
    assert meant.left_out("/api/orders", python) == (python,)
    assert meant.left_out("/api/positions", None, "text", 5) == (None, "text", 5)


def test_the_words_of_the_go_are_read_as_the_pythons():
    for own, pythons in meant.WORDS:
        assert meant.in_pythons_words(f"a {own}, then b") == f"a {pythons}, then b" and own != pythons
    assert meant.in_pythons_words("nothing of these") == "nothing of these"


@pytest.mark.parametrize("what, places", meant.MEANT.items())
def test_each_place_is_written_as_one(what, places):
    assert "?" not in what
    for place in places:
        assert re.fullmatch(r"(\[\]\.)*[a-z0-9_]+(\[\])*(\.[a-z0-9_]+(\[\])*)*", place) and not place.endswith("[]"), place
