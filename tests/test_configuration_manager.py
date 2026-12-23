import pytest
import json
import os
from unittest.mock import patch, mock_open
from src.configuration import ConfigurationManager

class TestConfigurationManager:

    @patch("os.path.exists", return_value=True)
    @patch("builtins.open", new_callable=mock_open, read_data='{"logging": {"level": "DEBUG"}, "rabbitmq": {"host": "localhost"}}')
    def test_load_config_valid(self, mock_file, mock_exists):
        with patch.object(ConfigurationManager, 'validate_config', return_value=None):
            config_manager = ConfigurationManager("dummy_path")
            assert config_manager.config_data["logging"]["level"] == "DEBUG"
            assert config_manager.config_data["rabbitmq"]["host"] == "localhost"

    @patch("os.path.exists", return_value=False)
    def test_load_config_file_not_found(self, mock_exists):
        with pytest.raises(FileNotFoundError):
            ConfigurationManager("dummy_path")

    @patch("os.path.exists", return_value=True)
    @patch("builtins.open", new_callable=mock_open, read_data='{"logging": {"level": "DEBUG" "rabbitmq": {"host": "localhost"}}')  # Malformed JSON
    def test_load_config_malformed_json(self, mock_file, mock_exists):
        with pytest.raises(json.JSONDecodeError):
            ConfigurationManager("dummy_path")

    @patch("os.path.exists", return_value=True)
    @patch("builtins.open", new_callable=mock_open, read_data='{"logging": {"level": "DEBUG"}, "rabbitmq": {"host": "localhost"}}')
    def test_get_config_value_existing_key(self, mock_file, mock_exists):
        with patch.object(ConfigurationManager, 'validate_config', return_value=None):
            config_manager = ConfigurationManager("dummy_path")
            assert config_manager.get_config_value("logging.level") == "DEBUG"

    @patch("os.path.exists", return_value=True)
    @patch("builtins.open", new_callable=mock_open, read_data='{"logging": {"level": "DEBUG"}, "rabbitmq": {"host": "localhost"}}')
    def test_get_config_value_non_existing_key(self, mock_file, mock_exists):
        with patch.object(ConfigurationManager, 'validate_config', return_value=None):
            config_manager = ConfigurationManager("dummy_path")
            assert config_manager.get_config_value("non.existing.key", default="default_value") == "default_value"

    @patch("os.path.exists", return_value=True)
    @patch("builtins.open", new_callable=mock_open, read_data='{"logging": {"level": "DEBUG"}, "rabbitmq": {"host": "localhost"}}')
    def test_get_logging_config(self, mock_file, mock_exists):
        with patch.object(ConfigurationManager, 'validate_config', return_value=None):
            config_manager = ConfigurationManager("dummy_path")
            assert config_manager.get_logging_config() == {"level": "DEBUG"}

    @patch("os.path.exists", return_value=True)
    @patch("builtins.open", new_callable=mock_open, read_data='{"logging": {"level": "DEBUG"}, "rabbitmq": {"host": "localhost"}}')
    def test_get_rabbitmq_config(self, mock_file, mock_exists):
        with patch.object(ConfigurationManager, 'validate_config', return_value=None):
            config_manager = ConfigurationManager("dummy_path")
            assert config_manager.get_rabbitmq_config() == {"host": "localhost"}


def _config_with_protective_stop(tmp_path, protective_stop):
    with open("tests/test_config.json") as config_file:
        config = json.load(config_file)
    # tests/test_config.json sets the monitor's stop-loss at -20%
    config["trade"]["config"]["position_management"]["protective_stop"] = protective_stop
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))
    return str(path)


class TestProtectiveStopValidation:

    def test_wider_than_the_stoploss_is_accepted(self, tmp_path):
        path = _config_with_protective_stop(tmp_path, {"enabled": True, "percent": -30, "order_type": "StopIfTraded"})

        config_manager = ConfigurationManager(path)

        assert config_manager.get_config_value("trade.config.position_management.protective_stop.percent") == -30

    @pytest.mark.parametrize("percent", [-20, -10, 5, -100, -150])
    def test_not_wider_than_the_stoploss_or_impossible_is_rejected(self, tmp_path, percent):
        path = _config_with_protective_stop(tmp_path, {"enabled": True, "percent": percent})

        with pytest.raises(ValueError, match="Protective stop percentage"):
            ConfigurationManager(path)

    @pytest.mark.parametrize("percent", [None, "-30", True])
    def test_enabled_without_a_numeric_percent_is_rejected(self, tmp_path, percent):
        path = _config_with_protective_stop(tmp_path, {"enabled": True, "percent": percent})

        with pytest.raises(ValueError, match="protective_stop.percent"):
            ConfigurationManager(path)

    def test_disabled_does_not_need_a_percent(self, tmp_path):
        path = _config_with_protective_stop(tmp_path, {"enabled": False})

        ConfigurationManager(path)

    def test_enabled_must_be_a_boolean(self, tmp_path):
        path = _config_with_protective_stop(tmp_path, {"enabled": "yes", "percent": -30})

        with pytest.raises(ValueError, match="protective_stop.enabled"):
            ConfigurationManager(path)

    def test_order_type_must_be_a_string(self, tmp_path):
        path = _config_with_protective_stop(tmp_path, {"enabled": True, "percent": -30, "order_type": 3})

        with pytest.raises(ValueError, match="protective_stop.order_type"):
            ConfigurationManager(path)


@pytest.mark.parametrize("value, accepted", [(True, True), (False, True), ("yes", False), (1, False)])
def test_waiting_for_a_fresh_quote_is_switched_by_a_boolean(tmp_path, value, accepted):
    with open("tests/test_config.json") as config_file:
        config = json.load(config_file)
    config["trade"]["config"]["position_management"]["wait_for_fresh_quote"] = value
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))

    if accepted:
        assert ConfigurationManager(str(path)).get_config_value("trade.config.position_management.wait_for_fresh_quote") is value
    else:
        with pytest.raises(ValueError, match="wait_for_fresh_quote' must be a boolean"):
            ConfigurationManager(str(path))


@pytest.mark.parametrize("value, accepted", [(True, True), (False, True), ("on", False), (1, False)])
def test_judging_positions_on_the_index_between_quotes_is_switched_by_a_boolean(tmp_path, value, accepted):
    with open("tests/test_config.json") as config_file:
        config = json.load(config_file)
    config["trade"]["config"]["position_management"]["index_between_quotes"] = value
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))

    if accepted:
        assert ConfigurationManager(str(path)).get_config_value("trade.config.position_management.index_between_quotes") is value
    else:
        with pytest.raises(ValueError, match="index_between_quotes' must be a boolean"):
            ConfigurationManager(str(path))


@pytest.mark.parametrize("value, accepted", [(True, True), (False, True), ("off", False), (0, False)])
def test_selling_what_a_refused_entry_turned_against_is_switched_by_a_boolean(tmp_path, value, accepted):
    with open("tests/test_config.json") as config_file:
        config = json.load(config_file)
    config["trade"]["config"]["position_management"]["close_on_refused_entry"] = value
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))

    if accepted:
        assert ConfigurationManager(str(path)).get_config_value("trade.config.position_management.close_on_refused_entry") is value
    else:
        with pytest.raises(ValueError, match="close_on_refused_entry' must be a boolean"):
            ConfigurationManager(str(path))


@pytest.mark.parametrize("value, accepted", [(True, True), (False, True), ("true", False), (1, False)])
def test_the_bots_commands_are_switched_by_a_boolean(tmp_path, value, accepted):
    with open("tests/test_config.json") as config_file:
        config = json.load(config_file)
    config.setdefault("reporting", {})["telegram_commands"] = value
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))

    if accepted:
        assert ConfigurationManager(str(path)).get_config_value("reporting.telegram_commands") is value
    else:
        with pytest.raises(ValueError, match="telegram_commands' must be a boolean"):
            ConfigurationManager(str(path))


@pytest.mark.parametrize("margins, refusal", [
    ({}, None),
    ({"funds_retry_percent": 4, "funds_retries": 2}, None),
    ({"funds_retry_percent": 0}, None),
    ({"funds_retry_percent": 2.5, "funds_retries": 3}, None),
    ({"funds_retry_percent": -1}, "funds_retry_percent must be between 0 and 25"),
    ({"funds_retry_percent": 30}, "funds_retry_percent must be between 0 and 25"),
    ({"funds_retry_percent": "4"}, "funds_retry_percent must be between 0 and 25"),
    ({"funds_retries": 4}, "funds_retries must be a whole number from 0 to 3"),
    ({"funds_retries": 1.5}, "funds_retries must be a whole number from 0 to 3"),
    ({"funds_retries": True}, "funds_retries must be a whole number from 0 to 3"),
])
def test_an_order_refused_for_funds_is_sent_again_within_bounds(tmp_path, margins, refusal):
    with open("tests/test_config.json") as config_file:
        config = json.load(config_file)
    config["trade"]["config"]["buying_power"]["safety_margins"].update(margins)
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))

    if refusal is None:
        ConfigurationManager(str(path))
    else:
        with pytest.raises(ValueError, match=refusal):
            ConfigurationManager(str(path))


@pytest.mark.parametrize("section, refusal", [
    ({"full_trading_level": True}, None),
    ({"full_trading_level": False}, None),
    ({}, None),
    ({"full_trading_level": "yes"}, "saxo_session.full_trading_level' must be a boolean"),
    (True, "saxo_session' must be an object"),
])
def test_the_full_level_of_saxos_session_is_switched_by_a_boolean(tmp_path, section, refusal):
    with open("tests/test_config.json") as config_file:
        config = json.load(config_file)
    config["trade"]["config"]["saxo_session"] = section
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))

    if refusal is None:
        ConfigurationManager(str(path))
    else:
        with pytest.raises(ValueError, match=refusal):
            ConfigurationManager(str(path))


@pytest.mark.parametrize("kept, refusal", [
    (("AppKey", "AppSecret"), None),
    # The purge took both out: the app is in PostgreSQL, its addresses stay in the file.
    ((), None),
    (("AppKey",), "Missing required Saxo authentication fields: AppSecret"),
    (("AppSecret",), "Missing required Saxo authentication fields: AppKey"),
])
def test_saxos_app_in_the_file_is_its_key_and_secret_together_or_neither(tmp_path, kept, refusal):
    with open("tests/test_config.json") as config_file:
        config = json.load(config_file)
    app = config["authentication"]["saxo"]["app_config_object"]
    for field in ("AppKey", "AppSecret"):
        if field not in kept:
            del app[field]
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))

    if refusal is None:
        ConfigurationManager(str(path))
    else:
        with pytest.raises(ValueError, match=refusal):
            ConfigurationManager(str(path))


def _config_with_market_timezone(tmp_path, timezone_name):
    with open("etc/config_example.json", encoding="utf-8") as config_file:
        config = json.load(config_file)
    for rule in config["trade"]["rules"]:
        if rule["rule_type"] == "market_hours":
            rule["rule_config"]["timezone"] = timezone_name
    path = tmp_path / "config.json"
    path.write_text(json.dumps(config))
    return str(path)


@pytest.mark.parametrize("timezone_name", ["America/New_York", "Europe/Paris", ""])
def test_the_market_hours_may_name_their_timezone(tmp_path, timezone_name):
    ConfigurationManager(_config_with_market_timezone(tmp_path, timezone_name))


@pytest.mark.parametrize("timezone_name", ["New York", "UTC+1", 5])
def test_a_timezone_the_trader_could_not_read_is_refused(tmp_path, timezone_name):
    with pytest.raises(ValueError, match="timezone must be a timezone name such as America/New_York"):
        ConfigurationManager(_config_with_market_timezone(tmp_path, timezone_name))


def test_the_rules_may_come_in_any_order(tmp_path):
    """The day_trading rule before market_closed_dates stopped every service at its start until v0.115.0."""
    with open("etc/config_example.json", encoding="utf-8") as config_file:
        config = json.load(config_file)
    path = tmp_path / "config.json"
    rules = config["trade"]["rules"]
    for ordered in (rules[::-1], sorted(rules, key=lambda rule: rule["rule_type"] != "day_trading")):
        config["trade"]["rules"] = ordered
        path.write_text(json.dumps(config))
        ConfigurationManager(str(path))
