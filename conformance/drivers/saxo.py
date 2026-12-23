"""
What WATA's services do with Saxo, asked for over HTTP, one thing at a time: the login, the client and the stream of src/,
put together as the trader and the position monitor put them. ``wata-saxo``, beside, is the same in Go. A test starts it
in the place of a service (``Place.start("trader", program="saxo")``), with its role and its key.

    POST /do    {"do": "buy", "uic": 211, ...}    -> {"gave": ...} or {"raised": "its kind: its words"}
    GET  /told  what the stream told, and how it is
"""

import asyncio
import os

import uvicorn
from fastapi import FastAPI, Request

import src.saxo_openapi.endpoints.referencedata as rd
import src.saxo_openapi.endpoints.rootservices as rs
import src.saxo_openapi.endpoints.trading as tr
from src.configuration import ConfigurationManager
from src.database.postgres import PostgresConnectionManager
from src.logging_helper import setup_logging
from src.saxo_authen import SaxoAuth
from src.saxo_streaming.client import SaxoStreamClient
from src.trade.async_services import AsyncOrderService, AsyncPositionService, AsyncSaxoApiClient
from src.trader import get_account_info_async
from src.vault import loader as vault


class Driver:
    def __init__(self):
        self.positions, self.prices, self.tells = [], {}, 0
        self.stream = self.running = None
        self.slow = 0.0

    async def start(self) -> None:
        self.config = ConfigurationManager(os.environ["WATA_CONFIG_PATH"])
        setup_logging(self.config, "wata-saxo")
        rows = PostgresConnectionManager.from_config(self.config)
        await rows.connect()
        await vault.load(self.config, os.environ["WATA_APP_ROLE"], db=rows)
        await rows.close()
        self.auth = SaxoAuth(self.config)
        self.client = AsyncSaxoApiClient(self.config, self.auth)

    async def do(self, do: str, asked: dict):
        try:
            return {"gave": await getattr(self, f"do_{do}")(**asked)}
        except Exception as e:
            return {"raised": f"{type(e).__name__}: {e}"}

    # ── the login ──

    async def do_token(self):
        return await asyncio.to_thread(self.auth.get_token)

    async def do_login(self):
        status = await asyncio.to_thread(self.auth.get_token_status)
        return {"refused": self.auth.last_refresh_error, "lapses": status.get("refresh_token_expires_at")}

    # ── the client ──

    async def do_account(self):
        account = await get_account_info_async(self.client)
        self.account, self.client_key = account.AccountKey, account.ClientKey
        self.orders = AsyncOrderService(self.client, self.account, self.client_key)
        self.held = AsyncPositionService(self.client, self.orders, self.config, self.account, self.client_key)
        return [self.account, self.client_key]

    async def do_spending(self):
        return await self.held.get_spending_power()

    async def do_worth(self):
        return await self.held.get_current_account_balance()

    async def do_positions(self):
        return (await self.held.get_open_positions())["Data"]

    async def do_closed(self, top, skip):
        closed = [row["ClosedPosition"] for row in (await self.held.get_closed_positions(top, skip))["Data"]]
        return [[one["OpeningPositionId"], one["Amount"], one["OpenPrice"], one["ClosingPrice"], one["ProfitLossOnTrade"]] for one in closed]

    async def do_working(self):
        return [[one["OrderId"], one["BuySell"], one["Uic"]] for one in await self.held.get_open_orders()]

    async def do_order(self, side, uic, amount):
        return (await self.orders.place_market_order(uic, "MiniFuture", amount, side))["OrderId"]

    async def do_stop(self, position, uic, amount, price):
        return await self.orders.place_related_stop_order(position, uic, "MiniFuture", amount, price, "StopIfTraded")

    async def do_cancel(self, orders):
        cancelled, why = await self.orders.cancel_order_with_reason(orders)
        if not cancelled:
            return f"not cancelled: {why}"

    async def do_level(self):
        return (await self.client.request(rs.sessions.GetSessionCapabilities()))["TradeLevel"]

    async def do_full(self):
        await self.client.request(rs.sessions.PatchSessionCapabilities({"TradeLevel": "FullTradingAndChat"}))

    async def do_instruments(self, keywords):
        asked = rd.instruments.Instruments({"$top": 60, "AccountKey": self.account, "Keywords": keywords, "UnderlyingUics": "4910"})
        return (await self.client.request(asked))["Data"]

    async def do_quotes(self, uics):
        return (await self.client.request(tr.infoprices.InfoPrices({"AccountKey": self.account, "Uics": uics, "AssetType": "MiniFuture"})))["Data"]

    # ── the stream ──

    async def do_stream(self, positions, authorise):
        async def told(held):
            self.tells += 1
            await asyncio.sleep(self.slow)
            self.positions = list(held.values())

        async def quoted(definition, rows, context):
            self.prices[definition["reference_id"]] = rows

        self.stream = SaxoStreamClient(
            api_client=self.client, account_key=self.account, client_key=self.client_key, on_positions_update=told if positions else None,
            environment=self.config.get_config_value("saxo_auth.env", "live"), access_token_getter=lambda: self.auth.get_token(), refresh_rate_ms=1000,
            reconnect_delay=0.2, max_reconnect_delay=1.0, reauth_interval_seconds=authorise, on_info_price_subscription_update=quoted)
        self.running = asyncio.create_task(self.stream.start())

    async def do_follow(self, wanted):
        await self.stream.set_subscriptions([
            {"reference_id": name, "asset_type": "MiniFuture", "uics": uics, "field_groups": ["Quote"]} for name, uics in wanted.items()])

    async def do_forget(self, positions):
        return self.stream.forget_positions(positions)

    async def do_slowly(self, seconds):
        self.slow = seconds

    async def do_end(self):
        await self.stream.stop()

    def told(self) -> dict:
        stream = self.stream
        return {
            "positions": self.positions, "prices": self.prices, "tells": self.tells, "connected": stream.connected,
            "subscriptions": [stream.active_subscription_count, stream.desired_subscription_count], "ended": self.running.done(),
        }


driver, app = Driver(), FastAPI()


@app.post("/do")
async def do(request: Request):
    asked = await request.json()
    return await driver.do(asked.pop("do"), asked)


@app.get("/told")
async def told():
    return driver.told()


@app.on_event("startup")
async def start():
    await driver.start()


if __name__ == "__main__":
    uvicorn.run(app)
