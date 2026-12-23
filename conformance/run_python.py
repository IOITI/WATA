"""
A service's Python entry, run as its container runs it (python -u src/<service>/__init__.py), its HTTP server on the
port the tests give: python -m conformance.run_python src/web_server/__init__.py 40123
"""

import os
import runpy
import sys

import uvicorn


def main() -> None:
    entry, port = sys.argv[1], int(sys.argv[2])
    serve = uvicorn.run
    uvicorn.run = lambda app, **settings: serve(app, **{**settings, "host": "127.0.0.1", "port": port})
    sys.argv, sys.path[0] = [entry], os.path.dirname(os.path.abspath(entry))
    runpy.run_path(entry, run_name="__main__")


if __name__ == "__main__":
    main()
