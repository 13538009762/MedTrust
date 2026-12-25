# -*- coding: utf-8 -*-
"""MedTrust 受控医疗数据 AI 智能体门面与运行时配置入口。"""
from __future__ import annotations

import logging
import os
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple

from formatters import (
    _extract_llm_tool_call_or_text,
    _extract_llm_tool_calls_or_text,
    _finalize_executed_tools_fallback,
    _fmt_dt,
    _fmt_txid,
    _format_clue_item,
    _format_llm_tool_result,
    _format_readable_tool_fallback,
    _format_verify_verdict_md,
    _format_verify_verdict_plain,
    _md_cell,
    _postprocess_synthesis_reply,
    _prepare_sanitized_tool_content,
    _project_tool_data_whitelist,
)
from guardrails import (
    OUT_OF_DOMAIN_PATTERNS,
    STANDARD_OUT_OF_DOMAIN_REPLY,
    _TOOL_ARGS_MODELS,
    _TOOL_NAME_MAP,
    _aexecute_controlled_tool,
    _execute_controlled_tool,
    _guard_soap_field,
    _is_forbidden_diagnosis_intent,
    _is_out_of_domain_query,
    _normalize_guard_text,
    _post_guard_non_diagnostic,
    _precheck_and_extract_context,
    _validate_controlled_tool_args,
    sanitize_agent_output,
)
from intent_router import (
    _METHOD_TO_CANONICAL_TOOL,
    _extract_target_int_id,
    _format_intent_tool_result,
    _prepare_intent_action,
)
from llm_transport import arun_function_calling_async, run_function_calling_sync
from prompts import (
    CONTROLLED_TOOLS_SCHEMA,
    _ROLE_LABELS,
    _build_system_prompt,
    apply_deepseek_thinking_options,
    build_llm_request,
    build_llm_synthesis_request,
)
from tools import (
    AsyncControlledMedicalTools,
    ControlledMedicalTools,
    GO_BACKEND_URL,
    JWTAuthError,
    MEDTRUST_JWT_SECRET,
    _read_secret_from_file,
    get_async_http_client,
    verify_session_with_gateway,
    verify_session_with_gateway_async,
)

logger = logging.getLogger(__name__)


def _parse_positive_float_env(name: str, default: float, minimum: float = 1.0) -> float:
    raw = (os.environ.get(name) or "").strip()
    if not raw:
        return default
    try:
        val = float(raw)
    except ValueError:
        return default
    return max(val, minimum)


def _load_llm_config_value(
    env_keys: Tuple[str, ...],
    dotenv_keys: Tuple[str, ...] = (),
    default: str = "",
) -> str:
    env_present = False
    for key in env_keys:
        if key in os.environ:
            env_present = True
            val = (os.environ.get(key) or "").strip()
            if val:
                return val
    # 若调用方显式在环境变量中传入了空值（如测试隔离离线运行），不再回退读取本地 .env
    if env_present:
        return default
    if dotenv_keys:
        dotenv_path = Path(__file__).resolve().parent.parent / ".env"
        for key in dotenv_keys:
            val = _read_secret_from_file(dotenv_path, key).strip()
            if val:
                return val
    return default


# 端到端 LLM 编排总时间预算（小于前端 70s 超时，确保超预算时快速降级至本地安全渲染）
AI_AGENT_TOTAL_BUDGET_SECONDS: float = _parse_positive_float_env("AI_AGENT_TOTAL_BUDGET_SECONDS", 55.0, minimum=5.0)

# WP-06: 外部 LLM (OpenAI/DeepSeek 兼容协议) Function-Calling 配置检测
_LLM_API_KEY: str = _load_llm_config_value(
    ("OPENAI_API_KEY", "DEEPSEEK_API_KEY", "AI_API_KEY"),
    ("AI_API_KEY", "DEEPSEEK_API_KEY"),
    "",
)
_LLM_API_URL: str = _load_llm_config_value(
    ("OPENAI_API_URL", "AI_API_URL"),
    ("AI_API_URL",),
    "https://api.deepseek.com",
)
_LLM_MODEL: str = _load_llm_config_value(("AI_MODEL",), ("AI_MODEL",), "deepseek-flash")
_LLM_THINKING: str = _load_llm_config_value(("AI_THINKING",), ("AI_THINKING",), "enabled")
_LLM_REASONING_EFFORT: str = _load_llm_config_value(("AI_REASONING_EFFORT",), ("AI_REASONING_EFFORT",), "high")


def _apply_deepseek_thinking_options(payload: Dict[str, Any], base_url: str, disable_thinking: bool = False) -> None:
    apply_deepseek_thinking_options(
        payload,
        base_url,
        disable_thinking=disable_thinking,
        thinking=_LLM_THINKING,
        reasoning_effort=_LLM_REASONING_EFFORT,
    )


def _build_llm_request(msg: str, user_role: str = "", user_name: str = "") -> Tuple[str, Dict[str, str], Dict[str, Any]]:
    return build_llm_request(
        msg,
        user_role=user_role,
        user_name=user_name,
        api_key=_LLM_API_KEY,
        api_url=_LLM_API_URL,
        model=_LLM_MODEL,
        thinking=_LLM_THINKING,
        reasoning_effort=_LLM_REASONING_EFFORT,
    )


def _build_llm_synthesis_request(
    round1_payload: Dict[str, Any],
    assistant_message: Dict[str, Any],
    tool_call_id: Any,
    tool_content: str = "",
    base_url: str = "",
    tool_results: Optional[List[Tuple[str, str]]] = None,
) -> Dict[str, Any]:
    return build_llm_synthesis_request(
        round1_payload,
        assistant_message,
        tool_call_id,
        tool_content=tool_content,
        base_url=base_url,
        tool_results=tool_results,
        model=_LLM_MODEL,
        thinking=_LLM_THINKING,
        reasoning_effort=_LLM_REASONING_EFFORT,
    )


class MedTrustAgent:
    """
    MedTrust 受控医疗数据 AI 智能体 (Controlled Assistant Agent)
    严格践行 Single Gatekeeper 原则：零底层数据库/IPFS/Fabric 驱动，全程携带 JWT 转发 Go 网关。
    """

    def __init__(self) -> None:
        pass

    def _run_function_calling(
        self,
        msg: str,
        tools: ControlledMedicalTools,
        user_role: str,
        user_name: str,
        session_verified: bool = False,
    ) -> Optional[Dict[str, Any]]:
        """WP-06: OpenAI 兼容 Controlled Tool Calling 同步模式（供单测与同步调用使用）。"""
        return run_function_calling_sync(
            msg,
            tools,
            user_role,
            user_name,
            session_verified=session_verified,
            verify_session_fn=verify_session_with_gateway,
            build_request_fn=_build_llm_request,
            build_synthesis_fn=_build_llm_synthesis_request,
            total_budget_seconds=AI_AGENT_TOTAL_BUDGET_SECONDS,
        )

    async def _arun_function_calling(
        self,
        msg: str,
        tools: AsyncControlledMedicalTools,
        user_role: str,
        user_name: str,
        session_verified: bool = False,
    ) -> Optional[Dict[str, Any]]:
        """异步非阻塞 OpenAI 兼容 Controlled Tool Calling（共享 httpx.AsyncClient + asyncio.sleep）。"""
        return await arun_function_calling_async(
            msg,
            tools,
            user_role,
            user_name,
            session_verified=session_verified,
            verify_session_fn=verify_session_with_gateway_async,
            build_request_fn=_build_llm_request,
            build_synthesis_fn=_build_llm_synthesis_request,
            total_budget_seconds=AI_AGENT_TOTAL_BUDGET_SECONDS,
        )

    def run(self, user_message: str, token: str, session_verified: bool = False, request_id: str = "") -> Dict[str, Any]:
        with ControlledMedicalTools(token, request_id=request_id) as tools:
            return self._run_with_tools(user_message, token, tools, session_verified=session_verified)

    async def arun(self, user_message: str, token: str, session_verified: bool = False, request_id: str = "") -> Dict[str, Any]:
        tools = AsyncControlledMedicalTools(token, request_id=request_id)
        return await self._arun_with_tools(user_message, token, tools, session_verified=session_verified)

    def _run_with_tools(
        self,
        user_message: str,
        token: str,
        tools: ControlledMedicalTools,
        session_verified: bool = False,
    ) -> Dict[str, Any]:
        early, msg, msg_lower, user_role, user_name = _precheck_and_extract_context(user_message, token, tools.trace_logs)
        if early is not None:
            return early

        if _LLM_API_KEY and _LLM_API_URL:
            llm_result = self._run_function_calling(msg, tools, user_role, user_name, session_verified=session_verified)
            if llm_result is not None:
                return llm_result

        early_intent, action = _prepare_intent_action(msg, msg_lower, user_role, user_name, tools.trace_logs)
        if early_intent is not None or action is None:
            return early_intent or {"reply": "", "tool_called": None, "tool_status": "SKIPPED", "tool_trace": tools.trace_logs}
        tool_called, method_name, kwargs, meta = action
        tool_result = getattr(tools, method_name)(**kwargs)
        return _format_intent_tool_result(tool_called, method_name, tool_result, meta, tools.trace_logs)

    async def _arun_with_tools(
        self,
        user_message: str,
        token: str,
        tools: AsyncControlledMedicalTools,
        session_verified: bool = False,
    ) -> Dict[str, Any]:
        early, msg, msg_lower, user_role, user_name = _precheck_and_extract_context(user_message, token, tools.trace_logs)
        if early is not None:
            return early

        if _LLM_API_KEY and _LLM_API_URL:
            llm_result = await self._arun_function_calling(msg, tools, user_role, user_name, session_verified=session_verified)
            if llm_result is not None:
                return llm_result

        early_intent, action = _prepare_intent_action(msg, msg_lower, user_role, user_name, tools.trace_logs)
        if early_intent is not None or action is None:
            return early_intent or {"reply": "", "tool_called": None, "tool_status": "SKIPPED", "tool_trace": tools.trace_logs}
        tool_called, method_name, kwargs, meta = action
        tool_result = await getattr(tools, method_name)(**kwargs)
        return _format_intent_tool_result(tool_called, method_name, tool_result, meta, tools.trace_logs)


__all__ = [
    "AI_AGENT_TOTAL_BUDGET_SECONDS",
    "AsyncControlledMedicalTools",
    "CONTROLLED_TOOLS_SCHEMA",
    "ControlledMedicalTools",
    "GO_BACKEND_URL",
    "JWTAuthError",
    "MEDTRUST_JWT_SECRET",
    "MedTrustAgent",
    "OUT_OF_DOMAIN_PATTERNS",
    "STANDARD_OUT_OF_DOMAIN_REPLY",
    "_LLM_API_KEY",
    "_LLM_API_URL",
    "_LLM_MODEL",
    "_LLM_REASONING_EFFORT",
    "_LLM_THINKING",
    "_METHOD_TO_CANONICAL_TOOL",
    "_ROLE_LABELS",
    "_TOOL_ARGS_MODELS",
    "_TOOL_NAME_MAP",
    "_aexecute_controlled_tool",
    "_apply_deepseek_thinking_options",
    "_build_llm_request",
    "_build_llm_synthesis_request",
    "_build_system_prompt",
    "_execute_controlled_tool",
    "_extract_llm_tool_call_or_text",
    "_extract_llm_tool_calls_or_text",
    "_extract_target_int_id",
    "_finalize_executed_tools_fallback",
    "_fmt_dt",
    "_fmt_txid",
    "_format_clue_item",
    "_format_intent_tool_result",
    "_format_llm_tool_result",
    "_format_readable_tool_fallback",
    "_format_verify_verdict_md",
    "_format_verify_verdict_plain",
    "_guard_soap_field",
    "_is_forbidden_diagnosis_intent",
    "_is_out_of_domain_query",
    "_md_cell",
    "_normalize_guard_text",
    "_post_guard_non_diagnostic",
    "_postprocess_synthesis_reply",
    "_precheck_and_extract_context",
    "_prepare_intent_action",
    "_prepare_sanitized_tool_content",
    "_project_tool_data_whitelist",
    "_validate_controlled_tool_args",
    "get_async_http_client",
    "sanitize_agent_output",
    "verify_session_with_gateway",
    "verify_session_with_gateway_async",
]
