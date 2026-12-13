from __future__ import annotations

import time
from collections.abc import Callable
from contextvars import ContextVar
from typing import TypeVar

T = TypeVar("T")


class WaitTimeout(AssertionError):
    pass


_deadline = ContextVar("poll_deadline", default=None)


def remaining(timeout):
    deadline = _deadline.get()
    if deadline is None:
        return timeout
    budget = deadline - time.monotonic()
    if budget <= 0:
        raise WaitTimeout("poll deadline exceeded")
    return min(timeout, budget)


def wait_for(
    predicate: Callable[[], T], timeout=60, interval=1, description="condition"
) -> T:
    deadline = time.monotonic() + remaining(timeout)
    token = _deadline.set(deadline)
    try:
        while time.monotonic() < deadline:
            value = predicate()
            if value and time.monotonic() <= deadline:
                return value
            time.sleep(max(0, min(interval, deadline - time.monotonic())))
        raise WaitTimeout(f"timeout waiting for {description}")
    finally:
        _deadline.reset(token)
