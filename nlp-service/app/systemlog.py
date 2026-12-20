"""VERIFY-LOG-1 decision-event envelope for the NLP service.

Decision events are single JSON objects on stdout, using the same envelope as
backend/systemlog. They contain technical metadata only — never note text or
raw exception messages.
"""

import json
import os
import sys
from datetime import datetime, timezone
from typing import Any, Optional

_SERVICE = "nlp"
_LAYER = "nlp"
_LEVELS = {"debug": 10, "info": 20, "warn": 30, "error": 40}


def _configured_level() -> int:
    return _LEVELS.get(os.environ.get("SYSTEM_LOG_LEVEL", "info").strip().lower(), 20)


def emit_system_event(
    *,
    level: str,
    event: str,
    msg: str,
    data: Optional[dict[str, Any]] = None,
    request_id: str = "",
) -> None:
    """Emit one decision event in the VERIFY-LOG-1 JSON envelope."""
    numeric = _LEVELS.get(level, 20)
    if numeric < _configured_level():
        return
    record = {
        "ts": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
        "level": level,
        "service": _SERVICE,
        "event": event,
        "msg": msg,
        "layer": _LAYER,
        "request_id": request_id,
        "data": data or {},
    }
    sys.stdout.write(json.dumps(record, ensure_ascii=False, separators=(",", ":")) + "\n")
    sys.stdout.flush()
