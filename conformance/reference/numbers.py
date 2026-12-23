"""What ``internal/pynum`` must answer: rounding, sums, statistics, the C library's functions, numbers as text."""

import math
import statistics
import struct

from conformance.reference import answers, raised

PACKAGE = "internal/pynum"


def any_float(draw) -> float:
    """Any double at all, its bits drawn: huge, tiny, subnormal, now and then infinite or NaN."""
    return struct.unpack("<d", struct.pack("<Q", draw.getrandbits(64)))[0]


def a_price(draw) -> float:
    return round(draw.uniform(0.01, 30000), draw.choice((1, 2, 3, 4)))


def a_figure(draw) -> float:
    """What WATA's figures look like: percentages, euros, points, and what is left of a computation on them."""
    kind = draw.randrange(6)
    if kind == 0:
        return a_price(draw)
    if kind == 1:
        return draw.uniform(-20, 20)
    if kind == 2:
        return round(draw.uniform(-100, 100), 2)
    if kind == 3:
        return a_price(draw) / a_price(draw)
    if kind == 4:
        return draw.randrange(-4000, 4000) / 8  # ties at two digits and less
    return draw.uniform(-1, 1) * 10.0 ** draw.randrange(-12, 12)


def figures(draw, least: int = 1, most: int = 40) -> list[float]:
    count = draw.randint(least, most)
    if draw.random() < 0.1:
        return [a_figure(draw)] * count
    return [a_figure(draw) for _ in range(count)]


@answers(PACKAGE, "round", count=500)
def rounded(draw, count):
    for x, digits in ((2.675, 2), (0.5, 0), (1.5, 0), (2.5, 0), (-0.001, 2), (-2.5, 0), (0.0, 3), (-0.0, 1), (1e22, 2),
                      (5e-324, 2), (1.7976931348623157e308, 1), (0.15, 1), (0.25, 1), (0.35, 1), (1.005, 2), (math.inf, 2)):
        yield {"x": x, "digits": digits, "want": round(x, digits)}
    for _ in range(count):
        x = a_figure(draw) if draw.random() < 0.9 else any_float(draw)
        digits = draw.randint(0, 8) if draw.random() < 0.95 else draw.randint(9, 330)
        yield {"x": x, "digits": digits, "want": round(x, digits)}


@answers(PACKAGE, "round_int", count=120)
def rounded_to_a_whole(draw, count):
    for _ in range(count):
        x = draw.randrange(-2000, 2000) / 4 if draw.random() < 0.5 else draw.uniform(-1e9, 1e9)
        yield {"x": x, "want": round(x)}


@answers(PACKAGE, "divmod", count=200)
def divided(draw, count):
    for _ in range(count):
        x, y = a_figure(draw), a_figure(draw) or 1.0
        if draw.random() < 0.3:
            x, y = draw.uniform(0, 2e9), 10.0
        yield {"x": x, "y": y, "quotient": x // y, "remainder": x % y}


@answers(PACKAGE, "divmod_int", count=150)
def divided_whole(draw, count):
    for _ in range(count):
        a, b = draw.randint(-1000, 1000), draw.choice([n for n in range(-12, 13) if n])
        yield {"a": a, "b": b, "quotient": a // b, "remainder": a % b}


@answers(PACKAGE, "sum", count=80)
def summed(draw, count):
    yield {"values": [0.1] * 10, "want": sum([0.1] * 10)}
    yield {"values": [1e16, 1.0, -1e16], "want": sum([1e16, 1.0, -1e16])}
    yield {"values": [-0.0], "want": sum([-0.0])}
    yield {"values": [math.inf, 1.0], "want": sum([math.inf, 1.0])}
    for _ in range(count):
        values = figures(draw, 1, 60)
        yield {"values": values, "want": sum(values)}


@answers(PACKAGE, "fsum", count=80)
def summed_exactly(draw, count):
    for values in ([1e-16, 1.0, 1e16], [1e16, 1.0, 1e-16], [], [0.0, -0.0], [math.inf, 1.0], [1e308, 1e308, -1e308]):
        given = raised(math.fsum, values)
        yield {"values": values, "want": given.get("want", math.nan)}
    for _ in range(count):
        values = figures(draw, 1, 60) if draw.random() < 0.7 else [draw.uniform(-1, 1) * 2.0 ** draw.randint(-200, 200) for _ in range(20)]
        yield {"values": values, "want": math.fsum(values)}


@answers(PACKAGE, "statistics", count=80)
def described(draw, count):
    for _ in range(count):
        values = figures(draw, 2, 40)
        if draw.random() < 0.05:
            values = [draw.uniform(-1, 1) * 2.0 ** draw.randint(-300, 300) for _ in range(12)]
        yield {
            "values": values, "mean": statistics.mean(values), "fmean": statistics.fmean(values),
            "median": statistics.median(values), "pstdev": statistics.pstdev(values), "stdev": statistics.stdev(values),
        }


@answers(PACKAGE, "text", count=400)
def written(draw, count):
    whole = [0.0, -0.0, 1.0, 100000.0, 1e15, 9999999999999998.0, 1e16, 1e-4, 9.999e-5, 1e-5, 123456789.0, 1e22, 5e-324, math.inf, -math.inf, math.nan]
    for i in range(count):
        x = whole[i] if i < len(whole) else a_figure(draw) if draw.random() < 0.85 else any_float(draw)
        digits = draw.randint(0, 6)
        yield {
            "x": x, "digits": digits, "repr": repr(x), "fixed": f"{x:.{digits}f}", "signed": f"{x:+.{digits}f}",
            "grouped": f"{x:,.{digits}f}", "general": f"{x:g}", "general_digits": f"{x:.{digits}g}", "percent": f"{x:.{digits}%}",
        }


@answers(PACKAGE, "grouped_int", count=60)
def thousands(draw, count):
    for _ in range(count):
        n = draw.randint(-10 ** draw.randint(1, 18), 10 ** draw.randint(1, 18))
        yield {"n": n, "want": f"{n:,}"}


@answers(PACKAGE, "log", count=500, image=True)
def logarithms(draw, count):
    for x in (1.0, 5e-324, 2.2250738585072014e-308, 1.7976931348623157e308, 0.9375, 1.064697265625, 10.0, 1000.0):
        yield {"x": x, "log": math.log(x), "log10": math.log10(x)}
    for i in range(count):
        x = (draw.uniform(0, 3), draw.uniform(0.93, 1.07), a_price(draw), abs(any_float(draw)), 10.0 ** draw.randint(-30, 30))[i % 5]
        if 0 < x < math.inf:
            yield {"x": x, "log": math.log(x), "log10": math.log10(x)}


@answers(PACKAGE, "exp", count=250, image=True)
def exponentials(draw, count):
    for i in range(count):
        x = (draw.uniform(-1, 1), draw.uniform(-745, 709), draw.uniform(-745.2, -700), a_figure(draw))[i % 4]
        if x < 709.7:
            yield {"x": x, "want": math.exp(x)}


@answers(PACKAGE, "pow", count=500, image=True)
def powers(draw, count):
    for i in range(count):
        x, y = (
            (a_price(draw), 2.0), (a_price(draw), 0.5), (draw.uniform(0.9, 1.1), float(draw.randint(1, 900))),
            (draw.uniform(-50, 50), float(draw.randint(-9, 9))), (draw.uniform(0, 5), draw.uniform(-8, 8)),
            (10.0, float(draw.randint(-320, 308))), (draw.uniform(0, 2), draw.uniform(-1000, 1000)),
        )[i % 7]
        given = raised(pow, x, y)
        if "want" in given and isinstance(given["want"], float):
            yield {"x": x, "y": y, **given}


@answers(PACKAGE, "normal", count=250, image=True)
def normal(draw, count):
    curve = statistics.NormalDist()
    for i in range(count):
        x = draw.uniform(-5, 5) if i % 4 else draw.uniform(-38, 38)
        p = draw.random() if i % 3 else 10.0 ** draw.uniform(-300, -1)
        yield {"x": x, "erfc": math.erfc(x), "cdf": curve.cdf(x), "p": p, "inv_cdf": curve.inv_cdf(p)}
