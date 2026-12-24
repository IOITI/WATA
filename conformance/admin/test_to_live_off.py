"""With the editor switched off, a run's difference from WATA is still read, and nothing of it is previewed nor saved."""

SETTINGS = {"admin.config_edit_enabled": False}
PATH = "/api/backtests/20261001-100000-000000/to-live"


def test_a_difference_is_read_and_not_applied(bench):
    bench.get(PATH, status=404)  # reading is not held back: no such run
    bench.post(f"{PATH}/preview", {"settings": ["stoploss_percent"]}, status=403)
    bench.post(f"{PATH}/apply", {"settings": ["stoploss_percent"], "revision": "x"}, status=403)
