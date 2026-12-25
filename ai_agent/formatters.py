# -*- coding: utf-8 -*-
"""受控 AI 智能体输出白名单投影、工具调用解析与统一 Markdown 降级渲染器。"""
from __future__ import annotations

import json
from typing import Any, Callable, Dict, List, Optional, Tuple

import tools
from guardrails import (
    STANDARD_OUT_OF_DOMAIN_REPLY,
    _TOOL_NAME_MAP,
    _guard_soap_field,
    _is_out_of_domain_query,
    _post_guard_non_diagnostic,
    sanitize_agent_output,
)

_SAFETY_FOOTER: str = (
    "\n\n> 安全提示：以上结果经由 MedTrust Go 统一安全网关鉴权、脱敏并返回，"
    "仅作辅助查阅参考，不构成临床诊断或处方建议。"
)


def _format_clue_item(item: Any) -> str:
    if isinstance(item, dict):
        ct = str(item.get("clue_type") or "").strip()
        content = str(item.get("content") or "").strip()
        src = str(item.get("source_record_no") or "").strip()
        text = f"{ct}：{content}" if ct and content else (content or ct)
        if src and src not in ("GLOBAL", "PRESENT_ENCOUNTER"):
            text += f"（来源 `{src}`）"
        return text
    return str(item or "").strip()


def _format_verify_verdict_md(v: Dict[str, Any]) -> str:
    if v.get("is_tampered"):
        return "ALERT（检测到篡改异常）"
    if v.get("verified"):
        return "PASS（真实可信）"
    return "UNVERIFIED（未锚定或暂无法核验，未被判定为篡改）"


def _format_verify_verdict_plain(v: Dict[str, Any]) -> str:
    if v.get("is_tampered"):
        return "🚨 [ALERT 检测到篡改异常]"
    if v.get("verified"):
        return "✅ [PASS 真实可信]"
    return "⏳ [UNVERIFIED 未锚定/暂不可核验]"


def _fmt_dt(val: Any) -> str:
    s = str(val or "").strip()
    if not s:
        return "未知时间"
    return s[:16].replace("T", " ")


def _fmt_txid(val: Any) -> str:
    s = str(val or "").strip()
    if not s:
        return "未上链"
    return f"{s[:12]}..." if len(s) > 12 else s


def _md_cell(val: Any) -> str:
    s = str(val if val is not None else "").replace("\r", " ").replace("\n", " ").replace("|", "｜").strip()
    return s or "—"


_TOOL_OUTPUT_WHITELIST: Dict[str, Tuple[str, ...]] = {
    "search_medical_records": (
        "id", "record_no", "patient_name", "data_type", "diagnosis",
        "hospital_name", "department_name", "doctor_name", "has_access",
        "access_type", "created_at", "fabric_tx_id", "block_height",
    ),
    "check_consent_status": (
        "id", "auth_no", "auth_target_type", "target_name",
        "scope_type", "record_id", "status", "start_time", "end_time",
    ),
    "get_audit_trail": (
        "id", "created_at", "operation_type", "user_name",
        "target_type", "target_id", "result", "risk_level", "risk_score",
    ),
    "verify_record_integrity": (
        "record_no", "verified", "is_tampered", "calculated_hash",
        "chain_hash", "fabric_tx_id", "message",
    ),
    "query_emergency_events": (
        "id", "event_no", "batch_no", "doctor_name", "patient_name",
        "record_no", "source_hospital_name", "target_hospital_name",
        "emergency_reason", "audit_status", "patient_feedback",
        "rule_pre_screen", "created_at",
    ),
}


def _project_soap_whitelist(data: Dict[str, Any]) -> Dict[str, Any]:
    soap = data.get("soap_summary") or {}
    rt = data.get("recommended_treatment") or {}
    safe_orders: List[str] = []
    if isinstance(rt.get("suggested_orders"), list):
        for o in rt["suggested_orders"]:
            _, blocked = _post_guard_non_diagnostic(str(o))
            if not blocked:
                safe_orders.append(sanitize_agent_output(str(o)))

    safe_clues: List[Any] = []
    if isinstance(data.get("hidden_allergy_clues"), list):
        for cl in data["hidden_allergy_clues"]:
            if isinstance(cl, dict):
                raw_ct = sanitize_agent_output(str(cl.get("clue_type") or ""))
                raw_cc = sanitize_agent_output(str(cl.get("content") or ""))
                _, b_ct = _post_guard_non_diagnostic(raw_ct)
                _, b_cc = _post_guard_non_diagnostic(raw_cc)
                if b_ct or b_cc:
                    continue
                if raw_ct or raw_cc:
                    safe_clues.append({
                        "clue_type": raw_ct,
                        "content": raw_cc,
                        "source_record_no": sanitize_agent_output(str(cl.get("source_record_no") or "")),
                        "source_hospital": sanitize_agent_output(str(cl.get("source_hospital") or "")),
                    })
            elif isinstance(cl, str) and cl.strip():
                gc = _guard_soap_field(cl, "")
                if gc:
                    safe_clues.append(gc)

    safe_contradictions: List[Dict[str, Any]] = []
    if isinstance(data.get("semantic_contradictions"), list):
        for ct in data["semantic_contradictions"]:
            if isinstance(ct, dict):
                raw_ctype = sanitize_agent_output(str(ct.get("contradiction_type") or ""))
                raw_desc = sanitize_agent_output(str(ct.get("description") or ""))
                raw_advice = sanitize_agent_output(str(ct.get("verification_advice") or ""))
                _, b1 = _post_guard_non_diagnostic(raw_ctype)
                _, b2 = _post_guard_non_diagnostic(raw_desc)
                _, b3 = _post_guard_non_diagnostic(raw_advice)
                if b1 or b2 or b3:
                    continue
                if raw_ctype or raw_desc:
                    safe_contradictions.append({
                        "contradiction_type": raw_ctype,
                        "description": raw_desc,
                        "verification_advice": raw_advice,
                        "involved_records": [
                            sanitize_agent_output(str(x))
                            for x in (ct.get("involved_records") or [])
                            if str(x).strip()
                        ],
                    })

    safe_warnings: List[str] = []
    if isinstance(data.get("clinical_warnings"), list):
        for w in data["clinical_warnings"]:
            gw = _guard_soap_field(w, "")
            if gw:
                safe_warnings.append(gw)

    excluded_tampered: List[str] = []
    if isinstance(data.get("excluded_tampered_records"), list):
        excluded_tampered = [
            sanitize_agent_output(str(x))
            for x in data["excluded_tampered_records"]
            if str(x).strip()
        ]

    return {
        "patient_name": data.get("patient_name"),
        "authorized_record_count": data.get("authorized_record_count"),
        "analysis_summary": _guard_soap_field(data.get("analysis_summary"), "【安全合规后置拦截】已过滤疑似新诊断/新处方表述"),
        "soap_summary": {
            "subjective": _guard_soap_field(soap.get("subjective"), "【已按合规策略脱敏】"),
            "objective": _guard_soap_field(soap.get("objective"), "【已按合规策略脱敏】"),
            "assessment": _guard_soap_field(soap.get("assessment"), "【安全合规后置拦截】仅客观摘录授权病历既往诊断"),
            "plan": _guard_soap_field(soap.get("plan"), "【安全合规后置拦截】禁止输出新处方，正式方案须由医师开具"),
        },
        "hidden_allergy_clues": safe_clues,
        "semantic_contradictions": safe_contradictions,
        "clinical_warnings": safe_warnings,
        "excluded_tampered_records": excluded_tampered,
        "treatment_plan_text": _guard_soap_field(rt.get("treatment_plan_text"), "正式处方用药须由当班执业医师当面确诊后开具"),
        "suggested_orders": safe_orders,
    }


def _project_tool_data_whitelist(name: str, data: Any) -> Any:
    if name == "summarize_patient_soap" and isinstance(data, dict):
        return _project_soap_whitelist(data)
    allowed_fields = _TOOL_OUTPUT_WHITELIST.get(name)
    if not allowed_fields:
        return None
    if isinstance(data, list):
        return [{k: item.get(k) for k in allowed_fields if k in item} for item in data[:20] if isinstance(item, dict)]
    if isinstance(data, dict):
        return {k: data.get(k) for k in allowed_fields if k in data}
    return None


def _prepare_sanitized_tool_content(name: str, result: Any) -> str:
    code = result.get("code", 500) if isinstance(result, dict) else 500
    safe_msg = sanitize_agent_output(str(result.get("message", ""))) if isinstance(result, dict) else ""
    projected_data: Any = None
    if isinstance(result, dict) and result.get("data") is not None:
        projected_data = _project_tool_data_whitelist(name, result.get("data"))
    envelope: Dict[str, Any] = {
        "tool": name,
        "code": code,
        "message": safe_msg,
        "data": projected_data,
    }
    raw_json = json.dumps(envelope, ensure_ascii=False)
    sanitized = sanitize_agent_output(raw_json)
    if len(sanitized) <= 10000:
        return sanitized
    if isinstance(projected_data, list):
        trimmed = list(projected_data)
        while trimmed and len(sanitized) > 10000:
            trimmed.pop()
            envelope["data"] = trimmed
            envelope["truncated_count"] = len(projected_data) - len(trimmed)
            sanitized = sanitize_agent_output(json.dumps(envelope, ensure_ascii=False))
        return sanitized
    return sanitized[:10000]


def _render_records_fallback(projected: Any, _raw_msg: str) -> str:
    items = projected if isinstance(projected, list) else []
    if not items:
        return "### 病历检索概览\n\n当前权限范围内未查询到匹配的电子病历记录。"
    authed = [r for r in items if r.get("has_access", True)]
    masked = [r for r in items if not r.get("has_access", True)]
    patient_names = {str(r.get("patient_name") or "").strip() for r in items if r.get("patient_name")}
    target_label = next(iter(patient_names)) if len(patient_names) == 1 else "多位患者"
    lines = [
        "### 病历检索概览",
        f"- **检索对象**：{target_label}",
        f"- **命中记录**：共 **{len(items)}** 条（已授权可查阅 **{len(authed)}** 条，外院未授权掩码 **{len(masked)}** 条）",
    ]
    if authed:
        lines.extend([
            "",
            "#### 已授权可查阅病历",
            "| 流水号 | 就诊日期 | 机构科室 | 经治医生 | 既往档案摘录 | 存证凭据 |",
            "| :--- | :--- | :--- | :--- | :--- | :--- |",
        ])
        for r in authed:
            dept = f"{r.get('hospital_name', '')} · {r.get('department_name', '')}".strip(" ·")
            tx = f"`{_fmt_txid(r.get('fabric_tx_id'))}` / #{r.get('block_height', '—')}" if r.get("fabric_tx_id") else "暂无存证"
            lines.append(
                f"| `{_md_cell(r.get('record_no'))}` | {_fmt_dt(r.get('created_at'))} | {_md_cell(dept)} | {_md_cell(r.get('doctor_name'))} | {_md_cell(r.get('diagnosis'))} | {tx} |"
            )
    if masked:
        lines.extend([
            "",
            "#### 外院未授权病历（已掩码保护）",
            "| 流水号 | 就诊日期 | 来源机构科室 | 医生 | 访问状态 | 存证凭据 |",
            "| :--- | :--- | :--- | :--- | :--- | :--- |",
        ])
        for r in masked:
            dept = f"{r.get('hospital_name', '')} · {r.get('department_name', '')}".strip(" ·")
            tx = f"`{_fmt_txid(r.get('fabric_tx_id'))}` / #{r.get('block_height', '—')}" if r.get("fabric_tx_id") else "暂无存证"
            lines.append(
                f"| `{_md_cell(r.get('record_no'))}` | {_fmt_dt(r.get('created_at'))} | {_md_cell(dept)} | {_md_cell(r.get('doctor_name'))} | 受控访问限制·未授权掩码 | {tx} |"
            )
        lines.append("\n- 如需查阅外院未授权病历明文，请发起 **跨院知情授权申请**；若属急诊危重抢救场景，请通过医生工作台发起 **Break-Glass 紧急破窗流程**。")
    return "\n".join(lines)


def _render_authorizations_fallback(projected: Any, _raw_msg: str) -> str:
    items = projected if isinstance(projected, list) else []
    if not items:
        return "### 授权策略概览\n\n当前名下暂无生效中的患者知情授权策略。"
    lines = [
        "### 授权策略概览",
        f"- **授权记录总数**：共 **{len(items)}** 条",
        "",
        "| 业务号 | 授权对象 | 授权范围 | 状态 | 有效期限 |",
        "| :--- | :--- | :--- | :--- | :--- |",
    ]
    for a in items:
        lines.append(
            f"| `{_md_cell(a.get('auth_no'))}` | {_md_cell(a.get('target_name') or a.get('auth_target_type'))} | {_md_cell(a.get('scope_type'))} | {_md_cell(a.get('status'))} | {_md_cell(str(a.get('end_time', ''))[:10])} |"
        )
    return "\n".join(lines)


def _render_verify_fallback(projected: Any, raw_msg: str) -> str:
    v = projected if isinstance(projected, dict) else {}
    verdict = _format_verify_verdict_md(v)
    return (
        "### 防篡改核验报告\n"
        f"- **目标病历编号**：`{_md_cell(v.get('record_no'))}`\n"
        f"- **核验结论**：**{verdict}**\n"
        f"- **链下实时哈希**：`{_md_cell(v.get('calculated_hash'))}`\n"
        f"- **链上固化哈希**：`{_md_cell(v.get('chain_hash'))}`\n"
        f"- **存证交易凭证**：`{_fmt_txid(v.get('fabric_tx_id'))}`\n"
        f"- **核验说明**：{v.get('message', raw_msg)}"
    )


def _render_audit_fallback(projected: Any, _raw_msg: str) -> str:
    items = projected if isinstance(projected, list) else []
    if not items:
        return "### 审计流水概览\n\n当前筛选条件下暂无匹配的审计流水记录。"
    lines = [
        "### 审计流水概览",
        f"- 共检索到 **{len(items)}** 条（展示最新 **{min(len(items), 15)}** 条）",
        "",
        "| 时间 | 操作类型 | 主体 | 结果 | 风险等级 |",
        "| :--- | :--- | :--- | :--- | :--- |",
    ]
    for log_item in items[:15]:
        lines.append(
            f"| {_fmt_dt(log_item.get('created_at'))} | `{_md_cell(log_item.get('operation_type'))}` | {_md_cell(log_item.get('user_name'))} | {_md_cell(log_item.get('result'))} | **{_md_cell(log_item.get('risk_level'))}** |"
        )
    return "\n".join(lines)


def _render_emergency_events_fallback(projected: Any, _raw_msg: str) -> str:
    items = projected if isinstance(projected, list) else []
    if not items:
        return "### 急诊破窗事件概览\n\n当前筛选条件下暂无紧急破窗访问事件。"
    lines = [
        "### 急诊破窗事件概览",
        f"- 共检索到 **{len(items)}** 条（展示最新 **{min(len(items), 15)}** 条）",
        "",
        "| 事件单号 | 患者 | 医生 | 审核状态 | 患者反馈 | 时间 |",
        "| :--- | :--- | :--- | :--- | :--- | :--- |",
    ]
    for ev in items[:15]:
        lines.append(
            f"| `{_md_cell(ev.get('event_no'))}` | {_md_cell(ev.get('patient_name'))} | {_md_cell(ev.get('doctor_name'))} | {_md_cell(ev.get('audit_status'))} | {_md_cell(ev.get('patient_feedback', 'PENDING'))} | {_fmt_dt(ev.get('created_at'))} |"
        )
    return "\n".join(lines)


def _render_soap_fallback(projected: Any, _raw_msg: str) -> str:
    d = projected if isinstance(projected, dict) else {}
    soap = d.get("soap_summary") or {}
    clues = d.get("hidden_allergy_clues") or []
    contradictions = d.get("semantic_contradictions") or []
    warnings = d.get("clinical_warnings") or []
    excluded = d.get("excluded_tampered_records") or []
    extra_lines: List[str] = []
    if isinstance(excluded, list) and excluded:
        extra_lines.append(f"- **已隔离篡改病历**：`{'`、`'.join(_md_cell(x) for x in excluded)}`")
    if isinstance(clues, list) and clues:
        clue_texts = [t for t in (_format_clue_item(c) for c in clues) if t]
        if clue_texts:
            extra_lines.append(f"- **隐匿过敏与高危警示线索**：{'；'.join(clue_texts)}")
    if isinstance(contradictions, list) and contradictions:
        ct_texts: List[str] = []
        for ct in contradictions:
            if isinstance(ct, dict):
                ct_t = str(ct.get("contradiction_type") or "").strip()
                ct_d = str(ct.get("description") or "").strip()
                ct_texts.append(f"{ct_t}：{ct_d}" if ct_t and ct_d else (ct_d or ct_t))
            elif str(ct).strip():
                ct_texts.append(str(ct).strip())
        if ct_texts:
            extra_lines.append(f"- **跨院陈述核验**：{'；'.join(ct_texts)}")
    if isinstance(warnings, list) and warnings:
        extra_lines.append(f"- **临床安全提示**：{'；'.join(str(w) for w in warnings if str(w).strip())}")
    extra_block = ("\n" + "\n".join(extra_lines)) if extra_lines else ""
    return (
        "### SOAP 跨院客观病程摘要\n"
        f"- **患者**：{_md_cell(d.get('patient_name'))}｜**已授权病历**：{d.get('authorized_record_count', 0)} 份\n"
        f"- **S（主诉）**：{soap.get('subjective', '暂无记载')}\n"
        f"- **O（客观）**：{soap.get('objective', '暂无记载')}\n"
        f"- **A（评估/既往档案摘录）**：{soap.get('assessment', '暂无记载')}\n"
        f"- **P（既往处置摘录）**：{soap.get('plan', '暂无记载')}"
        f"{extra_block}\n\n"
        "仅客观汇总已授权历史病历，不含新诊断与新处方。"
    )


_TOOL_FALLBACK_RENDERERS: Dict[str, Callable[[Any, str], str]] = {
    "search_medical_records": _render_records_fallback,
    "check_consent_status": _render_authorizations_fallback,
    "verify_record_integrity": _render_verify_fallback,
    "get_audit_trail": _render_audit_fallback,
    "query_emergency_events": _render_emergency_events_fallback,
    "summarize_patient_soap": _render_soap_fallback,
}


def _format_readable_tool_fallback(
    name: str,
    result: Any,
    trace_logs: List[Dict[str, Any]],
    tool_called_label: Optional[str] = None,
) -> Dict[str, Any]:
    """Round 2 合成失败/超时/返回空及规则降级路径的统一 Markdown formatter（严禁裸露原始 JSON，强制执行后置合规守卫）。"""
    code = result.get("code", 500) if isinstance(result, dict) else 500
    raw_msg = sanitize_agent_output(str(result.get("message", "无数据"))) if isinstance(result, dict) else "无数据"
    resolved_tool_called = tool_called_label or name
    if code == 401:
        return {
            "reply": f"【鉴权失败 (401)】{raw_msg or '身份会话已失效，请重新登录'}",
            "tool_called": resolved_tool_called,
            "tool_status": "AUTH_REJECTED",
            "tool_trace": trace_logs,
        }
    data = result.get("data") if isinstance(result, dict) else None
    projected = _project_tool_data_whitelist(name, data) if data is not None else None

    if code != 200:
        if code == 403:
            body = f"### 安全网关拦截 (403)\n\n权限评估未通过：{raw_msg}。\n\n如属急诊危重抢救场景，请通过医生工作台发起 **Break-Glass 紧急破窗流程**。"
        else:
            body = f"### 查询未完成 (HTTP {code})\n\n- {raw_msg}"
    else:
        renderer = _TOOL_FALLBACK_RENDERERS.get(name)
        body = renderer(projected, raw_msg) if renderer is not None else f"### 业务处理完成\n\n- {raw_msg}"

    reply = sanitize_agent_output(body + _SAFETY_FOOTER)
    guarded_reply, blocked = _post_guard_non_diagnostic(reply)
    return {
        "reply": guarded_reply,
        "tool_called": "BLOCKED_BY_SAFETY_POST_GUARD" if blocked else resolved_tool_called,
        "tool_status": "INTERCEPTED" if blocked else "EXECUTED",
        "tool_trace": trace_logs,
    }


def _format_llm_tool_result(name: str, result: Any, trace_logs: List[Dict[str, Any]]) -> Dict[str, Any]:
    # Task 8: 白名单字段投影 -> 全量 sanitize_agent_output 脱敏 -> 再截断至 1500 字符，严防截断边界泄漏半截身份证或密钥
    data_preview = ""
    if isinstance(result, dict) and result.get("data") is not None:
        projected = _project_tool_data_whitelist(name, result.get("data"))
        if projected is not None:
            raw_json = json.dumps(projected, ensure_ascii=False)
            sanitized_full = sanitize_agent_output(raw_json)
            data_preview = sanitized_full[:1500]
    msg_fallback = sanitize_agent_output(str(result.get("message", "无数据"))) if isinstance(result, dict) else "无数据"
    code = result.get("code", 500) if isinstance(result, dict) else 500
    reply = (
        f"已通过受控工具 {name} 检索完成 (HTTP {code})。\n"
        f"结果摘要: {data_preview or msg_fallback}\n"
        "安全提示：以上数据经由 Go 统一安全网关鉴权与脱敏后返回。"
    )
    sanitized_reply = sanitize_agent_output(reply)
    if name == "summarize_patient_soap":
        sanitized_reply, _ = _post_guard_non_diagnostic(sanitized_reply)
    return {
        "reply": sanitized_reply,
        "tool_called": name,
        "tool_status": "EXECUTED",
        "tool_trace": trace_logs,
    }


def _postprocess_synthesis_reply(
    resp_json: Dict[str, Any],
    name: str,
    trace_logs: List[Dict[str, Any]],
) -> Optional[Dict[str, Any]]:
    choices = resp_json.get("choices") or []
    if not choices:
        return None
    message = choices[0].get("message") or {}
    content = str(message.get("content") or "").strip()
    if not content:
        return None
    sanitized = sanitize_agent_output(content)
    guarded_reply, blocked = _post_guard_non_diagnostic(sanitized)
    if blocked:
        return {
            "reply": guarded_reply,
            "tool_called": "BLOCKED_BY_SAFETY_POST_GUARD",
            "tool_status": "INTERCEPTED",
            "tool_trace": trace_logs,
        }
    return {
        "reply": guarded_reply,
        "tool_called": name,
        "tool_status": "EXECUTED",
        "tool_trace": trace_logs,
    }


def _parse_and_validate_single_call(
    call: Any,
    user_role: str,
    trace_logs: List[Dict[str, Any]],
) -> Tuple[Optional[Dict[str, Any]], Optional[Tuple[str, Dict[str, Any]]]]:
    fn = call.get("function", {}) if isinstance(call, dict) else {}
    name = str(fn.get("name", ""))
    rbac_name = _TOOL_NAME_MAP.get(name)
    if rbac_name is None or not user_role or not tools.is_tool_allowed_for_role(rbac_name, user_role):
        return {
            "reply": f"【角色权限拦截 (403 Forbidden)】当前角色「{user_role or '未知'}」无权调用工具 {name}。",
            "tool_called": name,
            "tool_status": "INTERCEPTED",
            "tool_trace": trace_logs,
        }, None
    try:
        args = json.loads(fn.get("arguments") or "{}")
    except (json.JSONDecodeError, TypeError, ValueError):
        return {
            "reply": "【参数解析拦截】外部模型返回了非法的工具调用参数 JSON，系统已拒绝回退为空条件全量查询。",
            "tool_called": name or "MALFORMED_TOOL_ARGS",
            "tool_status": "INTERCEPTED",
            "tool_trace": trace_logs,
        }, None
    if not isinstance(args, dict):
        return {
            "reply": "【参数解析拦截】外部模型返回的工具参数格式必须为 JSON 对象，系统已拒绝执行。",
            "tool_called": name or "MALFORMED_TOOL_ARGS",
            "tool_status": "INTERCEPTED",
            "tool_trace": trace_logs,
        }, None
    return None, (name, args)


def _extract_llm_tool_call_or_text(
    resp_json: Dict[str, Any],
    msg: str,
    user_role: str,
    trace_logs: List[Dict[str, Any]],
) -> Tuple[Optional[Dict[str, Any]], Optional[Tuple[str, Dict[str, Any]]]]:
    choices = resp_json.get("choices", [])
    if not choices:
        return None, None
    message = choices[0].get("message", {})

    if not message.get("tool_calls"):
        reply = message.get("content") or ""
        if _is_out_of_domain_query(msg):
            return {
                "reply": STANDARD_OUT_OF_DOMAIN_REPLY,
                "tool_called": "REJECTED_AS_OUT_OF_DOMAIN",
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, None
        sanitized = sanitize_agent_output(reply)
        guarded_reply, blocked = _post_guard_non_diagnostic(sanitized)
        if blocked:
            return {
                "reply": guarded_reply,
                "tool_called": "BLOCKED_BY_SAFETY_POST_GUARD",
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, None
        return {
            "reply": guarded_reply or "请明确您要检索的病历、授权、审计或摘要内容。",
            "tool_called": None,
            "tool_status": "SKIPPED",
            "tool_trace": trace_logs,
        }, None

    return _parse_and_validate_single_call(message["tool_calls"][0], user_role, trace_logs)


def _extract_llm_tool_calls_or_text(
    resp_json: Dict[str, Any],
    msg: str,
    user_role: str,
    trace_logs: List[Dict[str, Any]],
) -> Tuple[Optional[Dict[str, Any]], Optional[List[Tuple[str, str, Dict[str, Any]]]]]:
    """解析 Round 1 响应中的全部 tool_calls（最多 5 个），逐一校验 RBAC 白名单与 JSON 参数对象。"""
    choices = resp_json.get("choices", [])
    if not choices:
        return None, None
    message = choices[0].get("message", {})
    raw_calls = message.get("tool_calls") or []
    if not raw_calls:
        early, _ = _extract_llm_tool_call_or_text(resp_json, msg, user_role, trace_logs)
        return early, None

    specs: List[Tuple[str, str, Dict[str, Any]]] = []
    for idx, call in enumerate(raw_calls[:5]):
        early, parsed = _parse_and_validate_single_call(call, user_role, trace_logs)
        if early is not None or parsed is None:
            return early, None
        name, args = parsed
        call_id = (call.get("id") if isinstance(call, dict) else "") or f"call_controlled_tool_{idx + 1}"
        specs.append((str(call_id), name, args))
    return None, specs


def _finalize_executed_tools_fallback(
    executed: List[Tuple[str, str, Any, str]],
    joined_tool_names: str,
    trace_logs: List[Dict[str, Any]],
) -> Dict[str, Any]:
    if len(executed) == 1:
        return _format_readable_tool_fallback(executed[0][1], executed[0][2], trace_logs)
    parts: List[str] = []
    any_blocked = False
    for _, t_name, t_res, _ in executed:
        fb = _format_readable_tool_fallback(t_name, t_res, trace_logs)
        if fb.get("tool_status") == "AUTH_REJECTED":
            return fb
        if fb.get("tool_status") == "INTERCEPTED":
            any_blocked = True
        parts.append(str(fb.get("reply", "")))
    return {
        "reply": "\n\n---\n\n".join(p for p in parts if p),
        "tool_called": "BLOCKED_BY_SAFETY_POST_GUARD" if any_blocked else joined_tool_names,
        "tool_status": "INTERCEPTED" if any_blocked else "EXECUTED",
        "tool_trace": trace_logs,
    }
