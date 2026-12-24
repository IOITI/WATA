"""
What ``internal/release`` reads and writes by itself (src/release/host.py): what Docker says of the space it gave back, the
files of the pins and of the compose project's name, and what a container runs of an image. What it does with them is
compared from outside (conformance/programs/test_watadeploy.py).
"""

import json
import os
import tempfile

from conformance.reference import answers

RELEASE = "internal/release"
SPACES = (" ", "\t", "\x0b", "\x0c", "\x1c", "\x1f", "\x85", "\xa0", "\u2003", "\u3000", "\ufeff")
ENDS = ("\n", "\n", "\n", "\r\n", "\r")


def some(draw, *of, most=3) -> str:
    return "".join(draw.choice(of) for _ in range(draw.randint(0, most)))


@answers(RELEASE, "texts", count=260)
def texts(draw, count):
    """The release an image's name says, the names of a container's pins, and what a prune gave back."""
    from src.release.host import pin_variable, reclaimed, runtime_variable, version_of

    for _ in range(count):
        number = ".".join(str(draw.choice((0, 7, 61, 114, "", "x", "01"))) for _ in range(draw.choice((3, 3, 3, 3, 2, 4))))
        image = draw.choice(("wata-base:", "wata-base:", "wata-backup:", "host:5000/wata-base:", "", ":", "postgres:16-")) + number + draw.choice(("", "", "-5f1c2d3e4a5b", "-a-b", "-", ":", " "))
        container = draw.choice(("trader1", "ta_engine1", "pg_backup1", "a-b.c", "a__b", "été", ""))
        size = draw.choice(("0", "902.6", "1.527", "4", ".5", "12.", "1234567.891", "0.0001", "8.999"))
        unit = draw.choice(("B", "kB", "MB", "GB", "TB", "KiB", "MiB", "GiB", "TiB", "", "PB", "mb", "GBs", "kiB "))
        line = draw.choice(("Total reclaimed space:", "Total:\t", "Total:", "reclaimed space:", "total:", " Total:", "Reclaimable:"))
        printed = draw.choice(("", "ID\tRECLAIMABLE\tSIZE\n", "Total: 3kB\n", "deleted: sha256:0123\n\n")) + line + draw.choice(("", " ", "  ")) + size + draw.choice(("", "", " ")) + unit
        printed += draw.choice(("", "\n", " \n\n", "\nmore\n", " more"))
        yield {"image": image, "version": version_of(image), "container": container, "pin": pin_variable(container), "language": runtime_variable(container),
               "printed": printed, "reclaimed": reclaimed(printed)}


@answers(RELEASE, "files", count=160)
def files(draw, count):
    """images.env read and written again, and the compose project that .env names."""
    from src.release.host import read_env, read_pins, write_pins

    with tempfile.TemporaryDirectory(prefix="wata-reference-") as folder:
        path = os.path.join(folder, "a file")
        for _ in range(count):
            lines = []
            for _ in range(draw.randint(0, 6)):
                name = draw.choice(("WATA_IMAGE_TRADER1", "WATA_RUNTIME_TRADER1", "WATA_IMAGE_ADMIN1", "A", "", "# WATA_IMAGE_ADMIN1", "a b", "é"))
                lines.append(some(draw, *SPACES) + name + some(draw, *SPACES, most=1) + draw.choice(("=", "=", "=", "", "==")) + some(draw, *SPACES, most=1)
                             + draw.choice(("wata-base:0.61.0", "go", "", "x=y", "a # b", "été")) + some(draw, *SPACES) + draw.choice(ENDS))
            pins = "".join(lines)[:draw.choice((None, None, None, -1))]
            quote = ("", "", "", "'", '"', "''", " ", "' ")
            env = "".join(
                some(draw, *SPACES) + draw.choice(("COMPOSE_PROJECT_NAME",) * 5 + ("export COMPOSE_PROJECT_NAME", "COMPOSE_PROJECT", "#COMPOSE_PROJECT_NAME", "XCOMPOSE_PROJECT_NAME"))
                + some(draw, *SPACES, most=1) + draw.choice(("=", "=", "=", "=", "", ":", "==")) + some(draw, *SPACES, most=1)
                + draw.choice(quote) + draw.choice(("wata", "deploy", "", "a b", "a'b", "x # y", "a=b", "été")) + draw.choice(quote) + some(draw, *SPACES) + draw.choice(ENDS)
                for _ in range(draw.randint(0, 4)))
            with open(path, "w", encoding="utf-8", newline="") as out:
                out.write(pins)
            read = read_pins(path)
            write_pins(path, read)
            with open(path, encoding="utf-8", newline="") as written:
                again = written.read()
            with open(path, "w", encoding="utf-8", newline="") as out:
                out.write(env)
            yield {"pins": pins, "read": read, "written": again, "env": env, "project": read_env(path).get("COMPOSE_PROJECT_NAME") or "deploy"}


@answers(RELEASE, "fingerprints", count=80)
def fingerprints(draw, count):
    """What a container runs of an image, in each language."""
    from src.release.host import Host

    for _ in range(count):
        paths = [f"src/{name}.py" for name in "abcd"]

        def entry():
            found = {"code": draw.choice(("c1", "c2")), "files": draw.sample(paths, draw.randint(0, 4)), "libraries": draw.choice(("l1", "l2")),
                     "distributions": {name: draw.choice(("1.0", "2.1")) for name in draw.sample(("aiohttp", "pytz", "numpy"), draw.randint(0, 3))}}
            for key in draw.sample([*found], draw.choice((0, 0, 0, 1))):
                del found[key]
            return found

        platform = {"python": "3.14.11", "node": draw.choice(("v24.1.0", None, "")), "go": draw.choice(("go1.27.5", "1.27.5", None, "")), "digest": "p", "go_digest": "g"}
        for key in draw.sample([*platform], draw.choice((0, 0, 1, 2))):
            del platform[key]
        manifest = {"containers": {"trader1": {**entry(), **draw.choice(({}, {"go": entry()}, {"go": None}))}, "admin1": entry()},
                    "files": {path: f"of {path}" for path in draw.sample(paths, draw.randint(2, 4))}, "platform": platform}
        for key in draw.sample([*manifest], draw.choice((0, 0, 0, 1))):
            del manifest[key]
        container = draw.choice(("trader1", "trader1", "admin1", "ta_engine1"))
        yield {"manifest": json.dumps(manifest), "container": container, "python": Host.fingerprint(manifest, container), "go": Host.fingerprint(manifest, container, "go")}
