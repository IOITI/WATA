"""Where the admin listens: where its settings say, or behind the Go front (``WATA_ADMIN_BEHIND``) on this machine alone."""

import runpy
from unittest.mock import MagicMock

import pytest


@pytest.mark.parametrize("behind, where", [
    (None, {"host": "0.0.0.0", "port": 8082}),
    ("41234", {"host": "127.0.0.1", "port": 41234, "forwarded_allow_ips": "127.0.0.1"}),
])
def test_behind_the_front_the_admin_listens_to_it_alone(monkeypatch, behind, where):
    import uvicorn

    import src.admin.app
    import src.admin.context
    import src.configuration
    import src.logging_helper

    served = MagicMock()
    context = MagicMock()
    context.settings.api_host, context.settings.api_port = "0.0.0.0", 8082
    monkeypatch.setattr(uvicorn, "run", served)
    monkeypatch.setattr(src.admin.app, "create_app", MagicMock())
    monkeypatch.setattr(src.admin.context, "build_context", MagicMock(return_value=context))
    monkeypatch.setattr(src.configuration, "ConfigurationManager", MagicMock())
    monkeypatch.setattr(src.logging_helper, "setup_logging", MagicMock())
    monkeypatch.setenv("WATA_CONFIG_PATH", "tests/test_config.json")
    if behind:
        monkeypatch.setenv("WATA_ADMIN_BEHIND", behind)
    else:
        monkeypatch.delenv("WATA_ADMIN_BEHIND", raising=False)
    runpy.run_path("src/admin/__init__.py", run_name="__main__")
    given = served.call_args.kwargs
    assert {name: given[name] for name in ("host", "port", "forwarded_allow_ips") if name in given} == where
