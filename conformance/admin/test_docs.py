"""WATA's documentation in the console: its contents, its pages and their pictures, its search; the same text for Claude."""

import re

from conformance.admin.test_endpoint import answered
from conformance.admin.test_endpoint import tokens  # noqa: F401  Claude's token, made before the first test

SETTINGS = {"admin.mcp_enabled": True}


def pages(bench) -> list[dict]:
    return [page for section in bench.get("/api/docs").json()["sections"] for page in section["pages"]]


def told(bench, page: str, section: str = "") -> str:
    """What Claude is told of a page."""
    answer = answered(bench, "docs_read", {"page": page, "section": section})
    assert not answer.get("isError"), answer
    return answer["content"][0]["text"]


def test_the_contents(bench):
    contents = bench.get("/api/docs").json()
    assert contents["title"] and contents["summary"] and all(section["pages"] for section in contents["sections"]), contents
    assert len({(page["section"], page["page"]) for page in pages(bench)}) == len(pages(bench)) >= 3


def test_every_page_opens_with_what_it_shows(bench):
    before = None
    for listed in pages(bench):
        name = f"{listed['section']}/{listed['page']}"
        page = bench.get(f"/api/docs/pages/{name}").json()
        assert {key: page[key] for key in listed} == listed and page["text"].strip(), name
        assert (page["previous"] and page["previous"]["page"]) == (before and before["page"]), f"what comes before {name}"
        for address in re.findall(r"!\[[^\]]*\]\(([^)]+)\)", page["text"]):
            assert address in page["pictures"], f"{name}: {address}"
        for address, picture in page["pictures"].items():
            for one in (address, picture["dark"]):
                answer = bench.get(one)
                assert answer.headers["cache-control"] == "private, max-age=31536000, immutable", f"{one}: {answer.headers}"
                assert answer.headers["content-type"] in ("image/svg+xml", "image/webp") and answer.content, one
        before = listed
    assert page["next"] is None


def test_what_is_not_there(bench):
    for path, status in (("pages/trading/nowhere", 404), ("pages/nowhere/exits", 404), ("pages/trading", 404), ("pictures/nothing.webp", 404),
                         ("pictures/..%2f..%2fREADME.md", 404), ("search", 422), ("search?q=" + "x" * 201, 422), ("search?q=x&limit=51", 422)):
        bench.get(f"/api/docs/{path}", status=status)


def test_the_search_leads_to_a_part_of_a_page(bench):
    found = bench.get("/api/docs/search?q=trailing%20stop&limit=5").json()["found"]
    assert 1 <= len(found) <= 5 and found[0]["excerpt"], found
    best = found[0]
    text = bench.get(f"/api/docs/pages/{best['section']}/{best['page']}").json()["text"]
    assert best["heading"] is None or f"# {best['heading']}\n" in text, best
    assert bench.get("/api/docs/search?q=zebra").json()["found"] == []


def test_claude_reads_the_same(bench):
    contents = told(bench, "")
    for page in pages(bench):
        name = f"{page['section']}/{page['page']}"
        assert f"- {name}: {page['title']}. {page['summary']}" in contents
        whole = told(bench, name)
        assert whole.startswith(f"# {page['title']}\n\n{page['summary']}\n"), name
        for anchor in re.findall(r"^##+ .* \{#([^}]+)\}$", whole, re.MULTILINE)[:2]:
            assert f"{{#{anchor}}}" in told(bench, name, anchor), f"{name}#{anchor}"
