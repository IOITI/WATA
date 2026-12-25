"""
A stand-in for LuxAlgo: its MCP server, the development admin's made-up Library (admin_ui/dev/fake_luxalgo.py) served by
the MCP SDK itself, and the authorisation server the admin signs in to. Which token a call bears says whether it is signed
in.

A program is led to it by ``WATA_LUXALGO_API``: the Python by conformance/run_python.py, and the Go when it is built with
the tag ``conformance``. A Go program as it is shipped does not read it. The metadata names LuxAlgo's own addresses, which
both sides hold what they are told to.
"""

import base64
import json
import os
import sys
import threading
import time
import urllib.parse

import uvicorn

from conformance.harness import ROOT

sys.path.append(os.path.join(ROOT, "admin_ui", "dev"))

ISSUER = "https://app.luxalgo.com/api/auth"
METADATA = {
    "issuer": ISSUER, "authorization_endpoint": f"{ISSUER}/oauth2/authorize", "token_endpoint": f"{ISSUER}/oauth2/token",
    "registration_endpoint": f"{ISSUER}/oauth2/register", "revocation_endpoint": f"{ISSUER}/oauth2/revoke",
    "code_challenge_methods_supported": ["S256"],
}


def identity(claims: dict) -> str:
    part = base64.urlsafe_b64encode(json.dumps(claims).encode()).decode().rstrip("=")
    return f"e30.{part}.not-checked"


class LuxAlgo:
    """The server, from ``with LuxAlgo() as server`` on, at a port of this machine."""

    def __init__(self):
        import fake_luxalgo

        self.sign_in = fake_luxalgo.FakeSignIn()
        self._mcp = fake_luxalgo.server(self.sign_in).streamable_http_app(host="127.0.0.1")
        self.forms: list[tuple[str, object]] = []  # what the sign-in was sent, by the end of its path
        self.called: list[tuple[str, dict]] = []  # the tools called, and what with
        self.tokens = 0
        self.address = ""

    def __enter__(self):
        config = uvicorn.Config(self._app, host="127.0.0.1", port=0, log_level="error", lifespan="on", interface="asgi3")
        self._server = uvicorn.Server(config)
        self._thread = threading.Thread(target=self._server.run, daemon=True)
        self._thread.start()
        limit = time.monotonic() + 20
        while not self._server.started:
            assert time.monotonic() < limit, "the stand-in for LuxAlgo did not start"
            time.sleep(0.02)
        self.address = "http://127.0.0.1:%d" % self._server.servers[0].sockets[0].getsockname()[1]
        return self

    def __exit__(self, *_):
        self._server.should_exit = True
        self._thread.join(10)

    async def _app(self, scope, receive, send):
        if scope["type"] != "http":
            return await self._mcp(scope, receive, send)
        body, more = b"", True
        while more:
            message = await receive()
            body, more = body + message.get("body", b""), message.get("more_body", False)
        path = scope["path"]
        if path.startswith("/api/auth/"):
            return await self._auth(path.rpartition("/")[2], scope, body, send)
        headers = dict(scope["headers"])
        bearer = headers.get(b"authorization", b"").decode()
        self.sign_in.signed_in_at = time.time() if bearer.startswith("Bearer made-up-access-") else None
        if body:
            said = json.loads(body)
            if said.get("method") == "tools/call":
                self.called.append((said["params"]["name"], said["params"].get("arguments")))
        given = [{"type": "http.request", "body": body, "more_body": False}]

        async def again():
            return given.pop() if given else await receive()

        return await self._mcp(scope, again, send)

    async def _auth(self, name: str, scope, body: bytes, send):
        status, answer = 200, {}
        if name == "oauth-authorization-server":
            answer = METADATA
        elif name == "authorize":  # as if the operator had said yes on its page: straight back
            asked = dict(urllib.parse.parse_qsl(scope["query_string"].decode()))
            back = urllib.parse.urlencode({"code": "made-up-code-0001", "state": asked["state"], "iss": ISSUER})
            await send({"type": "http.response.start", "status": 302, "headers": [(b"location", f"{asked['redirect_uri']}?{back}".encode()), (b"content-length", b"0")]})
            return await send({"type": "http.response.body", "body": b""})
        elif name == "register":
            self.forms.append((name, json.loads(body)))
            status, answer = 201, {"client_id": "client-1"}
        else:
            form = dict(urllib.parse.parse_qsl(body.decode()))
            self.forms.append((name, form))
            if name == "token" and form.get("code") == "a-code-refused":
                status, answer = 400, {"error": "invalid_grant", "error_description": "The code was used"}
            elif name == "token":
                self.tokens += 1
                answer = {"access_token": f"made-up-access-{self.tokens}", "refresh_token": f"made-up-refresh-{self.tokens}",
                          "expires_in": 3600, "id_token": identity({"email": "someone@example.com"})}
        written = json.dumps(answer).encode()
        await send({"type": "http.response.start", "status": status,
                    "headers": [(b"content-type", b"application/json"), (b"content-length", str(len(written)).encode())]})
        await send({"type": "http.response.body", "body": written})
