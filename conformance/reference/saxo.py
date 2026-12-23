"""What ``internal/saxo`` must answer: what is asked of Saxo Bank, how its answers are read, and its stream's frames."""

from conformance.reference import answers, raised

TEXT = "internal/pytext"

# Whole characters of one to four bytes, and bytes that begin, go on or break off one.
PIECES = tuple(text.encode() for text in ("a", "%", " ", "é", "€", "\ufeff", "\uffff", "😀", "\U0010ffff")) + (
    b"\x80", b"\xbf", b"\xc0", b"\xc1", b"\xc2", b"\xdf", b"\xe0", b"\xe0\x80", b"\xe0\xa0", b"\xe2", b"\xe2\x82", b"\xed", b"\xed\xa0",
    b"\xed\xa0\x80", b"\xf0", b"\xf0\x80", b"\xf0\x9f", b"\xf0\x9f\x98", b"\xf4\x8f", b"\xf4\x90", b"\xf4\x90\x80\x80", b"\xf5", b"\xff",
)


@answers(TEXT, "strict", count=300)
def strict(draw, count):
    """Bytes read as UTF-8 and nothing else: the text, or why not."""
    def read(data):
        return data.decode("utf-8")

    for _ in range(count):
        whole = [draw.choice(PIECES[:9]) for _ in range(draw.randint(0, 5))]
        data = b"".join(whole + [draw.choice(PIECES) for _ in range(draw.randint(0, 3))])
        yield {"hex": data.hex(), "want": "", **raised(read, data)}
