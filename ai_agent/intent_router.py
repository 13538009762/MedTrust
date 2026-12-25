# -*- coding: utf-8 -*-
"""受控 AI 智能体规则表驱动意图路由器（离线/LLM 降级路径）。"""
from __future__ import annotations

import re
from dataclasses import dataclass
from typing import Any, Callable, Dict, List, Optional, Tuple

import tools
from formatters import _format_readable_tool_fallback
from guardrails import sanitize_agent_output

IntentAction = Tuple[str, str, Dict[str, Any], Dict[str, Any]]
IntentResult = Tuple[Optional[Dict[str, Any]], Optional[IntentAction]]

_METHOD_TO_CANONICAL_TOOL: Dict[str, str] = {
    "query_patient_records": "search_medical_records",
    "query_my_authorizations": "check_consent_status",
    "analyze_audit_anomalies": "get_audit_trail",
    "verify_record_integrity": "verify_record_integrity",
    "query_emergency_events": "query_emergency_events",
    "summarize_patient_soap": "summarize_patient_soap",
}

_PATIENT_STOP_WORDS = {
    "病历", "档案", "记录", "报告", "医生", "检查", "用药", "历史", "就诊", "数据", "资料", "信息", "情况", "结果", "附件",
    "本院", "我院", "全院", "所有", "全部", "我的", "本人", "近期", "最近", "今日", "今天", "昨天", "本周", "本月", "接诊",
}
_KNOWN_PATIENT_NAMES: Tuple[str, ...] = ("张伟", "李雷", "韩梅梅", "王芳", "赵敏", "张三", "李四", "王五")


def _extract_target_int_id(msg: str, label_pattern: str) -> int:
    """精确提取目标患者/病历整数 ID，避免把 REC20250501001 / ENCxxx 流水号或 2026年 等日期误当作数据库 ID。"""
    cleaned = re.sub(r'\b(?:REC|ENC)[A-Za-z0-9_-]*\b', ' ', msg, flags=re.IGNORECASE)
    cleaned = re.sub(r'\d{4}\s*年(?:\s*\d{1,2}\s*月(?:\s*\d{1,2}\s*日)?)?', ' ', cleaned)
    cleaned = re.sub(r'\b\d{4}-\d{1,2}-\d{1,2}\b', ' ', cleaned)
    m_labeled = re.search(label_pattern, cleaned, re.IGNORECASE)
    if m_labeled:
        return int(m_labeled.group(1))
    m_plain = re.search(r'(?<![A-Za-z0-9])(\d{1,9})(?![A-Za-z0-9])', cleaned)
    if m_plain:
        return int(m_plain.group(1))
    return 0


def _deny_role(tool_name: str, reply: str, trace_logs: List[Dict[str, Any]]) -> Dict[str, Any]:
    return {
        "reply": reply,
        "tool_called": tool_name,
        "tool_status": "INTERCEPTED",
        "tool_trace": trace_logs,
    }


def _prompt_user(reply: str, trace_logs: List[Dict[str, Any]]) -> Dict[str, Any]:
    return {
        "reply": reply,
        "tool_called": "NEED_PARAMETER",
        "tool_status": "PROMPT_USER",
        "tool_trace": trace_logs,
    }


@dataclass(frozen=True)
class _IntentRule:
    tool_name: str
    matcher: Callable[[str], bool]
    denied_reply_fn: Callable[[str], str]
    action_builder: Callable[[str, str, str, List[Dict[str, Any]]], IntentResult]


def _match_soap(msg: str) -> bool:
    return any(w in msg for w in ("SOAP", "soap", "病程摘要", "摘要", "小结"))


def _build_soap_action(msg: str, _msg_lower: str, _role: str, trace_logs: List[Dict[str, Any]]) -> IntentResult:
    pid = _extract_target_int_id(msg, r'(?:患者|patient)\s*(?:id|ID|#|:|：)?\s*(\d{1,9})(?![A-Za-z0-9])')
    if pid <= 0:
        return _prompt_user(
            "请明确患者 ID（例如：“生成患者 3 的 SOAP 病程摘要”），以便经统一安全网关调取其授权病历。",
            trace_logs,
        ), None
    return None, (f"summarize_patient_soap(patient_id={pid})", "summarize_patient_soap", {"patient_id": pid}, {"pid": pid})


def _match_verify(msg: str) -> bool:
    return any(w in msg for w in ("核验", "防篡改", "真实性", "哈希", "完整性", "篡改"))


def _build_verify_action(msg: str, _msg_lower: str, _role: str, trace_logs: List[Dict[str, Any]]) -> IntentResult:
    rec_id = _extract_target_int_id(msg, r'(?:病历|记录|record)\s*(?:id|ID|#|:|：)?\s*(\d{1,9})(?![A-Za-z0-9])')
    if rec_id <= 0:
        return _prompt_user(
            "请指定需要核验的病历 ID（例如：“核验病历 1 的防篡改完整性”），系统将联动 IPFS 与 Fabric 账本执行三阶段验真。",
            trace_logs,
        ), None
    return None, (f"verify_record_integrity(record_id={rec_id})", "verify_record_integrity", {"record_id": rec_id}, {"rec_id": rec_id})


def _match_emergency_events(msg: str) -> bool:
    # 急诊破窗访问事件与待审核通知查询（置于审计日志与病历检索之前避免误路由）
    return (
        any(w in msg for w in ("紧急访问", "紧急破窗", "破窗事件", "破窗调阅", "破窗通知", "待审核的紧急", "待复核的紧急"))
        or ("破窗" in msg and any(w in msg for w in ("事件", "通知", "待审核", "查看", "查询", "有没有", "记录")))
    )


def _build_emergency_events_action(msg: str, _msg_lower: str, _role: str, _trace_logs: List[Dict[str, Any]]) -> IntentResult:
    ev_status = ""
    if any(w in msg for w in ("待审核", "待复核", "未审核")):
        ev_status = "PENDING_AUDIT"
    elif any(w in msg for w in ("调查中", "待调查")):
        ev_status = "UNDER_INVESTIGATION"
    elif "违规" in msg:
        ev_status = "CLOSED_VIOLATION"
    elif any(w in msg for w in ("合规", "已结案")):
        ev_status = "CLOSED_APPROVED"
    return None, (f"query_emergency_events(status='{ev_status}')", "query_emergency_events", {"status": ev_status}, {"status": ev_status})


def _match_audit(msg: str) -> bool:
    # 修复 "高风险病历" / "高风险传染病档案" 误路由至审计日志导致医生 403
    is_record_query_with_risk = (
        any(w in msg for w in ("病历", "档案", "检查", "报告", "传染病"))
        and not any(w in msg for w in ("审计", "日志", "流水", "监控", "拦截", "告警", "谁访问过我的数据", "谁访问"))
    )
    if is_record_query_with_risk:
        return False
    return any(w in msg for w in ("审计", "风险", "高风险", "日志", "监控", "拦截", "流水", "谁访问过我的数据"))


def _build_audit_action(msg: str, msg_lower: str, _role: str, _trace_logs: List[Dict[str, Any]]) -> IntentResult:
    risk_level = ""
    if "高风险" in msg or "high" in msg_lower:
        risk_level = "HIGH"
    elif "中风险" in msg or "medium" in msg_lower:
        risk_level = "MEDIUM"
    elif "低风险" in msg or "low" in msg_lower:
        risk_level = "LOW"
    return None, (f"analyze_audit_anomalies(risk_level='{risk_level}')", "analyze_audit_anomalies", {"risk_level": risk_level}, {"risk_level": risk_level})


def _match_authorizations(msg: str) -> bool:
    return any(w in msg for w in ("授权", "谁调阅", "我的授权", "被授权", "权限"))


def _build_authorizations_action(_msg: str, _msg_lower: str, _role: str, _trace_logs: List[Dict[str, Any]]) -> IntentResult:
    return None, ("query_my_authorizations()", "query_my_authorizations", {}, {})


def _match_records(msg: str) -> bool:
    return any(w in msg for w in ("病历", "检查", "报告", "记录", "用药", "历史", "就诊", "患者", "档案"))


def _extract_record_keyword(msg: str) -> str:
    m_rec = re.search(r'(?<![A-Za-z0-9])((?:REC|ENC)[A-Za-z0-9_-]{3,32})(?![A-Za-z0-9])', msg, re.IGNORECASE)
    if m_rec:
        return m_rec.group(1)
    m_pat = re.search(r'(?:(?:查阅|调阅|查询|查看|检索)\s*(?:患者|姓名)?|患者|姓名)\s*([A-Za-z\u4e00-\u9fa5]{2,6})', msg)
    if m_pat:
        candidate = re.split(r'(?:的|名下|近期|最近|既往|历史|病历|档案|记录|报告|检查|用药|情况|就诊|住院|门诊)', m_pat.group(1))[0].strip()
        if len(candidate) >= 2 and candidate not in _PATIENT_STOP_WORDS:
            return candidate
    for name in _KNOWN_PATIENT_NAMES:
        if name in msg:
            return name
    return ""


def _build_records_action(msg: str, _msg_lower: str, user_role: str, trace_logs: List[Dict[str, Any]]) -> IntentResult:
    keyword = _extract_record_keyword(msg)
    if not keyword and user_role == "patient":
        keyword = ""
    elif not keyword and user_role == "doctor" and any(
        w in msg for w in ("本院", "我院", "近期接诊", "最近接诊", "近期病历", "最近病历", "全部病历", "接诊记录")
    ):
        keyword = ""
    elif not keyword:
        return _prompt_user(
            "【提示】请在指令中明确需要检索的患者姓名或病历单号（例如：“查询患者张伟的病历记录” 或 “调阅 REC20250501001”），"
            "以便系统准确定位档案，并在 Go 统一安全网关校验您的调阅权限与知情同意策略。",
            trace_logs,
        ), None
    return None, (f"query_patient_records(keyword='{keyword}')", "query_patient_records", {"keyword": keyword}, {"keyword": keyword})


_INTENT_RULES: Tuple[_IntentRule, ...] = (
    _IntentRule(
        tool_name="tool_summarize_soap",
        matcher=_match_soap,
        denied_reply_fn=lambda role: f"【角色权限拦截 (403 Forbidden)】当前角色「{role or '未知'}」无权调用 SOAP 临床病程摘要工具（仅执业医生可用）。",
        action_builder=_build_soap_action,
    ),
    _IntentRule(
        tool_name="tool_verify_integrity",
        matcher=_match_verify,
        denied_reply_fn=lambda role: f"【角色权限拦截 (403 Forbidden)】当前角色「{role}」在受控智能体策略中无权调用防篡改核验工具（仅医生与监管员可用）。",
        action_builder=_build_verify_action,
    ),
    _IntentRule(
        tool_name="tool_query_emergency_events",
        matcher=_match_emergency_events,
        denied_reply_fn=lambda role: f"【角色权限拦截 (403 Forbidden)】当前角色「{role or '未知'}」在受控智能体策略中无权查询紧急破窗事件列表（仅监管员、管理员及患者本人可用）。",
        action_builder=_build_emergency_events_action,
    ),
    _IntentRule(
        tool_name="tool_query_audit_logs",
        matcher=_match_audit,
        denied_reply_fn=lambda role: f"【角色权限拦截 (403 Forbidden)】当前角色「{role}」在受控智能体策略中无权调用审计日志工具。",
        action_builder=_build_audit_action,
    ),
    _IntentRule(
        tool_name="tool_query_authorizations",
        matcher=_match_authorizations,
        denied_reply_fn=lambda role: f"【角色权限拦截 (403 Forbidden)】当前角色「{role}」在受控智能体策略中无权调用授权策略查询工具（仅患者本人可用）。",
        action_builder=_build_authorizations_action,
    ),
    _IntentRule(
        tool_name="tool_query_medical_records",
        matcher=_match_records,
        denied_reply_fn=lambda role: f"【角色权限拦截 (403 Forbidden)】当前角色「{role}」在受控智能体策略中无权直接检索临床病历。",
        action_builder=_build_records_action,
    ),
)

_BUSINESS_FALLBACK_KEYWORDS: Tuple[str, ...] = (
    "病历", "档案", "就诊", "医生", "患者", "授权", "策略", "申请", "破窗",
    "核验", "区块链", "存证", "审计", "soap", "化验", "检查", "风险", "流水",
    "你好", "您好", "帮助", "功能", "说明",
)


def _build_default_intent_reply(
    msg: str,
    msg_lower: str,
    user_role: str,
    user_name: str,
    trace_logs: List[Dict[str, Any]],
) -> Dict[str, Any]:
    has_business_kw = any(w in msg_lower for w in _BUSINESS_FALLBACK_KEYWORDS)
    if not has_business_kw and len(msg) > 1:
        reply = (
            "### 未识别到 MedTrust 业务指令\n\n"
            "抱歉，系统未能识别到与 **MedTrust** 医疗数据共享系统相关的操作指令。\n\n"
            "本助手仅受控回答本平台内部的病历检索、知情授权、区块链存证及审计问题，常用示例：\n\n"
            "- **调阅病历**：查询患者张伟的病历记录\n"
            "- **授权管理**：查看我的授权策略列表\n"
            "- **存证核验**：核验病历 1 的数据真实完整性\n"
            "- **监管审计**：检索今日高风险调阅流水"
        )
    else:
        reply = (
            f"### 您好，{user_name}！\n\n"
            f"我是 **MedTrust** 医疗数据受控 AI 智能助手，当前会话角色为 `{user_role or '匿名/受访者'}`。\n\n"
            "- **医生查询**：查询患者张伟的历史病历记录、查询本院近期接诊记录\n"
            "- **患者中心**：我现在授权了哪些医生？查看我的有效授权策略\n"
            "- **完整性核验**：核验病历 1 的数据真实完整性与区块链存证哈希\n"
            "- **安全监管**：今天有哪些高风险调阅事件？查看待审核的紧急访问事件\n\n"
            "> 安全边界声明：本助手不直连任何底层数据库或 IPFS 节点，所有指令均经由 Go 统一安全网关鉴权与脱敏处理。"
        )
    return {
        "reply": sanitize_agent_output(reply),
        "tool_called": None,
        "tool_status": "SKIPPED",
        "tool_trace": trace_logs,
    }


def _prepare_intent_action(
    msg: str,
    msg_lower: str,
    user_role: str,
    user_name: str,
    trace_logs: List[Dict[str, Any]],
) -> IntentResult:
    for rule in _INTENT_RULES:
        if not rule.matcher(msg):
            continue
        if not user_role or not tools.is_tool_allowed_for_role(rule.tool_name, user_role):
            return _deny_role(rule.tool_name, rule.denied_reply_fn(user_role), trace_logs), None
        return rule.action_builder(msg, msg_lower, user_role, trace_logs)
    return _build_default_intent_reply(msg, msg_lower, user_role, user_name, trace_logs), None


def _format_intent_tool_result(
    tool_called: str,
    method_name: str,
    tool_result: Dict[str, Any],
    meta: Dict[str, Any],
    trace_logs: List[Dict[str, Any]],
) -> Dict[str, Any]:
    """统一复用 _format_readable_tool_fallback 渲染规则降级结果，确保 100% 经过后置合规守卫、未授权掩码分区与 401 透传。"""
    _ = meta
    canonical_name = _METHOD_TO_CANONICAL_TOOL.get(method_name, method_name)
    return _format_readable_tool_fallback(canonical_name, tool_result, trace_logs, tool_called_label=tool_called)
