#!/bin/bash
set -euo pipefail

# The release installed is the folder this script is in (/app/wata/<version>/deploy/..): the playbook runs
# the new release's. Nothing is stopped: its images are built beside the ones that run, checked, and only
# then is it named the newest (/app/wata/VERSION). watadeploy then recreates, container by container, what
# it changes, when each one's guards allow (src/release/).
APP_BASE_DIR="/app/wata"
VERSION_DIR="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="$(cat "$VERSION_DIR/VERSION")"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "Error: $VERSION_DIR/VERSION does not name a release: $VERSION" >&2
    exit 1
fi
if [ "$VERSION_DIR" != "$APP_BASE_DIR/$VERSION" ]; then
    echo "Error: the release $VERSION is installed from $APP_BASE_DIR/$VERSION, not from $VERSION_DIR" >&2
    exit 1
fi
# watadeploy runs on the server's own python3, with nothing WATA installs.
if ! python3 -c 'import sys; sys.exit(sys.version_info < (3, 10))'; then
    echo "Error: watadeploy needs python3 3.10 or newer on the server" >&2
    exit 1
fi
# The passwords of the database and of RabbitMQ, from .env: the compose files have no fallback (a password written
# there is public, and the database and the broker were made with it whenever .env had none). Read without running
# the file; refused before anything changes, the running release staying as it is.
env_value() {
    local name="$1"
    [ -f "$APP_BASE_DIR/.env" ] || return 0
    sed -n "s/^[[:space:]]*$name=\(.*\)$/\1/p" "$APP_BASE_DIR/.env" | tail -n 1 \
        | sed -e 's/[[:space:]]*$//' -e "s/^\"\(.*\)\"$/\1/" -e "s/^'\(.*\)'$/\1/"
}
# A password .env must set: refused without it; the fallback of before, known by its digest alone, said and not
# refused (changing it is the operator's, with the market closed: every service connects with it).
required_password() {
    local name="$1" fallback_digest="$2" how="$3" value
    value="$(env_value "$name")"
    if [ -z "$value" ]; then
        echo "Error: $name is not set in $APP_BASE_DIR/.env: nothing was changed, the running release stays." >&2
        echo "  Until v0.104.1 the compose files fell back to a password published with WATA's code, so what was made" >&2
        echo "  without it in .env has that one. $how" >&2
        exit 1
    fi
    if [ "$(printf '%s' "$value" | sha256sum | cut -c1-64)" = "$fallback_digest" ]; then
        echo "WARNING: $name in $APP_BASE_DIR/.env is the fallback published with WATA's code until v0.104.1: change it. $how" >&2
    fi
}
required_password POSTGRES_PASSWORD 173111fd2e4299f52b050737f3f375ee4f4b9082143e90745f2ad8ad38a7752f \
    "Give the role a new one (docker exec -it postgres psql -U wata -c \"ALTER ROLE wata PASSWORD '<new>'\"), then set it as POSTGRES_PASSWORD in .env and in the DSN of config.json (postgresql.dsn), with the market closed, and restart the services (watadeploy full)."
required_password RABBITMQ_PASSWORD 23ab44d7c0b1e1c8d827094ad0080ca7a47c6d2570c5c1104c1a688cc2e3eda7 \
    "Give the broker's user a new one (docker exec rabbitmq rabbitmqctl change_password trade-app '<new>'), then set it as RABBITMQ_PASSWORD in .env, with the market closed, and restart the services (watadeploy full): the setup service writes it into config.json."

# The deploy's commands, from the release being installed (by its folder: it is not the newest yet).
deploy() {
    (cd "$VERSION_DIR" && PYTHONPATH="$VERSION_DIR" python3 -m src.release.cli "$@")
}

# Create necessary directories
echo "Creating required directories..."
mkdir -p "$APP_BASE_DIR/var/lib/duckdb"
mkdir -p "$APP_BASE_DIR/var/lib/saxo_auth"
mkdir -p "$APP_BASE_DIR/var/lib/web_server"
mkdir -p "$APP_BASE_DIR/var/lib/rabbitmq"
mkdir -p "$APP_BASE_DIR/var/lib/trade"
mkdir -p "$APP_BASE_DIR/var/lib/admin"
mkdir -p "$APP_BASE_DIR/var/lib/admin/ta"
mkdir -p "$APP_BASE_DIR/var/lib/price_export"
mkdir -p "$APP_BASE_DIR/var/lib/price_history"
mkdir -p "$APP_BASE_DIR/var/lib/price_history/capital"
mkdir -p "$APP_BASE_DIR/var/lib/backtests"
mkdir -p "$APP_BASE_DIR/var/lib/backups"
mkdir -p "$APP_BASE_DIR/var/lib/traefik"
mkdir -p "$APP_BASE_DIR/var/lib/traefik/letsencrypt"
mkdir -p "$APP_BASE_DIR/var/log/"
mkdir -p "$APP_BASE_DIR/var/log/rabbitmq"
mkdir -p "$APP_BASE_DIR/var/log/wata-api"
mkdir -p "$APP_BASE_DIR/var/log/wata-trader"
mkdir -p "$APP_BASE_DIR/var/log/wata-telegram"
mkdir -p "$APP_BASE_DIR/var/log/wata-scheduler"
mkdir -p "$APP_BASE_DIR/var/log/wata-admin"
mkdir -p "$APP_BASE_DIR/var/log/wata-price-recorder"
mkdir -p "$APP_BASE_DIR/var/log/wata-capital-feed"
mkdir -p "$APP_BASE_DIR/var/log/wata-ta-engine"
mkdir -p "$APP_BASE_DIR/var/log/wata-service-control"
mkdir -p "$APP_BASE_DIR/var/lib/service_control"
# What the admin asks of a deploy (in its own folder), and the deploy's own: pins, history, status.
mkdir -p "$APP_BASE_DIR/var/lib/admin/deploy/requests"
mkdir -p "$APP_BASE_DIR/release/status" "$APP_BASE_DIR/release/manifests" "$APP_BASE_DIR/release/requests"

# Ensure docker service is enabled
echo "Ensuring Docker service is enabled..."
sudo systemctl enable docker

# The port Traefik is published on for HTTP or HTTPS: HTTP_PORT or HTTPS_PORT in .env,
# read without running the file, or the default when it does not set one.
env_port() {
    local name="$1" default="$2" value=""
    if [ -f "$APP_BASE_DIR/.env" ]; then
        value=$(sed -n "s/^[[:space:]]*$name=[\"']\{0,1\}\([^\"'[:space:]]*\)[\"']\{0,1\}[[:space:]]*$/\1/p" "$APP_BASE_DIR/.env" | tail -n 1)
    fi
    if [ -z "$value" ]; then
        echo "$default"
    elif [[ "$value" =~ ^[0-9]+$ ]] && [ "$value" -ge 1 ] && [ "$value" -le 65535 ]; then
        echo "$value"
    else
        echo "WARNING: $name=$value in $APP_BASE_DIR/.env is not a port number (see .env.example): the firewall opens $default instead." >&2
        echo "$default"
    fi
}
HTTP_PORT=$(env_port HTTP_PORT 80)
HTTPS_PORT=$(env_port HTTPS_PORT 443)

# Configure UFW firewall rules
echo "Configuring UFW rules..."
# Allow all connections to the SSH server
sudo ufw allow ssh
sudo ufw allow "$HTTP_PORT/tcp"
sudo ufw allow "$HTTPS_PORT/tcp"

echo "UFW rules added successfully."
sudo ufw --force enable

# Reload UFW to apply changes
sudo ufw reload

# The token the admin opens the control service with (a compose secret of both): made at the
# first install, never overwritten, owner-only (the playbook loosens /app/wata at each deploy).
CONTROL_TOKEN="$APP_BASE_DIR/var/lib/service_control/token"
if [ ! -s "$CONTROL_TOKEN" ]; then
    (umask 077 && openssl rand -hex 32 > "$CONTROL_TOKEN")
    echo "Made the control service's token."
fi

# Set permissions
echo "Setting permissions..."
chmod 755 "$VERSION_DIR/docker_build.sh"
chmod 700 -R "$APP_BASE_DIR/var/lib/"
chmod 600 "$CONTROL_TOKEN"
chmod 700 "$APP_BASE_DIR/release" "$APP_BASE_DIR/release/requests"
# The status alone is read by the admin (mounted read-only into it).
chmod 755 "$APP_BASE_DIR/release/status"

# The release's images, built beside the ones that run: nothing is stopped.
echo "Building the images of $VERSION..."
"$VERSION_DIR/docker_build.sh"

# Checked before any container runs on it: when it fails, the release is not named the newest and nothing
# changed. The checks of src/release/check.py, in the new image, on config.json as it is, without network.
echo "Checking wata-base:$VERSION..."
if ! deploy check-image "$VERSION"; then
    echo "Error: wata-base:$VERSION did not pass its checks: nothing was changed, the running release stays." >&2
    exit 1
fi

# The services' key pairs, which seal the credentials kept in PostgreSQL (src/vault/): the missing ones
# made by the image just built, none ever replaced (what is sealed for a key opens with it alone). Kept
# apart from var/lib, which five services mount whole, and owner-only: the playbook loosened /app/wata.
# Keep a copy of /app/wata/keys: without it, every credential must be entered again.
mkdir -p "$APP_BASE_DIR/keys"
docker run --rm -v "$APP_BASE_DIR/keys:/keys" "wata-base:$VERSION" python -m src.vault keygen --root /keys
chmod 700 "$APP_BASE_DIR/keys" "$APP_BASE_DIR/keys"/*
find "$APP_BASE_DIR/keys" -name private.key -exec chmod 600 {} +
find "$APP_BASE_DIR/keys/public" -name '*.pub' -exec chmod 644 {} +

# Link .env file
echo "Checking for .env file..."
DEPLOY_ENV_FILE="$VERSION_DIR/deploy/.env"
ROOT_ENV_FILE="$APP_BASE_DIR/.env"

if [ ! -L "$DEPLOY_ENV_FILE" ] || [ "$(readlink -f "$DEPLOY_ENV_FILE")" != "$(readlink -f "$ROOT_ENV_FILE")" ]; then
    if [ -f "$ROOT_ENV_FILE" ]; then
        echo "Linking $ROOT_ENV_FILE to $DEPLOY_ENV_FILE..."
        ln -sf "$ROOT_ENV_FILE" "$DEPLOY_ENV_FILE"
    else
        echo "WARNING: $ROOT_ENV_FILE not found. Please create the .env file before starting." >&2
    fi
else
     echo "$DEPLOY_ENV_FILE already linked correctly."
fi

# The newest release: the one whose compose files every command uses from now on. Each container keeps
# the image its pin names until watadeploy moves it.
printf '%s' "$VERSION" > "$APP_BASE_DIR/VERSION"
echo "$VERSION is the newest release installed."
# The pins of a server that has none yet: each running container pinned to the image it runs, so that
# switching to pins recreates nothing; what does not run yet, and the tools, on this release.
deploy bootstrap > /dev/null

# Create command wrappers
echo "Creating command wrappers..."

# Which language the commands below run in, one function for all of them (docs/go-port/README.md). Written
# before the wrappers that source it.
mkdir -p /usr/local/lib/wata
cat << 'EOF' > /usr/local/lib/wata/tools.sh
# Sourced by WATA's commands (/usr/local/bin/wata*), with APP_BASE set. They run in Python unless the pin
# WATA_RUNTIME_TOOLS of release/images.env says go (watadeploy runtime tools python|go); it is read at each call.
# WATA_TOOLS=python|go before a command says it for that one command. The way back never depends on the Go:
#     WATA_TOOLS=python watadeploy runtime tools python

# Whether this command runs in Go: Python for anything but "go".
wata_in_go() {
    local said="${WATA_TOOLS:-}"
    if [ -z "$said" ]; then
        # The last line that names it counts, as watadeploy reads the file.
        said="$(sed -n 's/^[[:space:]]*WATA_RUNTIME_TOOLS[[:space:]]*=[[:space:]]*//p' "$APP_BASE/release/images.env" 2>/dev/null \
            | tail -n 1 | sed 's/[[:space:]]*$//')" || said=""
    fi
    [ "$said" = "go" ]
}

# wata_host <program> <words...>: the newest release's Go program, on the server itself. One that cannot be
# started is said, never replaced by the Python's in silence.
wata_host() {
    local program="$VERSION_DIR/bin/$1" status=0
    shift
    # Not by exec: a bash whose exec fails on a file of another machine ends there, and nothing would be said.
    if [ -f "$program" ] && [ -x "$program" ]; then
        "$program" "$@" || status=$?
    else
        status=127
    fi
    # 126 and 127 are the shell's own: not there, or not a program that starts.
    if [ "$status" -eq 126 ] || [ "$status" -eq 127 ]; then
        echo "Error: $program is not there or could not be started, and the server's commands are in Go." >&2
        echo "Back to Python: WATA_TOOLS=python watadeploy runtime tools python (or WATA_TOOLS=python before one command)" >&2
    fi
    exit "$status"
}

# wata_ctl <container> <words of watactl...>: the image's watactl, in a container of its own as the Python's commands.
wata_ctl() {
    local service="$1" status=0
    shift
    watatool "$service" /app/bin/watactl "$@" || status=$?
    wata_ran_in_go "$status"
}

# Ends with what a command run in Go in a container ended with, saying the way back when it is not 0.
wata_ran_in_go() {
    if [ "$1" -ne 0 ]; then
        echo "${0##*/} ran in Go (/app/bin/watactl) and ended with $1. The same in Python: WATA_TOOLS=python ${0##*/}" >&2
    fi
    exit "$1"
}
EOF
chmod 644 /usr/local/lib/wata/tools.sh

# The deploy itself (src/release/cli.py), from the newest release, on the server's own python3.
cat << 'EOF' > /usr/local/bin/watadeploy
#!/bin/bash
set -euo pipefail
# watadeploy status | plan | apply [--services a,b] [--force] | rollback [container...] | runtime [container go|python]
#            | runtime backtests go|python|both | runtime tools go|python | full | check-config | prune
# In Python, or in Go (bin/watadeploy) after `watadeploy runtime tools go`. The way back never depends on the Go:
#     WATA_TOOLS=python watadeploy runtime tools python
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh
VERSION_DIR="$APP_BASE/$(cat "$APP_BASE/VERSION")"
cd "$VERSION_DIR"
if wata_in_go; then
    wata_host watadeploy "$@"
fi
PYTHONPATH="$VERSION_DIR" exec python3 -m src.release.cli "$@"
EOF
chmod +x /usr/local/bin/watadeploy

# The disk's hourly sample (src/disk/collect.py), from the newest release, on the server's own python3.
cat << 'EOF' > /usr/local/bin/watadisk
#!/bin/bash
set -euo pipefail
# watadisk now | show
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh
VERSION_DIR="$APP_BASE/$(cat "$APP_BASE/VERSION")"
cd "$VERSION_DIR"
if wata_in_go; then
    wata_host watadisk "$@"
fi
PYTHONPATH="$VERSION_DIR" exec python3 -m src.disk.collect "$@"
EOF
chmod +x /usr/local/bin/watadisk

# One of WATA's commands, run in a container of its own made from a service's (its mounts, its key, its
# networks) on the newest release's image: a command run with docker exec would run the image its service
# was last recreated on. Never a part of Traefik's routes: the webhook's and the admin's go to the services.
cat << 'EOF' > /usr/local/bin/watatool
#!/bin/bash
set -euo pipefail
# watatool <container> <command...>
APP_BASE="/app/wata"
VERSION="$(cat "$APP_BASE/VERSION")"
SERVICE="${1:?the container whose service the command runs in}"
shift
VARIABLE="WATA_IMAGE_$(printf '%s' "$SERVICE" | tr '[:lower:]' '[:upper:]' | tr -c 'A-Z0-9' '_')"
cd "$APP_BASE/$VERSION/deploy"
exec env "$VARIABLE=wata-base:$VERSION" docker compose --env-file "$APP_BASE/.env" \
    --env-file "$APP_BASE/release/images.env" run --rm --no-deps --label traefik.enable=false "$SERVICE" "$@"
EOF
chmod +x /usr/local/bin/watatool

# The Go services beside the Python ones, before a switch (docs/go-port/README.md).
cat << 'EOF' > /usr/local/bin/watashadow
#!/bin/bash
set -euo pipefail
# watashadow setup                                      once: the user of the database they read with, kept in .env
# watashadow up <role>...                               trader, position_monitor, ta_engine, web_server, watchlist_manager,
#                                                       price_recorder or scheduler, beside the live one, ordering nothing
# watashadow down [role]...                             all of them without a role
# watashadow logs <role>
# watashadow report [--day YYYY-MM-DD] [--role <role>]  what the two languages did differently that day
# watashadow after-close [--day YYYY-MM-DD]             the TA engine's day, worked through again once it is over
# watashadow replay [--day YYYY-MM-DD]                  the Capital.com feed's kept quotes, made into bars again
APP_BASE="/app/wata"
VERSION="$(cat "$APP_BASE/VERSION")"
ASKED="${1:?setup, up, down, logs, report, after-close or replay}"
shift
cd "$APP_BASE/$VERSION/deploy"
shadows() {
    env WATA_IMAGE_SHADOW="wata-base:$VERSION" docker compose -p wata-shadow -f docker-compose.shadow.yml --env-file "$APP_BASE/.env" "$@"
}
once() { # <service> <words of wata-shadow...>
    local service="$1"
    shift
    shadows run --rm --no-deps --entrypoint /app/bin/wata-shadow "$service" "$@"
}
case "$ASKED" in
    setup)
        if grep -q '^WATA_SHADOW_DSN=' "$APP_BASE/.env"; then
            echo "WATA_SHADOW_DSN is in .env: this was done already" >&2
            exit 1
        fi
        PASSWORD="$(openssl rand -hex 24)"
        OWNER="$(docker exec postgres printenv POSTGRES_USER)"
        DATABASE="$(docker exec postgres printenv POSTGRES_DB)"
        # By psql's standard input alone: a command's words are shown to whoever lists the server's processes.
        { printf "%sset password '''%s'''\n" '\' "$PASSWORD"; docker run --rm --network none --entrypoint /app/bin/wata-shadow "wata-base:$VERSION" setup --print-sql; } \
            | docker exec -i postgres psql -q -v ON_ERROR_STOP=1 -1 -U "$OWNER" -d "$DATABASE"
        [ -z "$(tail -c 1 "$APP_BASE/.env")" ] || echo >> "$APP_BASE/.env"
        printf 'WATA_SHADOW_DSN=postgresql://wata_shadow:%s@postgres1:5432/%s\n' "$PASSWORD" "$DATABASE" >> "$APP_BASE/.env"
        echo "The shadows' user is made; its address is in $APP_BASE/.env"
        ;;
    up)
        : "${1:?which role}"
        shadows up -d --pull never "${@/#/shadow_}"
        ;;
    down)
        if [ "$#" -eq 0 ]; then
            shadows down
        else
            shadows rm --stop --force "${@/#/shadow_}"
        fi
        ;;
    logs) shadows logs --follow --tail 100 "shadow_${1:?which role}" ;;
    report) once shadow_trader report "$@" ;;
    after-close) once shadow_ta_engine run ta_engine --after-close "$@" ;;
    replay) once shadow_trader replay capital_feed "$@" ;;
    *)
        echo "watashadow setup | up <role>... | down [role]... | logs <role> | report | after-close | replay" >&2
        exit 2
        ;;
esac
EOF
chmod +x /usr/local/bin/watashadow

# Create the watasaxoauth command wrapper
cat << 'EOF' > /usr/local/bin/watasaxoauth
#!/bin/bash
set -euo pipefail
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh

if wata_in_go; then
    wata_ctl trader1 saxo-login
fi
exec watatool trader1 python -m src.saxo_authen.cli
EOF
chmod +x /usr/local/bin/watasaxoauth

# Create the watawebtoken command wrapper
cat << 'EOF' > /usr/local/bin/watawebtoken
#!/bin/bash
set -euo pipefail
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh
OPTIONS=""
if [ "$#" -gt 0 ] && [ "$1" == "--new" ]; then
    OPTIONS="--new"
fi

if wata_in_go; then
    wata_ctl web_server1 web-token $OPTIONS
fi
exec watatool web_server1 python -m src.web_server.cli $OPTIONS
EOF
chmod +x /usr/local/bin/watawebtoken

# Create the wataadminpasswd command wrapper
cat << 'EOF' > /usr/local/bin/wataadminpasswd
#!/bin/bash
set -euo pipefail
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh

if wata_in_go; then
    wata_ctl admin1 admin --set-password
fi
exec watatool admin1 python -m src.admin.cli --set-password
EOF
chmod +x /usr/local/bin/wataadminpasswd

# Create the wataadmintotp command wrapper (second factor of the admin login)
cat << 'EOF' > /usr/local/bin/wataadmintotp
#!/bin/bash
set -euo pipefail
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh
OPTIONS="--enable-totp"
if [ "$#" -gt 0 ] && [ "$1" == "--disable" ]; then
    OPTIONS="--disable-totp"
fi

if wata_in_go; then
    wata_ctl admin1 admin $OPTIONS
fi
exec watatool admin1 python -m src.admin.cli $OPTIONS
EOF
chmod +x /usr/local/bin/wataadmintotp

# Create the watamcptoken command wrapper (tokens of the admin's MCP endpoint for Claude)
cat << 'EOF' > /usr/local/bin/watamcptoken
#!/bin/bash
set -euo pipefail
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh
# watamcptoken create claude-mac [--days 90]   a new token, printed once
# watamcptoken list                            the tokens, never their value
# watamcptoken revoke claude-mac               no longer opens the endpoint
if [ "$#" -eq 0 ]; then
    set -- list
fi

if wata_in_go; then
    wata_ctl admin1 admin --mcp-token "$@"
fi
exec watatool admin1 python -m src.admin.cli --mcp-token "$@"
EOF
chmod +x /usr/local/bin/watamcptoken

# Create the watavault command wrapper (the credentials sealed in PostgreSQL, src/vault/)
cat << 'EOF' > /usr/local/bin/watavault
#!/bin/bash
set -euo pipefail
# watavault migrate --dry-run     what would be moved into PostgreSQL, and from where
# watavault migrate               moved in, every service stopped: only what has no row yet
# watavault migrate --purge-old   the old places cleared, once each credential has its row
# watavault export-saxo           Saxo's login written back to its file, to go back to v0.43
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh
if [ "${1:-}" == "export-saxo" ]; then
    # In a container of the trader's: it can open Saxo's login, vault_tools cannot.
    if wata_in_go; then
        wata_ctl trader1 vault export-saxo
    fi
    exec watatool trader1 python -m src.vault export-saxo
fi
cd "$APP_BASE/$(cat "$APP_BASE/VERSION")/deploy"
if wata_in_go; then
    # The service's own entry point is Python's, and so is what it runs without a word.
    [ "$#" -gt 0 ] || set -- migrate --dry-run
    STATUS=0
    docker compose --env-file "$APP_BASE/.env" --env-file "$APP_BASE/release/images.env" --profile tools run --rm \
        --entrypoint /app/bin/watactl vault_tools vault "$@" || STATUS=$?
    wata_ran_in_go "$STATUS"
fi
exec docker compose --env-file "$APP_BASE/.env" --env-file "$APP_BASE/release/images.env" --profile tools run --rm vault_tools "$@"
EOF
chmod +x /usr/local/bin/watavault

# Create the wataprices command wrapper (price recorder: export a period, or check an instrument)
cat << 'EOF' > /usr/local/bin/wataprices
#!/bin/bash
set -euo pipefail
# wataprices --from 2026-10-12 --to 2026-10-16     export to /app/wata/var/lib/price_export/
# wataprices probe --keywords "US Tech 100"        does Saxo price this instrument for the account?
# wataprices tradable [--uic N] [--minutes 10]     the orders Saxo takes on the turbos, and its tradable price
#                                                  beside the InfoPrice WATA reads (nothing is ordered)
APP_BASE="/app/wata"
. /usr/local/lib/wata/tools.sh
if wata_in_go; then
    case "${1:-}" in
        probe | tradable) wata_ctl price_recorder1 prices "$@" ;;
        *) wata_ctl price_recorder1 prices export "$@" ;;
    esac
fi
if [ "$#" -gt 0 ] && [ "$1" == "probe" ]; then
    shift
    exec watatool price_recorder1 python -m src.price_recorder.probe "$@"
elif [ "$#" -gt 0 ] && [ "$1" == "tradable" ]; then
    shift
    exec watatool price_recorder1 python -m src.price_recorder.tradable_probe "$@"
else
    exec watatool price_recorder1 python -m src.price_recorder.export "$@"
fi
EOF
chmod +x /usr/local/bin/wataprices

# --- Helper function definition for other scripts ---
# Note: This is a string that will be embedded into other scripts.
# It needs careful escaping if it contains ' or backticks itself.
# For simple cases, 'EOF' quoting is fine.
WATA_GET_VERSION_DIR_FUNC='
wata_get_version_dir() {
    # APP_BASE must be defined in the script calling this function
    local current_version_file="$APP_BASE/VERSION"
    if [ ! -f "$current_version_file" ]; then
        echo "Error: Version file not found at $current_version_file" >&2
        return 1
    fi
    local version_content
    version_content=$(cat "$current_version_file" 2>/dev/null)
    if [ -z "$version_content" ]; then
        echo "Error: Could not determine current version (empty or unreadable) from $current_version_file" >&2
        return 1
    fi
    echo "$APP_BASE/$version_content"
    return 0
}
'

# Create the watastart command wrapper: what is not running is started, on the image its pin names; a
# container that exists is never recreated (watadeploy does that, one container at a time).
cat << EOF > /usr/local/bin/watastart
#!/bin/bash
set -euo pipefail

APP_BASE="/app/wata"
CONFIG_FILE="\$APP_BASE/etc/config.json"
ENV_FILE="\$APP_BASE/.env"
PINS_FILE="\$APP_BASE/release/images.env"

$WATA_GET_VERSION_DIR_FUNC

if [ ! -f "\$CONFIG_FILE" ]; then
    echo "Error: \$CONFIG_FILE not found. Please create the config file before starting." >&2
    exit 1
fi

# Call the function and capture its output
_VERSION_DIR=\$(wata_get_version_dir)
# Check the exit status of the function call
if [ \$? -ne 0 ] || [ -z "\$_VERSION_DIR" ]; then
    # Error message already printed by wata_get_version_dir
    exit 1
fi

DEPLOY_DIR="\$_VERSION_DIR/deploy"

if [ ! -d "\$DEPLOY_DIR" ]; then
    echo "Error: Deployment directory \$DEPLOY_DIR not found." >&2
    exit 1
fi

cd "\$DEPLOY_DIR"
echo "Starting application in \$PWD (version: \$(basename "\$_VERSION_DIR"))..."
docker compose --env-file="\$ENV_FILE" --env-file="\$PINS_FILE" up -d --no-recreate
echo "The application is started. Get status with watastatus."
EOF
chmod +x /usr/local/bin/watastart

# Create the watastop command wrapper
cat << EOF > /usr/local/bin/watastop
#!/bin/bash
set -euo pipefail

APP_BASE="/app/wata"

$WATA_GET_VERSION_DIR_FUNC

_VERSION_DIR=\$(wata_get_version_dir)
if [ \$? -ne 0 ] || [ -z "\$_VERSION_DIR" ]; then
    exit 1
fi

DEPLOY_DIR="\$_VERSION_DIR/deploy"

if [ ! -d "\$DEPLOY_DIR" ]; then
    echo "Error: Deployment directory \$DEPLOY_DIR not found for version \$(basename "\$_VERSION_DIR")." >&2
    exit 1
fi

cd "\$DEPLOY_DIR"
echo "Stopping application in \$PWD (version: \$(basename "\$_VERSION_DIR"))..."
docker compose --env-file="\$APP_BASE/.env" --env-file="\$APP_BASE/release/images.env" down
echo "The application is stopped."
EOF
chmod +x /usr/local/bin/watastop

# Create the watalogs command wrapper
cat << 'EOF' > /usr/local/bin/watalogs
#!/bin/bash
set -euo pipefail
LOG_DIR="/app/wata/var/log"

# Enable nullglob to make globs expand to nothing if no matches
shopt -s nullglob
log_files=("$LOG_DIR"/*.log "$LOG_DIR"/*/*.log)
shopt -u nullglob # Disable nullglob afterward

if [ ${#log_files[@]} -eq 0 ]; then
    echo "No log files found in $LOG_DIR matching *.log or */*.log" >&2
    exit 1
fi

echo "Tailing logs: ${log_files[*]}"
# Using "${log_files[@]}" ensures that if a filename contains spaces, it's treated as a single argument.
tail -f -n 50 "${log_files[@]}"
EOF
chmod +x /usr/local/bin/watalogs

# Create the watastatus command wrapper: each container, the image (the release) it runs, its state
cat << EOF > /usr/local/bin/watastatus
#!/bin/bash
set -euo pipefail

APP_BASE="/app/wata"

$WATA_GET_VERSION_DIR_FUNC

_VERSION_DIR=\$(wata_get_version_dir)
if [ \$? -ne 0 ] || [ -z "\$_VERSION_DIR" ]; then
    exit 1
fi

DEPLOY_DIR="\$_VERSION_DIR/deploy"

if [ ! -d "\$DEPLOY_DIR" ]; then
    echo "Error: Deployment directory \$DEPLOY_DIR not found for version \$(basename "\$_VERSION_DIR")." >&2
    exit 1
fi

cd "\$DEPLOY_DIR"
echo "Getting application status from \$PWD (newest release: \$(basename "\$_VERSION_DIR"); watadeploy status says what waits for it)..."
docker compose --env-file="\$APP_BASE/.env" --env-file="\$APP_BASE/release/images.env" ps --all \
    --format 'table {{.Name}}\t{{.Image}}\t{{.Status}}'
EOF
chmod +x /usr/local/bin/watastatus

# The admin's requests to apply a release (System page): it writes one into its own folder, and this path
# unit has watadeploy carry it out, with the guards of any apply. The admin never holds Docker or the pins.
cat << 'EOF' > /etc/systemd/system/watadeploy-requests.path
[Unit]
Description=WATA: the admin asks for a release to be applied

[Path]
DirectoryNotEmpty=/app/wata/var/lib/admin/deploy/requests
MakeDirectory=yes

[Install]
WantedBy=multi-user.target
EOF
cat << 'EOF' > /etc/systemd/system/watadeploy-requests.service
[Unit]
Description=WATA: apply what the admin asked
After=docker.service

[Service]
Type=oneshot
ExecStart=/usr/local/bin/watadeploy serve-requests
EOF
# config.json changed (a save from the admin, an edit by hand): does every image in use still start on it?
cat << 'EOF' > /etc/systemd/system/watadeploy-config.path
[Unit]
Description=WATA: config.json changed

[Path]
PathChanged=/app/wata/etc/config.json

[Install]
WantedBy=multi-user.target
EOF
cat << 'EOF' > /etc/systemd/system/watadeploy-config.service
[Unit]
Description=WATA: does every image in use still start on config.json?
After=docker.service

[Service]
Type=oneshot
ExecStart=/usr/local/bin/watadeploy check-config
SuccessExitStatus=1
EOF
# The disk sampled every hour (watadisk now), at the lowest priority of processor and disk: what WATA takes of it,
# kept 14 days in /app/wata/var/disk and copied to /app/wata/var/lib/disk, which the admin reads (its Disk page, health, Telegram) and the scheduler
# too (its morning line while the disk is low).
cat << 'EOF' > /etc/systemd/system/watadisk.timer
[Unit]
Description=WATA: an hourly sample of the server's disk

[Timer]
OnCalendar=*-*-* *:07:00
RandomizedDelaySec=120
Persistent=true

[Install]
WantedBy=timers.target
EOF
cat << 'EOF' > /etc/systemd/system/watadisk.service
[Unit]
Description=WATA: sample the server's disk
After=docker.service

[Service]
Type=oneshot
ExecStart=/usr/local/bin/watadisk now
Nice=19
IOSchedulingClass=idle
TimeoutStartSec=600
EOF
mkdir -p /app/wata/var/lib/disk
systemctl daemon-reload
systemctl enable --now watadeploy-requests.path watadeploy-config.path watadisk.timer
# A first sample now, so that the admin has one before the hour.
systemctl start --no-block watadisk.service || echo "WARNING: the disk's first sample could not be started." >&2

# Older releases' folders and images, keeping the newest three and every one a container still names. In Python,
# as all an install runs: it must not depend on what it installs.
WATA_TOOLS=python watadeploy prune || echo "WARNING: the older releases could not all be removed (watadeploy prune)." >&2


echo ""
echo "---------------------------------------------------------------------"
echo "WATA $VERSION is installed: nothing was stopped."
echo "---------------------------------------------------------------------"
echo "Next Steps:"
echo "1. Ensure '$APP_BASE_DIR/.env' exists and is configured."
echo "2. Ensure '$APP_BASE_DIR/etc/config.json' exists and is configured."
echo "3. watadeploy plan     what $VERSION changes, container by container, and what may go now"
echo "   watadeploy apply    recreate what changed and may go now (the System page can ask for it too)"
echo ""
echo "You can manage the application using the following commands (available in new terminal sessions):"
echo "  - watastart:   Start what is not running (each container on the image its pin names)"
echo "  - watastop:    Stop the application"
echo "  - watastatus:  Show each container, its image and its state"
echo "  - watalogs:    Tail the application logs"
echo "  - watadeploy:  status, plan, apply, rollback, full restart, check-config, prune"
echo "  - watadisk:    now (sample the disk), show (its newest sample); sampled every hour by watadisk.timer"
echo ""
echo "To authenticate with Saxo (or from the admin's System page):"
echo "  - watasaxoauth"
echo ""
echo "To manage the WebServer token:"
echo "  - watawebtoken [--new]"
echo ""
echo "To set the password of the admin web interface (when enabled in .env):"
echo "  - wataadminpasswd"
echo "To require a one-time code from an authenticator app as well:"
echo "  - wataadmintotp [--disable]"
echo "To move the credentials into PostgreSQL, or clear their old places once they are there:"
echo "  - watavault migrate [--dry-run | --purge-old] | export-saxo"
echo "To let Claude Code on your Mac use the admin's MCP endpoint (when admin.mcp_enabled is true):"
echo "  - watamcptoken create <name> [--days N] | list | revoke <name>"
echo "---------------------------------------------------------------------"
