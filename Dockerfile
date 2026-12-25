# WATA's image: its programs, in Go, the console's pages, and Node for the two files that need it: the TA engine's Pine
# runner, and the checker of TradingView's rules. Node's small image, of the version that admin_ui/.nvmrc names, on the Debian
# that the images before 1.2.0 stood on: it knows the same authorities. Nothing is compiled here: package.sh builds everything
# before.
FROM node:24-trixie-slim

WORKDIR /app

# The authorities that Saxo, Capital.com, Telegram, Anthropic and the backups' bucket are known by: Go reads the system's, and
# this image comes without them.
RUN apt-get update \
    && apt-get install --yes --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

ENV WATA_CONFIG_PATH="/app/etc/config.json"

# Node's own would have Node read whatever it is given. The compose file names each container's program, and an image
# started without one says so.
ENTRYPOINT []

COPY ./src/ta_engine/runner /app/src/ta_engine/runner
COPY ./src/ta_engine/checker /app/src/ta_engine/checker
COPY ./src/admin/static /app/src/admin/static

# Built for the server by go_build.sh. Executable, whatever the playbook made of the files' modes.
COPY --chmod=755 ./bin /app/bin

COPY ./VERSION /app/VERSION
