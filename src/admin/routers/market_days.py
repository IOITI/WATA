"""
The Market days page (src/admin/market_days_service.py): what kind of day each session of the index was, a session
whole, and the backtest configurations set against the kinds of day. Nothing here trades or changes config.json:
its own settings (the thresholds of the types, the windows) are the page's, kept beside the sessions, and are not
audited.
"""

import re
from datetime import date

from fastapi import APIRouter, Body, Depends, HTTPException, Query, Request
from starlette.concurrency import run_in_threadpool

from src.admin.auth import require_session
from src.admin.market_days_service import NoSuchSession, Unreadable

router = APIRouter(prefix="/api/market-days", dependencies=[Depends(require_session)])

_CONFIGURATION = re.compile(r"^[0-9a-f]{12}$")
_NAME = r"^[a-z0-9_]{1,24}$"
_ASSET = r"^[a-z]{1,12}/[A-Za-z0-9._-]{1,40}$"
_KIND = r"^[A-Z]{2,12}$"
MOST_ASKED = 12


def market_days(request: Request):
    service = getattr(request.app.state.ctx, "market_days", None)
    if service is None:
        raise HTTPException(status_code=503, detail="The market days are not available")
    return service


def _configurations(asked: list[str] | None) -> list[str] | None:
    if not asked:
        return None
    if len(asked) > MOST_ASKED or not all(_CONFIGURATION.fullmatch(name) for name in asked):
        raise HTTPException(status_code=422, detail="configurations are backtest configurations' ids, twelve at most")
    return asked


def _unreadable(error: Unreadable) -> HTTPException:
    return HTTPException(status_code=503, detail=f"A file of the market days cannot be read, and is left as it is: {error}")


@router.get("")
async def overview(
    service=Depends(market_days),
    first: date | None = Query(None, alias="from"),
    last: date | None = Query(None, alias="to"),
    asset: str | None = Query(None, pattern=_ASSET),
    window: str | None = Query(None, pattern=_NAME),
    by: str = Query("shape", pattern="^(shape|size|gap|before|early_size|early_shape|release|release_kind)$"),
    configurations: list[str] | None = Query(None),
    shapes: list[str] | None = Query(None),
    sizes: list[str] | None = Query(None),
    real: bool = True,
    releases: str = Query("all", pattern="^(all|with|without)$"),
    kinds: list[str] | None = Query(None),
):
    """
    The sessions of a period with their type and each picked configuration's result, and the configurations against
    the kinds of day (``by``). ``shapes`` and ``sizes`` (once for each) keep only those sessions in the matrix, and
    so does ``releases`` (with, or known to be without, a release of ``kinds``: the four majors unless said).
    ``real`` false leaves out each live rule's own rows (its real trades and its days on paper).
    """
    for asked in (shapes, sizes):
        if asked and (len(asked) > 8 or not all(re.fullmatch(_NAME, name) for name in asked)):
            raise HTTPException(status_code=422, detail="shapes and sizes are names of types")
    if kinds and (len(kinds) > 12 or not all(re.fullmatch(_KIND, name) for name in kinds)):
        raise HTTPException(status_code=422, detail="kinds are the calendar's names of releases")
    try:
        return await service.overview(first=first, last=last, asset=asset, window=window, by=by,
                                      configurations=_configurations(configurations), shapes=shapes, sizes=sizes,
                                      real=real, releases=releases, release_kinds=kinds)
    except Unreadable as e:
        raise _unreadable(e) from None


@router.get("/today")
async def today(service=Depends(market_days), asset: str | None = Query(None, pattern=_ASSET)):
    """
    The session of now, window by window: not started, under way with what it looks like so far and how such
    sessions ended, or over with its type. What the dashboard's line reads; nothing acts on it.
    """
    try:
        return await service.today(asset)
    except Unreadable as e:
        raise _unreadable(e) from None


@router.get("/settings")
async def settings(service=Depends(market_days)):
    """The windows and the thresholds in force, each threshold with its default, its bounds and what it is."""
    try:
        return await run_in_threadpool(service.settings)
    except Unreadable as e:
        raise _unreadable(e) from None


@router.put("/settings")
async def save_settings(service=Depends(market_days), body: dict = Body(...)):
    """The settings saved from the revision the page read; refused (409) once they moved on."""
    try:
        saved = await run_in_threadpool(service.save_settings, body)
    except Unreadable as e:
        raise _unreadable(e) from None
    # Other windows: the sessions are computed again, a few at a time.
    service.wake()
    return saved


@router.get("/calibration")
async def calibration(service=Depends(market_days), asset: str | None = Query(None, pattern=_ASSET),
                      window: str | None = Query(None, pattern=_NAME)):
    """The thresholds the sessions kept would suggest, beside those in force and what each calls the same sessions."""
    try:
        return await service.calibration(asset, window)
    except Unreadable as e:
        raise _unreadable(e) from None


@router.post("/recompute", status_code=202)
async def recompute(service=Depends(market_days), body: dict = Body(default={})):
    """Sessions computed again from their bars (``asset``, ``from``, ``to``): they are taken out and made at the next pass."""
    asset = body.get("asset")
    if asset is not None and (not isinstance(asset, str) or not re.fullmatch(_ASSET, asset)):
        raise HTTPException(status_code=422, detail="asset is an index, provider/key")
    days = []
    for name in ("from", "to"):
        try:
            days.append(date.fromisoformat(body[name]) if body.get(name) else None)
        except (TypeError, ValueError):
            raise HTTPException(status_code=422, detail=f"{name} is a day, YYYY-MM-DD") from None
    try:
        return await service.recompute(asset, days[0], days[1])
    except Unreadable as e:
        raise _unreadable(e) from None


@router.get("/notes")
async def notes(
    service=Depends(market_days),
    first: date | None = Query(None, alias="from"),
    last: date | None = Query(None, alias="to"),
    cause: str | None = Query(None, pattern=r"^[a-z_]{1,24}$"),
    offset: int = Query(0, ge=0),
    limit: int = Query(100, ge=1, le=100),
):
    """
    The day map's notes of a period (src/admin/market_day_notes.py), oldest day first: why a day failed or worked,
    as Claude and the AI agent wrote it. Read only: a calendar view reads them; the tools write them.
    """
    return await service.day_notes(first=first, last=last, cause=cause, offset=offset, limit=limit)


@router.get("/days/{day}")
async def session(day: date, service=Depends(market_days), asset: str | None = Query(None, pattern=_ASSET),
                  configurations: list[str] | None = Query(None), every: bool = False, real: bool = True):
    """
    A session whole: each window's figures and type with why, its minute bars and average price, the releases
    scheduled, and how the configurations did on it (``every``: each one that tested it; ``real`` false: without
    each live rule's real trades and day on paper).
    """
    try:
        return await service.day(day, asset=asset, configurations=_configurations(configurations), every=every,
                                 real=real)
    except NoSuchSession:
        raise HTTPException(status_code=404, detail=f"No session of the index on {day.isoformat()}") from None
    except Unreadable as e:
        raise _unreadable(e) from None


@router.get("/days/{day}/alike")
async def alike(day: date, service=Depends(market_days), asset: str | None = Query(None, pattern=_ASSET),
                window: str | None = Query(None, pattern=_NAME), configurations: list[str] | None = Query(None),
                real: bool = True):
    """
    What a session looked like after its first 30 and 60 minutes, with how the sessions that looked so ended and
    what such a look has been worth; and the sessions that look like it, as a whole and by how it started, with
    the listed rows' results on them. Through one window.
    """
    try:
        return await service.alike(day, asset=asset, window=window, configurations=_configurations(configurations),
                                   real=real)
    except NoSuchSession:
        raise HTTPException(status_code=404, detail=f"No session of the index on {day.isoformat()}") from None
    except Unreadable as e:
        raise _unreadable(e) from None
