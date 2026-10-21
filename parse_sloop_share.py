#!/usr/bin/env python3
"""Decode and validate a Sloop cycle share payload without network access."""

from __future__ import annotations

import argparse
import base64
import json
import re
import sys
import zlib
from datetime import date
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, urlsplit
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError


MAX_INPUT_CHARS = 24_000
MAX_TOKEN_CHARS = 20_000
MAX_DECODED_BYTES = 100_000
MAX_CYCLE_ITEMS = 4_096
MAX_PRESET_ITEMS = 4_096

TOKEN_RE = re.compile(r"^[A-Za-z0-9_.-]+$")
ENCODED_RE = re.compile(r"^[A-Za-z0-9_-]+$")
CLOCK_RE = re.compile(r"^(?:[01][0-9]|2[0-3]):[0-5][0-9]$")
PRESET_ID_RE = re.compile(r"^[A-Za-z0-9_-]{1,80}$")
DATE_RE = re.compile(r"^[0-9]{4}-[0-9]{2}-[0-9]{2}$")

TONES = {
    "sky",
    "indigo",
    "violet",
    "plum",
    "fuchsia",
    "rose",
    "berry",
    "red",
    "orange",
    "coral",
    "clay",
    "amber",
    "sun",
    "lime",
    "sage",
    "emerald",
    "teal",
    "slate",
}

PLAN_ALIASES = (
    ("title", "t"),
    ("timezone", "z"),
    ("includeRest", "r"),
    ("durationMonths", "d"),
    ("backwardCycle", "b"),
    ("backwardMonths", "bm"),
    ("todayIndex", "i"),
    ("cycle", "c"),
)


class ShareError(ValueError):
    """Raised when a share payload cannot be decoded or validated."""


def _as_bool(value: Any, field: str) -> bool:
    if isinstance(value, bool):
        return value
    if type(value) is int and value in (0, 1):
        return bool(value)
    raise ShareError(f"{field} must be a boolean or 0/1")


def _as_int(value: Any, field: str) -> int:
    if type(value) is not int:
        raise ShareError(f"{field} must be an integer")
    return value


def _as_text(value: Any, field: str, limit: int) -> str:
    if not isinstance(value, str):
        raise ShareError(f"{field} must be a string")
    if not value:
        raise ShareError(f"{field} must not be empty")
    if len(value) > limit:
        raise ShareError(f"{field} exceeds {limit} Unicode code points")
    return value


def _validate_real_date(value: Any, field: str) -> str:
    if not isinstance(value, str) or not DATE_RE.fullmatch(value):
        raise ShareError(f"{field} must use YYYY-MM-DD")
    try:
        date.fromisoformat(value)
    except ValueError as exc:
        raise ShareError(f"{field} is not a real date") from exc
    return value


def _validate_timezone(value: Any) -> str:
    timezone = _as_text(value, "plan.timezone", 255)
    try:
        ZoneInfo(timezone)
    except (ZoneInfoNotFoundError, ValueError) as exc:
        raise ShareError(f"plan.timezone is not a known IANA timezone: {timezone}") from exc
    return timezone


def _normalize_shift(raw: Any, field: str) -> dict[str, Any]:
    if isinstance(raw, list):
        if len(raw) < 7:
            raise ShareError(f"{field} must contain at least 7 compact fields")
        shift = {
            "kind": "off" if raw[0] == "o" else "work" if raw[0] == "w" else raw[0],
            "name": raw[1],
            "start": raw[2],
            "end": raw[3],
            "tone": raw[4],
            "presetId": raw[5] or None,
            "endDayOffset": raw[6],
            "note": raw[7] if len(raw) > 7 else "",
        }
    elif isinstance(raw, dict):
        shift = {
            "kind": raw.get("kind"),
            "name": raw.get("name"),
            "start": raw.get("start"),
            "end": raw.get("end"),
            "tone": raw.get("tone"),
            "presetId": raw.get("presetId"),
            "endDayOffset": raw.get("endDayOffset"),
            "note": raw.get("note", ""),
        }
    else:
        raise ShareError(f"{field} must be an object or compact array")

    if shift["kind"] not in ("work", "off"):
        raise ShareError(f"{field}.kind must be work or off")
    shift["name"] = _as_text(shift["name"], f"{field}.name", 28)

    for clock_field in ("start", "end"):
        clock = shift[clock_field]
        if not isinstance(clock, str) or not CLOCK_RE.fullmatch(clock):
            raise ShareError(f"{field}.{clock_field} must use HH:MM")

    shift["endDayOffset"] = _as_int(
        shift["endDayOffset"], f"{field}.endDayOffset"
    )
    if not 0 <= shift["endDayOffset"] <= 7:
        raise ShareError(f"{field}.endDayOffset must be between 0 and 7")

    if shift["tone"] not in TONES:
        shift["tone"] = "sky"

    preset_id = shift["presetId"]
    if preset_id == "":
        preset_id = None
    if preset_id is not None:
        if not isinstance(preset_id, str) or not PRESET_ID_RE.fullmatch(preset_id):
            raise ShareError(f"{field}.presetId is invalid")
    shift["presetId"] = preset_id

    shift["note"] = _as_text(
        shift["note"] if shift["note"] is not None else "",
        f"{field}.note",
        500,
    ) if shift["note"] else ""

    start_minutes = int(shift["start"][:2]) * 60 + int(shift["start"][3:])
    end_minutes = int(shift["end"][:2]) * 60 + int(shift["end"][3:])
    duration_minutes = (
        shift["endDayOffset"] * 1440 + end_minutes - start_minutes
    )
    is_full_day_off = (
        shift["kind"] == "off"
        and shift["start"] == "00:00"
        and shift["end"] == "00:00"
        and shift["endDayOffset"] == 0
    )
    if not is_full_day_off and duration_minutes <= 0:
        raise ShareError(f"{field} has a non-positive duration")

    return shift


def _normalize_plan(raw: Any) -> dict[str, Any]:
    if not isinstance(raw, dict):
        raise ShareError("plan must be an object")

    compact_keys = {compact for _, compact in PLAN_ALIASES}
    plan = {key: value for key, value in raw.items() if key not in compact_keys}
    for expanded, compact in PLAN_ALIASES:
        if expanded in raw:
            plan[expanded] = raw[expanded]
        elif compact in raw:
            plan[expanded] = raw[compact]
        else:
            raise ShareError(f"plan.{expanded} is required")

    plan["title"] = _as_text(plan["title"], "plan.title", 64)
    plan["timezone"] = _validate_timezone(plan["timezone"])
    plan["includeRest"] = _as_bool(plan["includeRest"], "plan.includeRest")
    plan["backwardCycle"] = _as_bool(
        plan["backwardCycle"], "plan.backwardCycle"
    )

    for field in ("durationMonths", "backwardMonths"):
        plan[field] = _as_int(plan[field], f"plan.{field}")
        if not 1 <= plan[field] <= 24:
            raise ShareError(f"plan.{field} must be between 1 and 24")

    if not isinstance(plan["cycle"], list):
        raise ShareError("plan.cycle must be an array")
    if not plan["cycle"]:
        raise ShareError("plan.cycle must not be empty")
    if len(plan["cycle"]) > MAX_CYCLE_ITEMS:
        raise ShareError(f"plan.cycle exceeds {MAX_CYCLE_ITEMS} items")

    plan["cycle"] = [
        _normalize_shift(shift, f"plan.cycle[{index}]")
        for index, shift in enumerate(plan["cycle"])
    ]

    plan["todayIndex"] = _as_int(plan["todayIndex"], "plan.todayIndex")
    if not 0 <= plan["todayIndex"] < len(plan["cycle"]):
        raise ShareError("plan.todayIndex is outside plan.cycle")

    if "anchorDate" in plan:
        plan["anchorDate"] = _validate_real_date(
            plan["anchorDate"], "plan.anchorDate"
        )

    return plan


def _normalize_preset(raw: Any, index: int) -> dict[str, Any]:
    field = f"presets[{index}]"
    if isinstance(raw, list):
        if len(raw) < 8:
            raise ShareError(f"{field} must contain at least 8 fields")
        preset = {
            "id": raw[0],
            "kind": "off" if raw[1] == "o" else "work" if raw[1] == "w" else raw[1],
            "name": raw[2],
            "start": raw[3],
            "end": raw[4],
            "endDayOffset": raw[5],
            "tone": raw[6],
            "visibleOnHome": raw[7],
        }
    elif isinstance(raw, dict):
        preset = {
            "id": raw.get("id"),
            "kind": raw.get("kind"),
            "name": raw.get("name"),
            "start": raw.get("start"),
            "end": raw.get("end"),
            "endDayOffset": raw.get("endDayOffset"),
            "tone": raw.get("tone"),
            "visibleOnHome": raw.get("visibleOnHome"),
        }
    else:
        raise ShareError(f"{field} must be an object or compact array")

    if not isinstance(preset["id"], str) or not PRESET_ID_RE.fullmatch(preset["id"]):
        raise ShareError(f"{field}.id is invalid")
    if preset["kind"] not in ("work", "off"):
        raise ShareError(f"{field}.kind must be work or off")
    preset["name"] = _as_text(preset["name"], f"{field}.name", 28)

    for clock_field in ("start", "end"):
        clock = preset[clock_field]
        if not isinstance(clock, str) or not CLOCK_RE.fullmatch(clock):
            raise ShareError(f"{field}.{clock_field} must use HH:MM")

    preset["endDayOffset"] = _as_int(
        preset["endDayOffset"], f"{field}.endDayOffset"
    )
    if not 0 <= preset["endDayOffset"] <= 7:
        raise ShareError(f"{field}.endDayOffset must be between 0 and 7")
    if preset["tone"] not in TONES:
        preset["tone"] = "sky"
    preset["visibleOnHome"] = _as_bool(
        preset["visibleOnHome"], f"{field}.visibleOnHome"
    )

    start_minutes = int(preset["start"][:2]) * 60 + int(preset["start"][3:])
    end_minutes = int(preset["end"][:2]) * 60 + int(preset["end"][3:])
    duration_minutes = (
        preset["endDayOffset"] * 1440 + end_minutes - start_minutes
    )
    is_full_day_off = (
        preset["kind"] == "off"
        and preset["start"] == "00:00"
        and preset["end"] == "00:00"
        and preset["endDayOffset"] == 0
    )
    if not is_full_day_off and duration_minutes <= 0:
        raise ShareError(f"{field} has a non-positive duration")

    return preset


def extract_token(value: str) -> str:
    value = value.strip()
    if not value or len(value) > MAX_INPUT_CHARS:
        raise ShareError("invalid share input")
    if value.startswith("z.") and TOKEN_RE.fullmatch(value):
        return value

    try:
        parsed = urlsplit(value)
    except ValueError as exc:
        raise ShareError("invalid share URL") from exc

    from_hash = parse_qs(parsed.fragment, keep_blank_values=True).get("share", [])
    from_query = parse_qs(parsed.query, keep_blank_values=True).get("share", [])
    values = from_hash or from_query
    token = values[0] if values else ""
    if not TOKEN_RE.fullmatch(token):
        raise ShareError("share token was not found")
    return token


def decompress_token(token: str) -> bytes:
    if not token.startswith("z.") or len(token) > MAX_TOKEN_CHARS:
        raise ShareError("invalid or oversized share token")

    encoded = token[2:]
    if not ENCODED_RE.fullmatch(encoded) or len(encoded) % 4 == 1:
        raise ShareError("invalid base64url payload")
    padding = "=" * (-len(encoded) % 4)
    try:
        compressed = base64.urlsafe_b64decode(encoded + padding)
    except ValueError as exc:
        raise ShareError("invalid base64url payload") from exc

    inflater = zlib.decompressobj(-zlib.MAX_WBITS)
    try:
        raw = inflater.decompress(compressed, MAX_DECODED_BYTES + 1)
    except zlib.error as exc:
        raise ShareError("invalid raw DEFLATE stream") from exc
    if len(raw) > MAX_DECODED_BYTES or inflater.unconsumed_tail:
        raise ShareError(f"decoded payload exceeds {MAX_DECODED_BYTES} bytes")
    if not inflater.eof:
        raise ShareError("truncated raw DEFLATE stream")
    return raw


def decode_share(value: str) -> dict[str, Any]:
    token = extract_token(value)
    raw = decompress_token(token)
    try:
        wire = json.loads(raw.decode("utf-8", errors="strict"))
    except (UnicodeDecodeError, json.JSONDecodeError) as exc:
        raise ShareError("decoded payload is not valid UTF-8 JSON") from exc

    if not isinstance(wire, list) or len(wire) < 3:
        raise ShareError("wire payload must be [version, plan, presets]")
    if wire[0] != 1:
        raise ShareError("unsupported wire version")
    if not isinstance(wire[2], list):
        raise ShareError("wire presets must be an array")
    if len(wire[2]) > MAX_PRESET_ITEMS:
        raise ShareError(f"presets exceed {MAX_PRESET_ITEMS} items")

    plan = _normalize_plan(wire[1])
    presets = [
        _normalize_preset(preset, index) for index, preset in enumerate(wire[2])
    ]

    preset_ids = [preset["id"] for preset in presets]
    if len(preset_ids) != len(set(preset_ids)):
        raise ShareError("preset IDs must be unique")

    known_preset_ids = set(preset_ids)
    for index, shift in enumerate(plan["cycle"]):
        preset_id = shift["presetId"]
        if preset_id is not None and preset_id not in known_preset_ids:
            raise ShareError(
                f"plan.cycle[{index}].presetId does not reference a preset"
            )

    return {
        "v": 1,
        "type": "sloop-cycle-share",
        "plan": plan,
        "presets": presets,
    }


def apply_anchor_date(share: dict[str, Any], anchor_date: str) -> dict[str, Any]:
    normalized = dict(share)
    plan = dict(share["plan"])
    plan["anchorDate"] = _validate_real_date(anchor_date, "plan.anchorDate")
    normalized["plan"] = plan
    return normalized


def build_summary(share: dict[str, Any]) -> dict[str, Any]:
    plan = share["plan"]
    cycle = plan["cycle"]
    runs: list[dict[str, Any]] = []
    for index, shift in enumerate(cycle):
        label = (
            f"{shift['name']} {shift['start']}-{shift['end']}"
            f"+{shift['endDayOffset']}"
        )
        if runs and runs[-1]["label"] == label:
            runs[-1]["count"] += 1
        else:
            runs.append({"startIndex": index, "count": 1, "label": label})

    return {
        "title": plan["title"],
        "timezone": plan["timezone"],
        "cycleLength": len(cycle),
        "todayIndex": plan["todayIndex"],
        "anchorDate": plan.get("anchorDate"),
        "durationMonths": plan["durationMonths"],
        "backwardCycle": plan["backwardCycle"],
        "backwardMonths": plan["backwardMonths"],
        "includeRest": plan["includeRest"],
        "presetCount": len(share["presets"]),
        "runs": runs,
    }


def read_source(source: str) -> str:
    if source == "-":
        return sys.stdin.read()
    if source.startswith(("http://", "https://", "z.")):
        return source
    path = Path(source)
    if path.is_file():
        return path.read_text(encoding="utf-8")
    return source


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Decode a Sloop z.* share payload entirely offline."
    )
    parser.add_argument(
        "source",
        nargs="?",
        default="-",
        help="share URL, z.* token, input file, or - for stdin (default: -)",
    )
    parser.add_argument(
        "--anchor-date",
        metavar="YYYY-MM-DD",
        help="set plan.anchorDate without changing todayIndex",
    )
    parser.add_argument(
        "--summary",
        action="store_true",
        help="print a compact structural summary instead of normalized JSON",
    )
    parser.add_argument(
        "--output",
        metavar="PATH",
        help="write JSON to PATH instead of stdout",
    )
    return parser.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(sys.argv[1:] if argv is None else argv)
    try:
        source = read_source(args.source)
        share = decode_share(source)
        if args.anchor_date:
            share = apply_anchor_date(share, args.anchor_date)
        result = build_summary(share) if args.summary else share
        rendered = json.dumps(result, ensure_ascii=False, indent=2) + "\n"
        if args.output:
            Path(args.output).write_text(rendered, encoding="utf-8")
        else:
            sys.stdout.write(rendered)
        return 0
    except (OSError, ShareError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
