# -*- coding: utf-8 -*-
"""LLM Function-Calling 传输层：共享预算与退避重试状态机 + 同步/异步薄传输执行器。"""
from __future__ import annotations

import asyncio
import logging
import time
from typing import Any, Awaitable, Callable, Dict, List, Optional, Tuple

import httpx
import requests

import tools as tools_module
from formatters import (
    _extract_llm_tool_calls_or_text,
    _finalize_executed_tools_fallback,
    _format_readable_tool_fallback,
    _postprocess_synthesis_reply,
    _prepare_sanitized_tool_content,
)
from guardrails import _aexecute_controlled_tool, _execute_controlled_tool

logger = logging.getLogger(__name__)

_RETRYABLE_STATUS_CODES: Tuple[int, ...] = (429, 500, 502, 503, 504)
_ROUND1_MAX_RETRIES: int = 2
_ROUND2_MAX_RETRIES: int = 1
_ROUND1_MIN_BUDGET: float = 5.0
_ROUND2_START_MIN_BUDGET: float = 6.0
_ROUND2_RETRY_MIN_BUDGET: float = 8.0
_ROUND2_MIN_ATTEMPT_BUDGET: float = 3.0


def _auth_rejected_reply(status_code: int, err_msg: str, trace_logs: List[Dict[str, Any]]) -> Dict[str, Any]:
    return {
        "reply": f"【鉴权失败 ({status_code})】{err_msg}，已拒绝调用外部大模型。",
        "tool_called": None,
        "tool_status": "AUTH_REJECTED",
        "tool_trace": trace_logs,
    }


def _compute_round1_timeout(remaining: float) -> float:
    return min(40.0, max(5.0, remaining))


def _compute_round2_timeout(remaining: float) -> float:
    return min(25.0, max(3.0, remaining))


def _should_retry_round1(deadline: float, attempt: int, max_retries: int = _ROUND1_MAX_RETRIES) -> Optional[float]:
    if attempt < max_retries and (deadline - time.monotonic()) >= _ROUND1_MIN_BUDGET:
        return 0.5 * (2 ** attempt)
    return None


def _should_retry_round2(deadline: float, attempt: int) -> Optional[float]:
    if attempt < _ROUND2_MAX_RETRIES and (deadline - time.monotonic()) >= _ROUND2_RETRY_MIN_BUDGET:
        return 0.5
    return None


def _build_synthesis_payload_for_executed(
    round1_payload: Dict[str, Any],
    resp_json: Dict[str, Any],
    executed: List[Tuple[str, str, Any, str]],
    url: str,
    build_synthesis_fn: Callable[..., Dict[str, Any]],
) -> Dict[str, Any]:
    assistant_msg = (resp_json.get("choices") or [{}])[0].get("message") or {}
    tool_pairs = [(item[0], item[3]) for item in executed]
    return build_synthesis_fn(
        round1_payload,
        assistant_msg,
        tool_pairs[0][0],
        tool_pairs[0][1],
        url,
        tool_results=tool_pairs,
    )


def run_function_calling_sync(
    msg: str,
    ctools: tools_module.ControlledMedicalTools,
    user_role: str,
    user_name: str,
    *,
    session_verified: bool = False,
    verify_session_fn: Callable[..., Tuple[bool, int, str]],
    build_request_fn: Callable[..., Tuple[str, Dict[str, str], Dict[str, Any]]],
    build_synthesis_fn: Callable[..., Dict[str, Any]],
    total_budget_seconds: float,
) -> Optional[Dict[str, Any]]:
    """OpenAI 兼容 Controlled Tool Calling 同步传输（共用时间预算与退避策略）。"""
    try:
        if not session_verified:
            ok, status_code, err_msg = verify_session_fn(
                getattr(ctools, "token", ""),
                request_id=getattr(ctools, "request_id", ""),
            )
            if not ok:
                return _auth_rejected_reply(status_code, err_msg, ctools.trace_logs)
        deadline = time.monotonic() + total_budget_seconds
        url, headers, payload = build_request_fn(msg, user_role=user_role, user_name=user_name)
        resp: Optional[requests.Response] = None
        for attempt in range(_ROUND1_MAX_RETRIES + 1):
            remaining = deadline - time.monotonic()
            if remaining < _ROUND1_MIN_BUDGET and attempt > 0:
                break
            r1_read_timeout = _compute_round1_timeout(remaining)
            try:
                resp = requests.post(url, headers=headers, json=payload, timeout=(3.05, r1_read_timeout), allow_redirects=False)
            except (requests.Timeout, requests.ConnectionError) as req_exc:
                delay = _should_retry_round1(deadline, attempt)
                if delay is not None:
                    time.sleep(delay)
                    continue
                logger.warning("LLM request transient failure after retries: %s", req_exc)
                return None
            if resp.status_code in _RETRYABLE_STATUS_CODES:
                delay = _should_retry_round1(deadline, attempt)
                if delay is not None:
                    time.sleep(delay)
                    continue
            break
        if resp is None or resp.status_code != 200:
            return None

        resp_json = resp.json()
        early, call_specs = _extract_llm_tool_calls_or_text(resp_json, msg, user_role, ctools.trace_logs)
        if early is not None:
            return early
        if not call_specs:
            return None

        executed: List[Tuple[str, str, Any, str]] = []
        for call_id, name, args in call_specs:
            res = _execute_controlled_tool(ctools, name, args)
            if isinstance(res, dict) and res.get("code") == 401:
                return _format_readable_tool_fallback(name, res, ctools.trace_logs)
            content = _prepare_sanitized_tool_content(name, res)
            executed.append((call_id, name, res, content))

        joined_tool_names = ",".join(item[1] for item in executed)
        remaining = deadline - time.monotonic()
        if remaining >= _ROUND2_START_MIN_BUDGET:
            try:
                synth_payload = _build_synthesis_payload_for_executed(payload, resp_json, executed, url, build_synthesis_fn)
                synth_resp: Optional[requests.Response] = None
                for attempt in range(_ROUND2_MAX_RETRIES + 1):
                    r2_remaining = deadline - time.monotonic()
                    if r2_remaining < _ROUND2_MIN_ATTEMPT_BUDGET:
                        break
                    r2_read_timeout = _compute_round2_timeout(r2_remaining)
                    try:
                        synth_resp = requests.post(url, headers=headers, json=synth_payload, timeout=(3.05, r2_read_timeout), allow_redirects=False)
                    except (requests.Timeout, requests.ConnectionError) as req_exc:
                        delay = _should_retry_round2(deadline, attempt)
                        if delay is not None:
                            time.sleep(delay)
                            continue
                        logger.warning("LLM synthesis request failed: %s", req_exc)
                        break
                    if synth_resp.status_code in _RETRYABLE_STATUS_CODES:
                        delay = _should_retry_round2(deadline, attempt)
                        if delay is not None:
                            time.sleep(delay)
                            continue
                    break
                if synth_resp is not None and synth_resp.status_code == 200:
                    synthesized = _postprocess_synthesis_reply(synth_resp.json(), joined_tool_names, ctools.trace_logs)
                    if synthesized is not None:
                        return synthesized
            except (requests.RequestException, ValueError, KeyError, TypeError) as synth_exc:
                logger.warning("LLM synthesis fallback to readable formatter: %s", synth_exc)
        else:
            logger.info("LLM synthesis skipped: remaining time budget %.2fs < %.1fs", remaining, _ROUND2_START_MIN_BUDGET)

        return _finalize_executed_tools_fallback(executed, joined_tool_names, ctools.trace_logs)
    except (requests.RequestException, ValueError, KeyError, TypeError) as exc:
        logger.warning("LLM function calling fallback due to error: %s", exc)
        return None


async def arun_function_calling_async(
    msg: str,
    ctools: tools_module.AsyncControlledMedicalTools,
    user_role: str,
    user_name: str,
    *,
    session_verified: bool = False,
    verify_session_fn: Callable[..., Awaitable[Tuple[bool, int, str]]],
    build_request_fn: Callable[..., Tuple[str, Dict[str, str], Dict[str, Any]]],
    build_synthesis_fn: Callable[..., Dict[str, Any]],
    total_budget_seconds: float,
) -> Optional[Dict[str, Any]]:
    """异步非阻塞 OpenAI 兼容 Controlled Tool Calling（共享 httpx.AsyncClient + asyncio.sleep）。"""
    try:
        if not session_verified:
            ok, status_code, err_msg = await verify_session_fn(
                getattr(ctools, "token", ""),
                request_id=getattr(ctools, "request_id", ""),
            )
            if not ok:
                return _auth_rejected_reply(status_code, err_msg, ctools.trace_logs)
        deadline = time.monotonic() + total_budget_seconds
        url, headers, payload = build_request_fn(msg, user_role=user_role, user_name=user_name)
        client = tools_module.get_async_http_client()
        resp: Optional[httpx.Response] = None
        for attempt in range(_ROUND1_MAX_RETRIES + 1):
            remaining = deadline - time.monotonic()
            if remaining < _ROUND1_MIN_BUDGET and attempt > 0:
                break
            r1_timeout = httpx.Timeout(connect=3.05, read=_compute_round1_timeout(remaining), write=10.0, pool=5.0)
            try:
                resp = await client.post(url, headers=headers, json=payload, timeout=r1_timeout)
            except httpx.HTTPError as req_exc:
                delay = _should_retry_round1(deadline, attempt)
                if delay is not None:
                    await asyncio.sleep(delay)
                    continue
                logger.warning("Async LLM request transient failure after retries: %s", req_exc)
                return None
            if resp.status_code in _RETRYABLE_STATUS_CODES:
                delay = _should_retry_round1(deadline, attempt)
                if delay is not None:
                    await asyncio.sleep(delay)
                    continue
            break
        if resp is None or resp.status_code != 200:
            return None

        resp_json = resp.json()
        early, call_specs = _extract_llm_tool_calls_or_text(resp_json, msg, user_role, ctools.trace_logs)
        if early is not None:
            return early
        if not call_specs:
            return None

        executed: List[Tuple[str, str, Any, str]] = []
        for call_id, name, args in call_specs:
            res = await _aexecute_controlled_tool(ctools, name, args)
            if isinstance(res, dict) and res.get("code") == 401:
                return _format_readable_tool_fallback(name, res, ctools.trace_logs)
            content = _prepare_sanitized_tool_content(name, res)
            executed.append((call_id, name, res, content))

        joined_tool_names = ",".join(item[1] for item in executed)
        remaining = deadline - time.monotonic()
        if remaining >= _ROUND2_START_MIN_BUDGET:
            try:
                synth_payload = _build_synthesis_payload_for_executed(payload, resp_json, executed, url, build_synthesis_fn)
                synth_resp: Optional[httpx.Response] = None
                for attempt in range(_ROUND2_MAX_RETRIES + 1):
                    r2_remaining = deadline - time.monotonic()
                    if r2_remaining < _ROUND2_MIN_ATTEMPT_BUDGET:
                        break
                    r2_timeout = httpx.Timeout(connect=3.05, read=_compute_round2_timeout(r2_remaining), write=10.0, pool=5.0)
                    try:
                        synth_resp = await client.post(url, headers=headers, json=synth_payload, timeout=r2_timeout)
                    except httpx.HTTPError as req_exc:
                        delay = _should_retry_round2(deadline, attempt)
                        if delay is not None:
                            await asyncio.sleep(delay)
                            continue
                        logger.warning("Async LLM synthesis request failed: %s", req_exc)
                        break
                    if synth_resp.status_code in _RETRYABLE_STATUS_CODES:
                        delay = _should_retry_round2(deadline, attempt)
                        if delay is not None:
                            await asyncio.sleep(delay)
                            continue
                    break
                if synth_resp is not None and synth_resp.status_code == 200:
                    synthesized = _postprocess_synthesis_reply(synth_resp.json(), joined_tool_names, ctools.trace_logs)
                    if synthesized is not None:
                        return synthesized
            except (httpx.HTTPError, ValueError, KeyError, TypeError) as synth_exc:
                logger.warning("Async LLM synthesis fallback to readable formatter: %s", synth_exc)
        else:
            logger.info("Async LLM synthesis skipped: remaining time budget %.2fs < %.1fs", remaining, _ROUND2_START_MIN_BUDGET)

        return _finalize_executed_tools_fallback(executed, joined_tool_names, ctools.trace_logs)
    except (httpx.HTTPError, ValueError, KeyError, TypeError) as exc:
        logger.warning("Async LLM function calling fallback due to error: %s", exc)
        return None
