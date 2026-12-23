"""What ``internal/pytext`` must say of the errors of the system: Python's ``OSError``, its name and its text."""

import errno
import os
import tempfile

from conformance.reference import answers

PACKAGE = "internal/pytext"

# Those whose words are the same in Linux's C library and in macOS's. The numbers are not, nor asked.
NAMED = (
    "ENOENT", "EEXIST", "EISDIR", "ENOTDIR", "EACCES", "EPERM", "EAGAIN", "EINTR", "ECHILD", "ESRCH", "EPIPE", "ECONNREFUSED",
    "ECONNRESET", "EINVAL", "EIO", "EMFILE", "ENOSPC", "EROFS", "ENOTEMPTY", "ENETUNREACH", "EHOSTUNREACH", "EXDEV",
)

DOES = {
    "open": lambda path, other: open(path),
    "write": lambda path, other: open(path, "a"),
    "mkdir": lambda path, other: os.mkdir(path),
    "remove": lambda path, other: os.remove(path),
    "rename": lambda path, other: os.replace(path, other),
    "list": lambda path, other: os.listdir(path),
    "stat": lambda path, other: os.path.getsize(path),
    "truncate": lambda path, other: os.truncate(path, 0),
}


@answers(PACKAGE, "system")
def named(draw, count):
    for name in NAMED:
        number = getattr(errno, name)
        error = OSError(number, os.strerror(number))
        yield {"name": name, "kind": type(error).__name__, "text": str(error).replace(f"[Errno {number}]", "[Errno N]")}


@answers(PACKAGE, "files")
def on_files(draw, count):
    """In a folder that holds a folder, "days", and a file, "it's written"."""
    with tempfile.TemporaryDirectory() as folder:
        os.mkdir(os.path.join(folder, "days"))
        with open(os.path.join(folder, "it's written"), "w"):
            pass
        for does, path, other in (
            ("open", "nowhere", ""), ("open", "days", ""), ("open", "nowhere/été", ""), ("open", "it's written/file", ""), ("write", "days", ""),
            ("write", "nowhere/file", ""), ("mkdir", "days", ""), ("mkdir", "nowhere/days", ""), ("mkdir", "it's written/days", ""),
            ("remove", "nowhere", ""), ("rename", "nowhere", "elsewhere"), ("rename", "days", "it's written"),
            ("list", "nowhere", ""), ("list", "it's written", ""), ("stat", "nowhere", ""),
            ("truncate", "nowhere", ""), ("truncate", "days", ""),
        ):
            try:
                DOES[does](os.path.join(folder, path), os.path.join(folder, other))
            except OSError as error:
                text = str(error).replace(f"[Errno {error.errno}]", "[Errno N]").replace(folder, "FOLDER")
                yield {"does": does, "path": path, "other": other, "kind": type(error).__name__, "text": text}
