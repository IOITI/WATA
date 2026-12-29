"""The programs that no service is: each test builds those it runs."""

import pytest

from conformance.harness import Programs


@pytest.fixture(scope="session")
def programs() -> Programs:
    """No service is started on the server of these tests."""
    return Programs("")
