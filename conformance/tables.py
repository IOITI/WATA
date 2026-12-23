"""
WATA's Python at work on a database, one call at a time: what the Go tests of ``internal/postgres`` set their own calls
beside (``internal/postgres/postgrestest`` starts it).

    python -m conformance.tables <address> <schema>

A line asks for a call, and a line answers it:

    {"call": "src.database.postgres:AsyncDbRiskStateManager.pause_entries", "with": [{"$moment": "2026-12-23T09:00:00+00:00"}]}
    {"gave": null}

A method is that of an object made on the database, once for what it is made of besides ("of"); a function takes the
database first. "with" are the arguments, "by" those given by their names. What a call raises is answered as {"raised":
{"type": "DataError", "words": "..."}}. JSON has no moment and no day: they are {"$moment": ...} and {"$day": ...} both ways.
An argument may also be a constant of WATA's, a statement for one: {"$constant": "src.mq_telegram.commands:SIGNALS_SQL"}.
"""

import asyncio
import datetime
import functools
import importlib
import inspect
import json
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path[:0] = [path for path in (ROOT, os.path.join(ROOT, "src")) if path not in sys.path]


def read(value):
    """An argument as the services give it."""
    if isinstance(value, list):
        return [read(item) for item in value]
    if not isinstance(value, dict):
        return value
    if "$moment" in value:
        return datetime.datetime.fromisoformat(value["$moment"])
    if "$day" in value:
        return datetime.date.fromisoformat(value["$day"])
    if "$constant" in value:
        module, _, name = value["$constant"].partition(":")
        return getattr(importlib.import_module(module), name)
    return {key: read(item) for key, item in value.items()}


def written(value):
    """What a call gave, as JSON can hold it."""
    if isinstance(value, datetime.datetime):
        return {"$moment": value.astimezone(datetime.timezone.utc).isoformat()}
    if isinstance(value, datetime.date):
        return {"$day": value.isoformat()}
    if isinstance(value, dict):
        return {str(key): written(item) for key, item in value.items()}
    if isinstance(value, (list, tuple)):
        return [written(item) for item in value]
    return value


class Settings:
    """A configuration that holds what it is given."""

    def __init__(self, values: dict):
        self._values = values

    def get_config_value(self, path: str, default=None):
        return self._values.get(path, default)


class Python:
    """The objects of WATA that reach the database, each made on it as the services make it."""

    def __init__(self, address: str, schema: str):
        from src.database.postgres import PostgresConnectionManager

        self._address, self._settings = address, {"search_path": schema}
        self.db = PostgresConnectionManager(address, 1, 4, server_settings=self._settings)
        self._made = {}

    async def _connect(self):
        import asyncpg

        return await asyncpg.connect(self._address, server_settings=self._settings)

    def _make(self, kind, of: dict):
        if kind.__name__ == "DbTokenStore":
            from src.saxo_authen.token_store import DatabaseThread

            return kind(DatabaseThread(self._connect), **of)
        if kind.__name__ == "AssetRows":
            return kind(prices_root="", db=self.db)
        if kind.__name__ == "AdminSaxo":
            return kind(reader=self.db, writer=self.db, config_manager=Settings(of["settings"]), keys_dir=of["keys_dir"], environ={})
        return kind(self.db, **of)

    def named(self, call: str, of: dict):
        """What ``call`` names, its object made if it is a method."""
        module, _, path = call.partition(":")
        owner, _, method = path.partition(".")
        found = getattr(importlib.import_module(module), owner)
        if not method:
            return functools.partial(found, self.db)
        key = (call.rpartition(".")[0], json.dumps(of, sort_keys=True))
        if key not in self._made:
            self._made[key] = self._make(found, of)
        return getattr(self._made[key], method)

    async def answered(self, line: str) -> dict:
        asked = json.loads(line)
        try:
            gave = self.named(asked["call"], asked.get("of", {}))(*read(asked.get("with", [])), **read(asked.get("by", {})))
            return {"gave": written(await gave if inspect.isawaitable(gave) else gave)}
        except Exception as e:
            return {"raised": {"type": type(e).__name__, "words": str(e)}}


async def main() -> None:
    python = Python(*sys.argv[1:3])
    await python.db.connect()
    loop = asyncio.get_running_loop()
    while line := await loop.run_in_executor(None, sys.stdin.readline):
        print(json.dumps(await python.answered(line), ensure_ascii=False), flush=True)
    await python.db.close()


if __name__ == "__main__":
    asyncio.run(main())
