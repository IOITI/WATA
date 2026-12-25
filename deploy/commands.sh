# Sourced with APP_BASE set by WATA's commands (/usr/local/bin/wata*), from /usr/local/lib/wata/tools.sh where the install
# puts it, and by the install itself (install_package.sh). They run in Python unless the pin WATA_RUNTIME_TOOLS of
# release/images.env says go (watadeploy runtime tools python|go); it is read at each call. WATA_TOOLS=python|go before a
# command says it for that one command. The way back never depends on the Go:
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
