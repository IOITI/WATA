"""What ``internal/pyrand`` must draw: Python's ``random.Random``, whose seeds WATA's kept figures rest on."""

import random

from conformance.reference import answers

PACKAGE = "internal/pyrand"


@answers(PACKAGE, "draws", count=120)
def draws(draw, count):
    seeds = [0, 1, -1, 20261012, 20261020, 2 ** 31, 2 ** 32, 2 ** 63 - 1, -(2 ** 62), "", "20261020:2026-10-19:12", "é€𝄞", "x" * 300]
    for i in range(count):
        seed = seeds[i] if i < len(seeds) else draw.choice((
            draw.randint(-10 ** 12, 10 ** 12), f"{draw.randint(1, 10 ** 6)}:{draw.randint(0, 200)}:2026-10-{draw.randint(1, 31):02d}",
        ))
        r = random.Random(seed)
        n, few = draw.randint(1, 900), draw.randint(1, 60)
        numbers = list(range(n))
        shuffled = list(range(few))
        case = {"text" if isinstance(seed, str) else "number": seed, "n": n, "few": few}
        case["random"] = [r.random() for _ in range(3)]
        case["choices"] = r.choices(numbers, k=few)
        case["sample"] = r.sample(numbers, min(few, n))
        case["choice"] = [r.choice(numbers) for _ in range(3)]
        r.shuffle(shuffled)
        case["shuffled"] = shuffled
        case["uniform"] = r.uniform(-0.25, 0.75)
        case["bits"] = str(r.getrandbits(47))
        case["many"] = [r.random() for _ in range(700)][-1]  # past the generator's own refill
        yield case
