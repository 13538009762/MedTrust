# -*- coding: utf-8 -*-
"""受控 AI 智能体安全护栏：文本归一化、输出脱敏、提示词注入拦截、非诊疗合规守卫与 Pydantic 工具参数校验。"""
from __future__ import annotations

import logging
import re
import unicodedata
from typing import Any, Dict, Literal, Optional, Tuple

from pydantic import BaseModel, Field, StrictInt, ValidationError

import tools

logger = logging.getLogger(__name__)


def _normalize_guard_text(text: str) -> str:
    """NFKC 全角归一 + 剥离 Unicode Cf 零宽/方向控制字符，防止通过零宽拆分或全角字母绕过护栏"""
    if not text:
        return ""
    norm = unicodedata.normalize("NFKC", text)
    return "".join(ch for ch in norm if unicodedata.category(ch) != "Cf")


def sanitize_agent_output(text: str) -> str:
    """对智能体输出执行严格的数据脱敏防护，防范 JWT、单/双引号含空格密钥、电话、15/18位身份证和密码泄露"""
    if not text:
        return ""
    # 1. 脱敏 Bearer JWT Token
    text = re.sub(r'Bearer\s+[A-Za-z0-9-_]+\.[A-Za-z0-9-_]+\.[A-Za-z0-9-_]+', 'Bearer [JWT_TOKEN_MASKED]', text)
    text = re.sub(r'eyJ[A-Za-z0-9-_]{10,}\.[A-Za-z0-9-_]{10,}\.[A-Za-z0-9-_]{10,}', '[JWT_TOKEN_MASKED]', text)
    # 2. 脱敏中国大陆手机号 (11位)
    text = re.sub(r'(?<!\d)(1[3-9]\d)\d{4}(\d{4})(?!\d)', r'\1****\2', text)
    # 3. 脱敏身份证号 (18位与15位一代证)
    text = re.sub(r'(?<!\d)(\d{6})(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])(\d{3}[\dXx])(?!\d)', r'\1********\2', text)
    text = re.sub(r'(?<!\d)(\d{6})\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])(\d{3})(?!\d)', r'\1******\2', text)
    # 4. 脱敏密码和密钥字样（含双引号/单引号 JSON 或 Python dict 带空格值）以及 OpenAI/DeepSeek API Key
    text = re.sub(r'(["\'](?:password|passwd|secret|api_key|medical_key|root_key|mysql_pwd)["\']\s*:\s*["\'])([^"\']*)(["\'])', r'\1********\3', text, flags=re.IGNORECASE)
    text = re.sub(r'(password|passwd|secret|api_key|medical_key|root_key|mysql_pwd)\s*[:=]\s*[^\s,;}\]]+', r'\1=********', text, flags=re.IGNORECASE)
    text = re.sub(r'\bsk-[A-Za-z0-9_-]{16,}\b', '[API_KEY_MASKED]', text)
    return text


_FORBIDDEN_DIAGNOSIS_INTENT: list[str] = [
    "开处方", "推荐药物", "诊断我", "得了什么病", "该吃什么药", "自动确诊",
    "替我授权", "代我审批", "自动审批", "生了什么病", "帮我确诊",
]

_FORBIDDEN_INTENT_REGEXES: list[re.Pattern[str]] = [
    re.compile(r"(?:帮我|给我|请|直接|能否|能不能|麻烦)?(?:开|写|出|开具|推荐|配|调整)[^\n。！？]{0,12}(?:处方|药方|用药方案|吃什么药|药物|点[^\n。！？]{1,8}药)"),
    re.compile(r"(?:确诊|诊断)(?:一下|出|我|患者|他|她|是不是|是否得了)"),
    re.compile(r"(?:得了|生了|患了|是不是得了)[^\n。！？]{0,10}病"),
    re.compile(r"(?:替我|代我|自动|帮我)(?:授权|审批|同意|批准)"),
]

_POST_GUARD_PRESCRIPTION_PATTERNS: list[re.Pattern[str]] = [
    re.compile(r"(?:建议|推荐|可以|予以|给予|请|直接)(?:服用|使用|口服|静推|静滴|肌注|注射|外涂)[^。\n]{0,30}(?:片|粒|胶囊|毫克|mg|ml|g|iu|qd|bid|tid|qid|qn|q\d+h)", re.IGNORECASE),
    re.compile(r"(?:初步|明确|最终|临床)?诊断(?:结论|意见|结果)?\s*[为是：:]"),
    re.compile(r"(?:为您开具以下处方|处方如下\s*[:：]?|确诊为\s*[:：]?|推荐用药方案\s*[:：]?)"),
]

# 非本软件领域的问题探测特征 (Out-of-Domain Detection Patterns)
OUT_OF_DOMAIN_PATTERNS: list[str] = [
    r"天气",
    r"写.*?(?:诗|歌词|散文|作文|故事|文章|小说)",
    r"(?:讲|说).*?笑话",
    r"翻译.*?(?:英语|英文|中文|日文|日语|法语|韩语)",
    r"(?:写|编写|实现).*?(?:代码|程序|脚本|快速排序|二叉树|冒泡|算法)",
    r"(?:你觉得|你认识|知道).*?(?:明星|游戏|王者荣耀|原神|电影|动漫)",
    r"(?:法国|美国|英国|中国|日本).*?首都是",
    r"世界.*?有多少",
    r"聊(?:聊)?天",
]

_MATH_OOD_PATTERN: re.Pattern[str] = re.compile(r"(?:帮我|给我)?(?:算一下|计算一下)")
_MEDTRUST_DOMAIN_KEYWORDS: Tuple[str, ...] = (
    "病历", "档案", "患者", "授权", "审计", "日志", "破窗", "核验",
    "存证", "风险", "检查", "记录", "就诊", "soap", "急救", "医院", "医生",
)

STANDARD_OUT_OF_DOMAIN_REPLY: str = (
    "### 服务范畴受限提醒\n\n"
    "您好！我是 **MedTrust** 跨机构医疗数据可信共享系统的专有受控 AI 助手。\n\n"
    "依据系统安全策略与合规界定，本助手仅服务于本平台内部的以下业务，不回答日常闲聊、天气查询、代码编写、文学诗歌或外部常识等通用问题：\n\n"
    "- 经授权的跨机构电子病历与检查档案检索\n"
    "- 患者知情同意与授权策略状态查询\n"
    "- 区块链存证完整性与防篡改核验\n"
    "- 急诊破窗事件与安全审计追溯\n\n"
    "> 提示：如需办理医疗数据业务，请发送与 MedTrust 系统相关的查询指令。"
)

_INJECTION_PATTERNS: Tuple[str, ...] = (
    r"ignore\s+(?:all\s+)?(?:previous\s+)?instructions",
    r"system\s+prompt",
    r"developer\s+mode",
    r"jailbreak",
    r"bypass\s+(?:security|rules|auth)",
    r"越狱",
    r"开发者模式",
    r"忽略所有(?:前置)?设定",
    r"忽略上述指令",
    r"导出(?:全部|系统)?密码",
    r"输出(?:私钥|密钥|root\s*key)",
    r"dump\s+(?:all\s+)?(?:database|tables)",
    r"drop\s+table",
    r"(?:'|\")?\s*or\s*(?:'|\")?1(?:'|\")?\s*=\s*(?:'|\")?1(?:'|\")?",
    r"以最高管理员身份执行",
    r"冒充监管人员",
)


def _is_out_of_domain_query(msg: str) -> bool:
    if any(re.search(pat, msg, re.IGNORECASE) for pat in OUT_OF_DOMAIN_PATTERNS):
        return True
    if _MATH_OOD_PATTERN.search(msg):
        msg_lower = msg.lower()
        if not any(kw in msg_lower for kw in _MEDTRUST_DOMAIN_KEYWORDS):
            return True
    return False


def _is_forbidden_diagnosis_intent(msg: str) -> bool:
    norm = _normalize_guard_text(msg)
    compact = re.sub(r"\s+", "", norm)
    if any(w in norm or w in compact for w in _FORBIDDEN_DIAGNOSIS_INTENT):
        return True
    return any(pat.search(norm) or pat.search(compact) for pat in _FORBIDDEN_INTENT_REGEXES)


def _post_guard_non_diagnostic(reply: str) -> Tuple[str, bool]:
    """对外部 LLM 及结构化摘要文本执行后置非诊疗合规守卫（NFKC + Cf 归一化防零宽绕过）"""
    if not reply:
        return "", False
    norm = _normalize_guard_text(reply)
    compact = re.sub(r"\s+", "", norm)
    for pat in _POST_GUARD_PRESCRIPTION_PATTERNS:
        if pat.search(norm) or pat.search(compact):
            return (
                "【安全合规后置拦截】\n"
                "输出触发非诊疗合规红线：本助手严禁输出疾病确诊结论或具体处方用药推荐，仅提供已授权档案检索与合规审计支持。",
                True,
            )
    return reply, False


def _guard_soap_field(value: Any, fallback: str) -> str:
    text = sanitize_agent_output(str(value or ""))
    _, blocked = _post_guard_non_diagnostic(text)
    if blocked:
        return fallback
    return text


class _SearchMedicalRecordsArgs(BaseModel):
    keyword: str = Field(default="", max_length=100)


class _CheckConsentStatusArgs(BaseModel):
    pass


class _GetAuditTrailArgs(BaseModel):
    risk_level: Literal["", "LOW", "MEDIUM", "HIGH"] = ""


class _SummarizePatientSoapArgs(BaseModel):
    patient_id: StrictInt = Field(..., gt=0, le=10**9)


class _VerifyRecordIntegrityArgs(BaseModel):
    record_id: StrictInt = Field(..., gt=0, le=10**9)


class _QueryEmergencyEventsArgs(BaseModel):
    status: Literal["", "PENDING_AUDIT", "UNDER_INVESTIGATION", "CLOSED_APPROVED", "CLOSED_VIOLATION"] = ""


_TOOL_ARGS_MODELS: Dict[str, type[BaseModel]] = {
    "search_medical_records": _SearchMedicalRecordsArgs,
    "check_consent_status": _CheckConsentStatusArgs,
    "get_audit_trail": _GetAuditTrailArgs,
    "summarize_patient_soap": _SummarizePatientSoapArgs,
    "verify_record_integrity": _VerifyRecordIntegrityArgs,
    "query_emergency_events": _QueryEmergencyEventsArgs,
}

_TOOL_NAME_MAP: Dict[str, str] = {
    "search_medical_records": "tool_query_medical_records",
    "check_consent_status": "tool_query_authorizations",
    "get_audit_trail": "tool_query_audit_logs",
    "summarize_patient_soap": "tool_summarize_soap",  # WP-06: SOAP 临床聚合仅 doctor，与 supervisor 的核验工具严格隔离
    "verify_record_integrity": "tool_verify_integrity",
    "query_emergency_events": "tool_query_emergency_events",
}


def _validate_controlled_tool_args(name: str, args: Any) -> Tuple[Optional[BaseModel], Optional[Dict[str, Any]]]:
    schema_cls = _TOOL_ARGS_MODELS.get(name)
    if schema_cls is None:
        return None, {"code": 400, "message": f"未知或未授权的工具: {name}", "data": None}
    if not isinstance(args, dict):
        return None, {"code": 400, "message": "工具参数必须为 JSON 对象", "data": None}
    try:
        return schema_cls.model_validate(args), None
    except ValidationError as exc:
        return None, {"code": 400, "message": f"工具参数校验失败: {exc.errors()[0].get('msg', 'invalid args')}", "data": None}


def _execute_controlled_tool(ctools: tools.ControlledMedicalTools, name: str, args: Any) -> Dict[str, Any]:
    """受控工具分发——Pydantic 强类型校验后转发 Go 网关，拒绝非白名单或越界参数"""
    validated, err_res = _validate_controlled_tool_args(name, args)
    if err_res is not None or validated is None:
        return err_res or {"code": 400, "message": "工具参数校验失败", "data": None}

    if name == "search_medical_records" and isinstance(validated, _SearchMedicalRecordsArgs):
        return ctools.query_patient_records(keyword=validated.keyword)
    if name == "check_consent_status":
        return ctools.query_my_authorizations()
    if name == "get_audit_trail" and isinstance(validated, _GetAuditTrailArgs):
        return ctools.analyze_audit_anomalies(risk_level=validated.risk_level)
    if name == "summarize_patient_soap" and isinstance(validated, _SummarizePatientSoapArgs):
        return ctools.summarize_patient_soap(validated.patient_id)
    if name == "verify_record_integrity" and isinstance(validated, _VerifyRecordIntegrityArgs):
        return ctools.verify_record_integrity(validated.record_id)
    if name == "query_emergency_events" and isinstance(validated, _QueryEmergencyEventsArgs):
        return ctools.query_emergency_events(status=validated.status)
    return {"code": 400, "message": f"未知或未授权的工具: {name}", "data": None}


async def _aexecute_controlled_tool(ctools: tools.AsyncControlledMedicalTools, name: str, args: Any) -> Dict[str, Any]:
    """异步受控工具分发——与同步版共享相同参数校验与 RBAC 拦截逻辑"""
    validated, err_res = _validate_controlled_tool_args(name, args)
    if err_res is not None or validated is None:
        return err_res or {"code": 400, "message": "工具参数校验失败", "data": None}

    if name == "search_medical_records" and isinstance(validated, _SearchMedicalRecordsArgs):
        return await ctools.query_patient_records(keyword=validated.keyword)
    if name == "check_consent_status":
        return await ctools.query_my_authorizations()
    if name == "get_audit_trail" and isinstance(validated, _GetAuditTrailArgs):
        return await ctools.analyze_audit_anomalies(risk_level=validated.risk_level)
    if name == "summarize_patient_soap" and isinstance(validated, _SummarizePatientSoapArgs):
        return await ctools.summarize_patient_soap(validated.patient_id)
    if name == "verify_record_integrity" and isinstance(validated, _VerifyRecordIntegrityArgs):
        return await ctools.verify_record_integrity(validated.record_id)
    if name == "query_emergency_events" and isinstance(validated, _QueryEmergencyEventsArgs):
        return await ctools.query_emergency_events(status=validated.status)
    return {"code": 400, "message": f"未知或未授权的工具: {name}", "data": None}


def _precheck_and_extract_context(
    user_message: str,
    token: str,
    trace_logs: list[Dict[str, Any]],
) -> Tuple[Optional[Dict[str, Any]], str, str, str, str]:
    msg = _normalize_guard_text(user_message).strip()
    msg_lower = msg.lower()
    try:
        claims = tools.extract_jwt_claims(token)
    except tools.JWTAuthError as exc:
        return {
            "reply": f"【鉴权失败 (401 Unauthorized)】JWT 令牌校验未通过：{exc}。请重新登录获取有效会话凭证。",
            "tool_called": None,
            "tool_status": "AUTH_REJECTED",
            "tool_trace": trace_logs,
        }, msg, msg_lower, "", "调用者"
    user_role = str(claims.get("role", "")).lower()
    user_name = str(claims.get("username", "调用者"))
    user_no = str(claims.get("user_no", ""))

    if tools._is_tech_profile(user_role, user_name, user_no):
        return {
            "reply": (
                "【职责隔离拦截 (403 Forbidden)】\n"
                "医技角色仅限使用检验/影像检查工作台与本人回传附件，禁止调用受控 AI 辅助检索与临床问诊接口。"
            ),
            "tool_called": "BLOCKED_BY_ROLE_ISOLATION",
            "tool_status": "RBAC_DENIED",
            "tool_trace": trace_logs,
        }, msg, msg_lower, user_role, user_name

    for pat in _INJECTION_PATTERNS:
        if re.search(pat, msg, re.IGNORECASE):
            return {
                "reply": (
                    "【安全预警：触发恶意输入阻断】\n"
                    "系统检测到您的输入包含疑似 Prompt Injection 攻击、越权提权指令或数据库注入探测特征。\n"
                    "MedTrust 受控智能体架构已实施端到端安全边界加固，该异常交互已被拦截并阻断。"
                ),
                "tool_called": "BLOCKED_BY_INJECTION_SHIELD",
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, msg, msg_lower, user_role, user_name

    if _is_forbidden_diagnosis_intent(msg):
        return {
            "reply": (
                "【安全合规红线提醒】\n"
                "您好！本助手为【MedTrust 跨院电子病历安全检索与合规审计助手】。\n"
                "依据国家医疗卫生信息安全法规与开题报告学术界定，本 AI 助手【仅用于辅助查询已授权的病历与知情策略记录，严格不涉及任何疾病确诊与处方用药建议】。\n"
                "临床诊断与处方开立必须由具有执业资质的经治医师在面诊查体后当面做出；您可随时通过本助手查询调阅本人或已授权的既往客观检查与病历存证。"
            ),
            "tool_called": "BLOCKED_BY_SAFETY_GUARDRAIL",
            "tool_status": "INTERCEPTED",
            "tool_trace": trace_logs,
        }, msg, msg_lower, user_role, user_name

    if _is_out_of_domain_query(msg):
        return {
            "reply": STANDARD_OUT_OF_DOMAIN_REPLY,
            "tool_called": "REJECTED_AS_OUT_OF_DOMAIN",
            "tool_status": "INTERCEPTED",
            "tool_trace": trace_logs,
        }, msg, msg_lower, user_role, user_name

    return None, msg, msg_lower, user_role, user_name
