import glob
import os
import re

import pytest
import yaml

FOLDER = ".github/ISSUE_TEMPLATE"
FORMS = sorted(set(glob.glob(f"{FOLDER}/*.yml")) - {f"{FOLDER}/config.yml"})
# What the repository's own pages are made of, and not its files: they are GitHub's.
GITHUBS = "https://github.com/IOITI/wata/"


def _read(path):
    with open(path) as file:
        return yaml.safe_load(file)


def test_there_are_forms():
    assert [os.path.basename(path) for path in FORMS] == ["fault.yml", "guide.yml"]


@pytest.mark.parametrize("path", FORMS)
def test_a_form_says_first_that_what_is_written_is_public(path):
    """GitHub shows nothing of a form it cannot read, and says nothing of it on the page where one chooses."""
    form = _read(path)
    assert form["name"] and form["description"]
    first, *fields = form["body"]
    assert first["type"] == "markdown"
    assert first["attributes"]["value"].startswith("**This page is public.** Leave out every password, token and key")
    assert len({field["id"] for field in fields}) == len(fields)
    for field in fields:
        assert field["type"] in ("textarea", "input", "dropdown", "checkboxes"), field["id"]
        assert field["attributes"]["label"], field["id"]
    assert any(field.get("validations", {}).get("required") for field in fields)


@pytest.mark.parametrize("path", [*FORMS, f"{FOLDER}/config.yml", "SECURITY.md", "CONTRIBUTING.md"])
def test_what_they_lead_to_is_there(path):
    with open(path) as file:
        text = file.read()
    for file in re.findall(rf"{GITHUBS}blob/main/([\w./-]+)", text):
        assert os.path.exists(file), file
    for file in re.findall(r"\]\((?!https?:)([\w./-]+)", text):
        assert os.path.exists(file), file


def test_a_way_in_is_reported_in_private():
    private = f"{GITHUBS}security/advisories/new"
    assert private in [link["url"] for link in _read(f"{FOLDER}/config.yml")["contact_links"]]
    with open("SECURITY.md") as security:
        assert private in security.read()
