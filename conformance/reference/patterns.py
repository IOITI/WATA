"""
What ``internal/schema/pattern`` must answer: where an expression of a schema is one to Python, and what it finds.
"""

import json
import re
import warnings

from conformance.reference import answers

PATTERN = "internal/schema/pattern"

warnings.filterwarnings("ignore", category=FutureWarning)  # a set of characters that a later Python may read otherwise

RULES = r"""
\a \b \c \d \e \f \g \h \i \j \k \l \m \n \o \p \q \r \s \t \u \v \w \x \y \A \B \C \D \E \F \G \H \I \J \K \L \M \N \O \P \Q \R \S \T \U \V \W \X \Y \Z
\_ \- \" \é \x4 \x41 \x4g \x4é \u004 \u0041 \U0000004 \U00000041 \U0010ffff \U00110000 \N{ \N{} \0 \00 \000 \0000 \01 \018 \08 \1 \9 \10 \81 \100 \101 \178 \181 \811 \377 \378 \400 \477 \777
\ a\ \\ (a)\1 (a\1) \1(a) (a)\2 (a)\10 (a)\18 (a)\118 (a)(b)\2 (a)(b)(c)(d)(e)(f)(g)(h)(i)\9 (a)(b)(c)(d)(e)(f)(g)(h)(i)(j)\10 (a)(b)(c)(d)(e)(f)(g)(h)(i)(j)\11
[ [] []] [^] [^]] [^]a] [a [a- [a-] [-a] [a-b-c] [b-a] [a-a] [\d-a] [a-\d] [\d-] [\d\w] [a\]b] [\]-a] [\b] [\a\f\v] [\r\n] [\B] [\A] [\Z] [\e] [\x41-\x43] [\x4] [\u0041] [\U00000041]
[\é] [[:alpha:]] [--a] [+--] [a&&b] [\\] [\ [a\ [\1] [\7] [\8] [\9] [\377] [\378] [\400] [\101-\103] [\18] [\18-9] [\0] [\0-\1] [\00a] [.] [$] [^^] [a^] [()] [é-ü] [^é] [\w-] [^\W\d_] [\s\S] [^\s\S] [^\x00-\U0010fffe]
* + ? {1} { {} {, {,} } a{ a{} a{1 a{1, a{1,2 a{1,2} a{1} a{1}{2} a{1}? a{1}?? a{1}+ a{1}++ a{,} a{,2} a{2,} a{2,1} a{0} a{0,0} a{x} a{1x} a{1,x} a{1,2x} a{01} a{1_0} a{\1} a{1\} a{-1} a{,}{,}
a{4294967294} a{4294967295} a{1,4294967294} a{1,4294967295} a{99999999999999999999999} a{,99999999999999999999999} a** a*? a*?* a*+ a*+* a++ a+++ a+? a?? a??? a?+ a?*
^* ^+ $* \b* \B? \A{2} \Z+ (^)* ($)+ (?:)* ()* (|a)* (?=a)* (?!a)+ (?<=a)* a|* a|+b (*a) (?:*) (?i)* (?i:a)* (?#a)* a(?#b)* a(?#b)+c
( ) () (a (a)) (a)) a) (()) ((a) (a|b) (a|b (|) | || a| |a (?:a) (?:a (?: (?:) (? (?) (?a (?_) (?é) (?\) (?*) (?<a) (?< (?<) (?<b>a) (?'a') (?|a)
(?P (?P) (?Pa) (?P< (?P<) (?P<> (?P<>a) (?P<a (?P<a> (?P<a>b (?P<a>b) (?P<a1>b) (?P<1a>b) (?P<_>b) (?P<_1>b) (?P<a-b>c) (?P<a.b>c) (?P<a)>c) (?P<\w>b) (?P<a>b)(?P<a>c) (?P<a>b)(?P<b>c) (?P= (?P=) (?P=a (?P=a)
(?P<a>b)(?P=a) (?P<a>b(?P=a)) (?P=a)(?P<a>b) (?P<a>b)(?P=b) (?P<a>b)(?P=1) (?P>a) (?P<a>b)\1 (?P\a)
(?# (?#) (?#a (?#a) (?#a)b (?#(a) (?#\)a) (?#a\)b (?#[)] (?#a)) a(?#)b a|(?#b)
(?i) (?i)a (?i)A (?i)[a-c] (?i)[^A] (?i)\x41 (?i)k (?i)\w (?i)a(?-i:b)C (?i:a)b a(?i) a(?i)b (?i)(?i)a (?i)(?s)a. (?s)(?i)a. (a)(?i) ((?i)a) |(?i)a a|(?i)b (?i)a|B (?i)a|(?s)b (?i)|(?s)
(?ims)a (?i:a (?i (?im (?im- (?i- (?i-) (?i-: (?i-s (?i-s) (?i-s:a) (?i-s:a (?i-i:a) (?im-m:a) (?-i:a) (?-i) (?- (?-) (?-: (?-:a) (?-ims:a) (?-x:a) (?-a:b) (?-u:b) (?-L:b) (?-z:a) (?i-z:a) (?i-\s:a)
(?a) (?u) (?L) (?a)\w (?u)\w (?a)é (?a)[\w] (?a)\d+ (?a)\s (?a)\W (?a)\bus\b (?a:\w)\w (?u:\w) (?a:\w)(?u:\w) (?a)x(?u:\w) (?a)(?u)b (?u)(?a)b (?au)b (?au:b) (?aa)b (?aa:b) (?La:b) (?aL)b (?L:b) (?ai)k (?ia:K) (?ai)é (?z)a (?iz)a (?i\)a
(?x)a (?x)# (?x)#( (?x)a#b (?x)a\#b (?x)a[#]b (?x)[ (?x)a* (?x:a#b) (?x:a#b)c# (?x)(?-x:#a) (?-x:a)# (?xi)A#b (?x)a(?#b)#c x#a (?x:#)a)b
(?s). (?s:.) (?-s:.) (?s)(?-s:.) (?m)^a (?m)a$ (?m:^)b (?m:a$) (?m)^$ (?ms)^.a$ (?m)(?-m:^)b ^b (?-m:^b) \Aa a\Z (?m)a\Z (?m)\Ab
(?= (?=) (?=a (?=a) (?=a)b (?!) (?!a) (?!a (?=a|b) (?<= (?<=) (?<=a) (?<=a (?<!a) (?<! (?<=a|b)c (?<=a|bc)d (?<=ab|cd)e (?<!a|bc)d (?<=a*)b (?<=a+)b (?<=a?)b (?<=a{2})b (?<=a{2,3})b (?<=a{0})b (?<=.)b (?<=[ab]\d\w.)b
(?<=^)a (?<=$)a (?<=\b)a (?<=()*)b (?<=(?:)*)b (?<=(?:){3,})b (?<=(a)*)b (?<=(a|b)c)d (?<=(a|bb)c)d (?<=(?=ab))c (?<=(?!a*))c (?<=(?<=ab)c)d (?<=(?<=a*)c)d (?<=(?i:a))b (?<=(?>a))b (?<=(?>a*))b (?<=a++)b (?<=a{2}+)b
(?<=a{4294967294})b (?<=a{4294967294}a)b (?<=a{4294967294}aa)b (?<=(?:a{65536}){65535})b (?<=(?:a{65536}){65536})b (?<=(?:(?:a{4294967294}){4294967294}){4294967294})b (?<=(?:a*){0})b (?<=(?:a|bc){0})b
(?<=(a)\1)b (a)(?<=\1)b (a)(?<=(b)\2)c (a)(?<=(b)\1)c (a*)(?<=\1)b (?<=(?P<n>a)(?P=n))b (?P<n>a)(?<=(?P=n))b (?<=(?P<n>a))(?P=n) (a(?<=\1))b (?<=(a)(?<=(b))\1)c (a)(?<=(b)(?<=\1)(?<=\2))c (?<=(a))\1 (?<=(a)(?=\1))b
(?( (?() (?()a) (?(1 (?(1) (?(1)) (?(1)a (?(1)a) (?(1)a)(b) (?(2)a)(b) (?(01)a)(b) (?(0)a) (?(00)a) (?(1a)b) (?(a1)b) (?(-1)a) (?(1)a|b)(c) (?(1)a|b|c)(d) (?(1)a|(?:b|c))(d) (a)?(?(1)b|c) (a)?(?(1)b) (a)(?(1)b|c|d) (a)(?(1)*) (a)(?(1)(?i)b) (a)(?(1)b|(?i)c)
(?(99999999999999999999)a) (?(n)a)(?P<n>b) (?P<n>a)?(?(n)b|c) (?P<n>a)(?(m)b) (?P<n>(?(n)b)) (?P<n>(?(1)b)) (?(1)a)* (a)(?<=(?(1)a|b))c (a)(?<=(?(1)a|bb))c (a)(?<=(?(1)a))c (?<=(?(1)a|b))c (?<=(?(1)a|b))(c) (?<=(a)(?(1)b|c))d (a)(?<=(b)(?(2)b|c))d (?<=(?(n)a|b))c (?P<n>a)(?<=(?(n)a|b))c
(?> (?>) (?>a (?>a) (?>a*)b (?>a|ab)c (?>a)* a$ a$b (a$) (a$)b (?:a$|b)c (?:a$|b) (?:a$)? (?:a$){0,1} (?:a$){1,2} (?:a$)* a$|b a$$ a$\Z a$(?#b) $ $a $| (?m)a$b [a$]b a\$b
\u3000 \x1c \x85 [\x1c-\x1f] \v \f\r é É ² ٣ [٠-٩] _
""".split() + ["(?x)a b", "(?x) a", "(?x)a # b\nc", "(?x)a # b\n#c\nd", "(?x)# (\na", "(?x)#a\\\nb", "(?x)a\\ b", "(?x)[a b]", "(?x)a (?# b) c", "(?x:a b)c d", "(?x)(?-x:a b) c", "(?x) a *", "(?x)a\n\t\r\v\fb",
    "(?x)a{1, 2}", "(?x)( ?:a)", "(?x) (?i)a", " (?x)a", "a b", "a #b", "\n", "a\nb", "[\n]", "a{1, 2}", "(?P< a>b)", "(?( 1)a)(b)", "\\ ", "\\\n", "(?x)", "(?i) ", "\ud800", "[\ud800-\udbff]", "[^\ud800]", "[\ud800-\ue000]", "a\udc00", "\\\ud800",
    "\ue000", "[\ue000-\uffff]", "\U0010ffff", "[^\ud800-\U0010ffff]"]

# What an expression is made of, whole or broken: put side by side at random, most say why they are none.
TOKENS = tuple("abZ0_ é-.^$|()[]*+?{},17#\n\\") + tuple(RULES)


def compiled(pattern: str) -> str:
    """The exception ``re.compile`` raises, by the name Python gives it since 3.13; "" when it raises none."""
    try:
        re.compile(pattern)
    except Exception as e:
        return "PatternError" if type(e) is re.error else type(e).__name__
    return ""


@answers(PATTERN, "expressions", count=1300)
def expressions(draw, count):
    """Is it a regular expression? Nothing is looked for with it."""
    for pattern in RULES:
        yield {"pattern": json.dumps(pattern), "kind": compiled(pattern)}
    for i in range(count):
        pattern = "".join(draw.choice(TOKENS) for _ in range(draw.randint(2, 4)))
        if i % 3 == 0:  # one that holds, with something put in the middle of it
            whole, at = expression(draw)[0], draw.randint(0, 12)
            pattern = whole[:at] + draw.choice(TOKENS) + whole[at:]
        yield {"pattern": json.dumps(pattern), "kind": compiled(pattern)}


REAL = (  # what schemas hold
    r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z", r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z", r"^\d{4}-\d{2}-\d{2}$", r"^\d{4}(-\d{2}(-\d{2})?)?$",
    r"^[a-z0-9][a-z0-9-]{0,120}$", r"^([01]\d|2[0-3]):[0-5]\d$", r"^[^#]*#?$", r"^[A-Za-z_][-A-Za-z0-9._]*$", r"^[0-9a-f]{8}-[0-9a-f]{4}$",
    r"^(?:[A-Z]{3}|US\d+)$", r"^$|^\d+$", r"\A[^\W\d_]+\Z", r"^\s*(\w+)\s*$", r"(?i)^us\d{3}$", r"\bus\b", r"(?a)^\w+$", r"^.{1,8}$", r"^\S+$",
)
CLOSE = ("2026-10-13T14:03:00Z", "2026-10-13T14:03:00.123Z", "2026-10-13", "2026-10-13\n", "2026-10-13\n\n", "2026", "2026-10", "us100", "US100", "Us100 ",
         "a-b", "-ab", "23:59", "24:00", "http://a#", "a#b", "0123abcd-9f00", "", "7", "été", "x us y", "éus", " wörter ", "a\nb", "٣٤", "12345678", "123456789",
         "\ud83d", "\U0001f600", "_", "²", "\x1c", "\u3000a\u3000")


def atom(draw) -> tuple[str, bool]:
    """One thing of an expression, and whether it agrees with Go's on ASCII alone."""
    kind = draw.randrange(12)
    if kind < 4:
        return draw.choice(("a", "b", "B", "1", "_", " ", "é", "\\.", "\\n", "\\x41", "\\u00e9", "\\101", "\\0", "\\r", "\\f", "\\v", "\\U000000e9", "\\a", "\\t")), False
    if kind < 6:
        return draw.choice((".", "\\d", "\\w", "\\s", "\\D", "\\W", "\\S")), False
    if kind == 6:
        return draw.choice(("^", "\\A", "\\Z")), False
    if kind == 7:
        return draw.choice(("\\b", "\\B")), True
    parts = [draw.choice(("a", "b", "0-9", "a-c", "A-Z", "\\d", "\\w", "\\s", "\\W", "\\D", "\\S", "é", "-", "\\n", "\\]", "^", ".", "à-ü")) for _ in range(draw.randint(1, 3))]
    return f"[{draw.choice(('', '', '^'))}{''.join(parts)}]", False


def expression(draw, depth: int = 0) -> tuple[str, bool]:
    text, ascii_alone = "", False
    for _ in range(draw.randint(1, 4)):
        if depth < 3 and draw.random() < 0.3:
            inside = [expression(draw, depth + 1) for _ in range(draw.randint(1, 3))]
            piece = draw.choice(("(", "(?:", "(?s:", "(?m:")) + "|".join(one for one, _ in inside) + ")"
            alone = any(alone for _, alone in inside)
        else:
            piece, alone = atom(draw)
        if draw.random() < 0.35 and piece not in ("^", "\\A", "\\Z", "\\b", "\\B"):
            piece += draw.choice(("*", "+", "?", "{2}", "{1,2}", "{,1}", "{2,}", "*?", "+?", "??"))
        text, ascii_alone = text + piece, ascii_alone or alone
    return text, ascii_alone


@answers(PATTERN, "searches", count=360)
def searches(draw, count):
    """Is it found? ``ascii`` says that Go may refuse to look in a text of other letters."""
    near = "aAbBcCdeé²٣_#$ \x1c\x85\u3000\n\r\v\f\x001\"-^]\ud800\udc00\ue000\U0010f7ffıſ\u212a"
    for pattern in RULES:
        if not compiled(pattern) and "4294967294" not in pattern:
            itself = pattern.replace("\U0010ffff", "")  # which Go refuses to look in
            texts = ["", "a\n", "aab c", "us", "AK", "aC", itself, *near]
            texts = texts[1:] if "\\B" in pattern else texts  # which 3.14 finds in an empty text, and 3.12 does not
            found = [text for text in texts if re.search(pattern, text)]
            rest = [text for text in texts if text not in found]
            chosen = {itself: None, **dict.fromkeys(draw.sample(found, min(len(found), 6)) + draw.sample(rest, min(len(rest), 5)))}
            yield {"pattern": json.dumps(pattern), "ascii": "\\b" in pattern or "\\B" in pattern, "texts": [[json.dumps(text), text in found] for text in chosen]}
    for pattern in REAL:
        ascii_alone = "\\b" in pattern
        yield {"pattern": json.dumps(pattern), "ascii": ascii_alone, "texts": [[json.dumps(text), re.search(pattern, text) is not None] for text in CLOSE]}
    later = (0x019B, 0x0264, 0x1C89, 0x1C8A)  # which 3.12's Unicode, 15.0, gives no capital: drawn, they would part the two
    cases = [chr(at) for at in range(0x80, 0x3000) if at not in later and chr(at).lower() != chr(at).upper()]
    for letter in "ikszIKSZ":
        found = [other for other in cases if re.search(f"(?i){letter}", other)]
        yield {"pattern": json.dumps(f"(?i){letter}"), "ascii": False, "texts": [[json.dumps(other), other in found] for other in (*found, *draw.sample(cases, 12))]}
    for _ in range(count):
        pattern, ascii_alone = expression(draw)
        if draw.random() < 0.4:
            pattern += "$"
        if draw.random() < 0.2:
            pattern = "^(?:" + pattern + "|" + draw.choice(("", "b", "a$", "\\d+$")) + ")"
        if draw.random() < 0.3:
            flags = draw.choice(("(?i)", "(?s)", "(?m)", "(?a)", "(?ai)", "(?ms)"))
            pattern = flags + pattern
            ascii_alone = "a" not in flags and ascii_alone
            if "i" in flags and re.search("[éüà]|000e9|u00e9", pattern):
                continue
        if compiled(pattern):
            continue
        texts = ["".join(draw.choice("aabbAB1_ .é\n\n]-^\r\f\v\a\t\x00\ud800") for _ in range(draw.randint(0, 6))) for _ in range(6)]
        if "\\B" in pattern:
            texts = [text for text in texts if text]  # which 3.14 finds in an empty text, and 3.12 does not
        yield {"pattern": json.dumps(pattern), "ascii": ascii_alone, "texts": [[json.dumps(text), re.search(pattern, text) is not None] for text in texts]}


@answers(PATTERN, "newer", count=1, image=True)
def newer(draw, count):
    """What Python reads otherwise since 3.14: \\z, a \\B in an empty text, no flag t any more."""
    for pattern in (r"a\z", r"^\z", r"\z*", r"[\z]", r"\B", r"^\B$", r"a\B", r"(?t)a", r"(?t:a)", r"\Z"):
        kind = compiled(pattern)
        texts = () if kind else ("", "a", "a\n", "ab", "z")
        yield {"pattern": pattern, "kind": kind, "texts": [[text, re.search(pattern, text) is not None] for text in texts]}
