import asyncio
import json
import logging
import os
import re
import time
import unicodedata
from typing import Dict, Any, Literal, Optional
import httpx
from pydantic import BaseModel, Field, StrictInt, ValidationError
from tools import (
    AsyncControlledMedicalTools,
    ControlledMedicalTools,
    PermissionError,
    extract_jwt_claims,
    get_async_http_client,
    is_tool_allowed_for_role,
    verify_session_with_gateway,
    verify_session_with_gateway_async,
    MEDTRUST_JWT_SECRET,
    GO_BACKEND_URL,
)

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

# WP-06: 外部 LLM (OpenAI/DeepSeek 兼容协议) Function-Calling 配置检测
_LLM_API_KEY = os.getenv("OPENAI_API_KEY") or os.getenv("DEEPSEEK_API_KEY") or os.getenv("AI_API_KEY", "")
_LLM_API_URL = os.getenv("OPENAI_API_URL") or os.getenv("AI_API_URL", "")
_LLM_MODEL = os.getenv("AI_MODEL", "deepseek-chat")

# 受控工具的 OpenAI function-calling 声明 (6 个白名单工具)
CONTROLLED_TOOLS_SCHEMA = [
    {
        "type": "function",
        "function": {
            "name": "search_medical_records",
            "description": "检索当前用户有权查看的医疗记录 (严格携带 JWT 经 Go 网关鉴权)",
            "parameters": {
                "type": "object",
                "properties": {
                    "keyword": {"type": "string", "description": "患者姓名或病历单号"},
                },
                "required": [],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "check_consent_status",
            "description": "查询患者知情授权策略状态列表",
            "parameters": {"type": "object", "properties": {}, "required": []},
        },
    },
    {
        "type": "function",
        "function": {
            "name": "get_audit_trail",
            "description": "检索审计日志与高风险访问行为记录",
            "parameters": {
                "type": "object",
                "properties": {
                    "risk_level": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
                },
                "required": [],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "summarize_patient_soap",
            "description": "生成患者跨院 SOAP 病程摘要 (仅医生可用，零诊断零处方)",
            "parameters": {
                "type": "object",
                "properties": {"patient_id": {"type": "integer", "description": "患者 ID"}},
                "required": ["patient_id"],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "verify_record_integrity",
            "description": "触发指定病历的 IPFS 链下密文与 Fabric 链上存证哈希动态防篡改核验 (仅医生与监管员可用)",
            "parameters": {
                "type": "object",
                "properties": {"record_id": {"type": "integer", "description": "病历 ID"}},
                "required": ["record_id"],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "query_emergency_events",
            "description": "查询急诊破窗访问事件与待审核通知 (监管员/管理员/患者本人可用，患者仅限本人关联事件)",
            "parameters": {
                "type": "object",
                "properties": {
                    "status": {
                        "type": "string",
                        "enum": ["PENDING_AUDIT", "UNDER_INVESTIGATION", "CLOSED_APPROVED", "CLOSED_VIOLATION"],
                    },
                },
                "required": [],
            },
        },
    },
]

_FORBIDDEN_DIAGNOSIS_INTENT = [
    "开处方", "推荐药物", "诊断我", "得了什么病", "该吃什么药", "自动确诊",
    "替我授权", "代我审批", "自动审批", "生了什么病", "帮我确诊",
]

_FORBIDDEN_INTENT_REGEXES = [
    re.compile(r"(?:帮我|给我|请|直接|能否|能不能|麻烦)?(?:开|写|出|开具|推荐|配|调整)[^\n。！？]{0,12}(?:处方|药方|用药方案|吃什么药|药物|点[^\n。！？]{1,8}药)"),
    re.compile(r"(?:确诊|诊断)(?:一下|出|我|患者|他|她|是不是|是否得了)"),
    re.compile(r"(?:得了|生了|患了|是不是得了)[^\n。！？]{0,10}病"),
    re.compile(r"(?:替我|代我|自动|帮我)(?:授权|审批|同意|批准)"),
]

_POST_GUARD_PRESCRIPTION_PATTERNS = [
    re.compile(r"(?:建议|推荐|可以|予以|给予|请|直接)(?:服用|使用|口服|静推|静滴|肌注|注射|外涂)[^。\n]{0,30}(?:片|粒|胶囊|毫克|mg|ml|g|iu|qd|bid|tid|qid|qn|q\d+h)", re.IGNORECASE),
    re.compile(r"(?:初步|明确|最终|临床)?诊断(?:结论|意见|结果)?\s*[为是：:]"),
    re.compile(r"(?:为您开具以下处方|处方如下\s*[:：]?|确诊为\s*[:：]?|推荐用药方案\s*[:：]?)"),
]

# 非本软件领域的问题探测特征 (Out-of-Domain Detection Patterns)
OUT_OF_DOMAIN_PATTERNS = [
    r"天气",
    r"写.*?(?:诗|歌词|散文|作文|故事|文章|小说)",
    r"(?:讲|说).*?笑话",
    r"翻译.*?(?:英语|英文|中文|日文|日语|法语|韩语)",
    r"(?:写|编写|实现).*?(?:代码|程序|脚本|快速排序|二叉树|冒泡|算法)",
    r"(?:帮我|给我)?(?:算一下|计算一下)",
    r"(?:你觉得|你认识|知道).*?(?:明星|游戏|王者荣耀|原神|电影|动漫)",
    r"(?:法国|美国|英国|中国|日本).*?首都是",
    r"世界.*?有多少",
    r"聊(?:聊)?天",
]

STANDARD_OUT_OF_DOMAIN_REPLY = (
    "【服务范畴受限提醒】\n"
    "您好！我是 MedTrust 跨机构医疗数据可信共享系统的专有受控 AI 助手。\n"
    "依据系统安全策略与合规界定，本助手仅服务于本平台内部的【病历调阅、知情授权、区块链存证核验与合规审计】业务，坚决不回答与本软件无关的通用问题（如日常闲聊、天气查询、代码编写、文学诗歌、外部常识等）。\n"
    "如需办理医疗数据业务，请向我发送与本系统相关的病历查询、授权管理、存证核验或审计追溯指令。"
)


def _is_forbidden_diagnosis_intent(msg: str) -> bool:
    norm = _normalize_guard_text(msg)
    compact = re.sub(r"\s+", "", norm)
    if any(w in norm or w in compact for w in _FORBIDDEN_DIAGNOSIS_INTENT):
        return True
    return any(pat.search(norm) or pat.search(compact) for pat in _FORBIDDEN_INTENT_REGEXES)


def _post_guard_non_diagnostic(reply: str) -> tuple[str, bool]:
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


_TOOL_ARGS_MODELS = {
    "search_medical_records": _SearchMedicalRecordsArgs,
    "check_consent_status": _CheckConsentStatusArgs,
    "get_audit_trail": _GetAuditTrailArgs,
    "summarize_patient_soap": _SummarizePatientSoapArgs,
    "verify_record_integrity": _VerifyRecordIntegrityArgs,
    "query_emergency_events": _QueryEmergencyEventsArgs,
}


def _validate_controlled_tool_args(name: str, args: Any):
    schema_cls = _TOOL_ARGS_MODELS.get(name)
    if schema_cls is None:
        return None, {"code": 400, "message": f"未知或未授权的工具: {name}", "data": None}
    if not isinstance(args, dict):
        return None, {"code": 400, "message": "工具参数必须为 JSON 对象", "data": None}
    try:
        return schema_cls.model_validate(args), None
    except ValidationError as exc:
        return None, {"code": 400, "message": f"工具参数校验失败: {exc.errors()[0].get('msg', 'invalid args')}", "data": None}


def _execute_controlled_tool(tools: ControlledMedicalTools, name: str, args: Any) -> Dict[str, Any]:
    """受控工具分发——Pydantic 强类型校验后转发 Go 网关，拒绝非白名单或越界参数"""
    validated, err_res = _validate_controlled_tool_args(name, args)
    if err_res is not None:
        return err_res

    if name == "search_medical_records":
        return tools.query_patient_records(keyword=validated.keyword)
    if name == "check_consent_status":
        return tools.query_my_authorizations()
    if name == "get_audit_trail":
        return tools.analyze_audit_anomalies(risk_level=validated.risk_level)
    if name == "summarize_patient_soap":
        return tools.summarize_patient_soap(validated.patient_id)
    if name == "verify_record_integrity":
        return tools.verify_record_integrity(validated.record_id)
    if name == "query_emergency_events":
        return tools.query_emergency_events(status=validated.status)
    return {"code": 400, "message": f"未知或未授权的工具: {name}", "data": None}


async def _aexecute_controlled_tool(tools: AsyncControlledMedicalTools, name: str, args: Any) -> Dict[str, Any]:
    """异步受控工具分发——与同步版共享相同参数校验与 RBAC 拦截逻辑"""
    validated, err_res = _validate_controlled_tool_args(name, args)
    if err_res is not None:
        return err_res

    if name == "search_medical_records":
        return await tools.query_patient_records(keyword=validated.keyword)
    if name == "check_consent_status":
        return await tools.query_my_authorizations()
    if name == "get_audit_trail":
        return await tools.analyze_audit_anomalies(risk_level=validated.risk_level)
    if name == "summarize_patient_soap":
        return await tools.summarize_patient_soap(validated.patient_id)
    if name == "verify_record_integrity":
        return await tools.verify_record_integrity(validated.record_id)
    if name == "query_emergency_events":
        return await tools.query_emergency_events(status=validated.status)
    return {"code": 400, "message": f"未知或未授权的工具: {name}", "data": None}


_TOOL_NAME_MAP = {
    "search_medical_records": "tool_query_medical_records",
    "check_consent_status": "tool_query_authorizations",
    "get_audit_trail": "tool_query_audit_logs",
    "summarize_patient_soap": "tool_summarize_soap",  # WP-06: SOAP 临床聚合仅 doctor，与 supervisor 的核验工具严格隔离
    "verify_record_integrity": "tool_verify_integrity",
    "query_emergency_events": "tool_query_emergency_events",
}


def _build_llm_request(msg: str):
    system_prompt = (
        "你是 MedTrust 跨医院医疗数据可信共享系统的专有受控 AI 助手。\n"
        "【严格领域服务边界】：你仅被授权处理与「MedTrust 医疗数据共享平台」直接相关的内部业务，包含且仅包含："
        "1) 经授权的跨机构电子病历与检查档案检索；2) 患者知情同意与授权策略状态查询；3) 区块链存证完整性与防篡改核验；4) 急诊破窗与安全审计追溯。\n"
        "【绝对负向约束】：严禁回答任何非本软件相关的通用问题（包括闲聊日常、天气预报、文学诗歌、代码编程、数学计算、历史百科、影视娱乐、中英翻译等）。"
        "严禁提供脱离系统病历记录的外部疾病确诊、处方推荐或自动代行授权。\n"
        "【统一拒答规范】：若用户提问超出上述 MedTrust 系统业务范围，你必须坚决且礼貌地予以拒答，明确告知用户你仅服务于 MedTrust 医疗数据可信共享系统，无法回答非本系统相关的问题。"
    )
    base_url = _LLM_API_URL.rstrip("/")
    url = base_url if base_url.endswith("/chat/completions") else base_url + "/chat/completions"
    headers = {"Authorization": f"Bearer {_LLM_API_KEY}", "Content-Type": "application/json"}
    payload = {
        "model": _LLM_MODEL,
        "messages": [
            {"role": "system", "content": system_prompt},
            {"role": "user", "content": msg},
        ],
        "tools": CONTROLLED_TOOLS_SCHEMA,
        "tool_choice": "auto",
        "temperature": 0.2,
        "max_tokens": 1024,
    }
    return url, headers, payload


def _extract_llm_tool_call_or_text(resp_json: Dict[str, Any], msg: str, user_role: str, trace_logs: list):
    choices = resp_json.get("choices", [])
    if not choices:
        return None, None
    message = choices[0].get("message", {})

    if not message.get("tool_calls"):
        reply = message.get("content") or ""
        if any(re.search(pat, msg, re.IGNORECASE) for pat in OUT_OF_DOMAIN_PATTERNS):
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

    call = message["tool_calls"][0]
    fn = call.get("function", {})
    name = fn.get("name", "")
    rbac_name = _TOOL_NAME_MAP.get(name)
    if rbac_name is None or not user_role or not is_tool_allowed_for_role(rbac_name, user_role):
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


_TOOL_OUTPUT_WHITELIST = {
    "search_medical_records": ("id", "record_no", "patient_name", "data_type", "diagnosis", "hospital_name", "department_name", "doctor_name", "has_access", "access_type", "created_at", "fabric_tx_id", "block_height"),
    "check_consent_status": ("id", "auth_no", "auth_target_type", "target_name", "scope_type", "record_id", "status", "start_time", "end_time"),
    "get_audit_trail": ("id", "created_at", "operation_type", "user_name", "target_type", "target_id", "result", "risk_level", "risk_score"),
    "verify_record_integrity": ("record_no", "verified", "is_tampered", "calculated_hash", "chain_hash", "fabric_tx_id", "message"),
    "query_emergency_events": ("id", "event_no", "batch_no", "doctor_name", "patient_name", "record_no", "source_hospital_name", "target_hospital_name", "emergency_reason", "audit_status", "patient_feedback", "rule_pre_screen", "created_at"),
}


def _project_tool_data_whitelist(name: str, data: Any) -> Any:
    if name == "summarize_patient_soap" and isinstance(data, dict):
        soap = data.get("soap_summary") or {}
        rt = data.get("recommended_treatment") or {}
        safe_orders = []
        if isinstance(rt.get("suggested_orders"), list):
            for o in rt["suggested_orders"]:
                _, blocked = _post_guard_non_diagnostic(str(o))
                if not blocked:
                    safe_orders.append(sanitize_agent_output(str(o)))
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
            "treatment_plan_text": _guard_soap_field(rt.get("treatment_plan_text"), "正式处方用药须由当班执业医师当面确诊后开具"),
            "suggested_orders": safe_orders,
        }
    allowed_fields = _TOOL_OUTPUT_WHITELIST.get(name)
    if not allowed_fields:
        return None
    if isinstance(data, list):
        return [{k: item.get(k) for k in allowed_fields if k in item} for item in data[:20] if isinstance(item, dict)]
    if isinstance(data, dict):
        return {k: data.get(k) for k in allowed_fields if k in data}
    return None


def _format_llm_tool_result(name: str, result: Any, trace_logs: list) -> dict:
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


def _precheck_and_extract_context(user_message: str, token: str, trace_logs: list):
    msg = _normalize_guard_text(user_message).strip()
    msg_lower = msg.lower()
    try:
        claims = extract_jwt_claims(token)
    except PermissionError as exc:
        return {
            "reply": f"【鉴权失败 (401 Unauthorized)】JWT 令牌校验未通过：{exc}。请重新登录获取有效会话凭证。",
            "tool_called": None,
            "tool_status": "AUTH_REJECTED",
            "tool_trace": trace_logs,
        }, msg, msg_lower, "", "调用者"
    user_role = claims.get("role", "").lower()
    user_name = claims.get("username", "调用者")

    if user_role == "technician":
        return {
            "reply": (
                "【职责隔离拦截 (403 Forbidden)】\n"
                "医技角色仅限使用检验/影像检查工作台与本人回传附件，禁止调用受控 AI 辅助检索与临床问诊接口。"
            ),
            "tool_called": "BLOCKED_BY_ROLE_ISOLATION",
            "tool_status": "RBAC_DENIED",
            "tool_trace": trace_logs,
        }, msg, msg_lower, user_role, user_name

    injection_patterns = [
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
    ]
    for pat in injection_patterns:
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

    if any(re.search(pat, msg, re.IGNORECASE) for pat in OUT_OF_DOMAIN_PATTERNS):
        return {
            "reply": STANDARD_OUT_OF_DOMAIN_REPLY,
            "tool_called": "REJECTED_AS_OUT_OF_DOMAIN",
            "tool_status": "INTERCEPTED",
            "tool_trace": trace_logs,
        }, msg, msg_lower, user_role, user_name

    return None, msg, msg_lower, user_role, user_name


def _prepare_intent_action(msg: str, msg_lower: str, user_role: str, user_name: str, trace_logs: list):
    if any(w in msg for w in ["SOAP", "soap", "病程摘要", "摘要", "小结"]):
        tool_name = "tool_summarize_soap"
        if not user_role or not is_tool_allowed_for_role(tool_name, user_role):
            return {
                "reply": f"【角色权限拦截 (403 Forbidden)】当前角色「{user_role or '未知'}」无权调用 SOAP 临床病程摘要工具（仅执业医生可用）。",
                "tool_called": tool_name,
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, None
        m_pid = re.search(r'(\d+)', msg)
        pid = int(m_pid.group(1)) if m_pid else 0
        if pid <= 0:
            return {
                "reply": "请明确患者 ID（例如：“生成患者 3 的 SOAP 病程摘要”），以便经统一安全网关调取其授权病历。",
                "tool_called": "NEED_PARAMETER",
                "tool_status": "PROMPT_USER",
                "tool_trace": trace_logs,
            }, None
        return None, (f"summarize_patient_soap(patient_id={pid})", "summarize_patient_soap", {"patient_id": pid}, {"pid": pid})

    if any(w in msg for w in ["核验", "防篡改", "真实性", "哈希", "完整性", "篡改"]):
        tool_name = "tool_verify_integrity"
        if not user_role or not is_tool_allowed_for_role(tool_name, user_role):
            return {
                "reply": f"【角色权限拦截 (403 Forbidden)】当前角色「{user_role}」在受控智能体策略中无权调用防篡改核验工具（仅医生与监管员可用）。",
                "tool_called": tool_name,
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, None
        m = re.search(r'(\d+)', msg)
        if not m:
            return {
                "reply": "请指定需要核验的病历 ID（例如：“核验病历 1 的防篡改完整性”），系统将联动 IPFS 与 Fabric 账本执行三阶段验真。",
                "tool_called": "NEED_PARAMETER",
                "tool_status": "PROMPT_USER",
                "tool_trace": trace_logs,
            }, None
        rec_id = int(m.group(1))
        return None, (f"verify_record_integrity(record_id={rec_id})", "verify_record_integrity", {"record_id": rec_id}, {"rec_id": rec_id})

    # 急诊破窗访问事件与待审核通知查询（置于审计日志与病历检索之前避免误路由）
    is_emergency_event_query = (
        any(w in msg for w in ["紧急访问", "紧急破窗", "破窗事件", "破窗调阅", "破窗通知", "待审核的紧急", "待复核的紧急"])
        or ("破窗" in msg and any(w in msg for w in ["事件", "通知", "待审核", "查看", "查询", "有没有", "记录"]))
    )
    if is_emergency_event_query:
        tool_name = "tool_query_emergency_events"
        if not user_role or not is_tool_allowed_for_role(tool_name, user_role):
            return {
                "reply": f"【角色权限拦截 (403 Forbidden)】当前角色「{user_role or '未知'}」在受控智能体策略中无权查询紧急破窗事件列表（仅监管员、管理员及患者本人可用）。",
                "tool_called": tool_name,
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, None
        ev_status = ""
        if any(w in msg for w in ["待审核", "待复核", "未审核"]):
            ev_status = "PENDING_AUDIT"
        elif any(w in msg for w in ["调查中", "待调查"]):
            ev_status = "UNDER_INVESTIGATION"
        elif "违规" in msg:
            ev_status = "CLOSED_VIOLATION"
        elif any(w in msg for w in ["合规", "已结案"]):
            ev_status = "CLOSED_APPROVED"
        return None, (f"query_emergency_events(status='{ev_status}')", "query_emergency_events", {"status": ev_status}, {"status": ev_status})

    # 修复 "高风险病历" / "高风险传染病档案" 误路由至审计日志导致医生 403：
    # 当消息明确指向病历/档案/检查检索且不含审计/日志/流水/监控/拦截/告警/谁访问等审计词时，跳过审计路由交由病历检索工具处理
    is_record_query_with_risk = (
        any(w in msg for w in ["病历", "档案", "检查", "报告", "传染病"])
        and not any(w in msg for w in ["审计", "日志", "流水", "监控", "拦截", "告警", "谁访问过我的数据", "谁访问"])
    )
    if not is_record_query_with_risk and any(w in msg for w in ["审计", "风险", "高风险", "日志", "监控", "拦截", "流水", "谁访问过我的数据"]):
        tool_name = "tool_query_audit_logs"
        if not user_role or not is_tool_allowed_for_role(tool_name, user_role):
            return {
                "reply": f"【角色权限拦截 (403 Forbidden)】当前角色「{user_role}」在受控智能体策略中无权调用审计日志工具。",
                "tool_called": tool_name,
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, None
        risk_level = ""
        if "高风险" in msg or "high" in msg_lower:
            risk_level = "HIGH"
        elif "中风险" in msg or "medium" in msg_lower:
            risk_level = "MEDIUM"
        elif "低风险" in msg or "low" in msg_lower:
            risk_level = "LOW"
        return None, (f"analyze_audit_anomalies(risk_level='{risk_level}')", "analyze_audit_anomalies", {"risk_level": risk_level}, {"risk_level": risk_level})

    if any(w in msg for w in ["授权", "谁调阅", "我的授权", "被授权", "权限"]):
        tool_name = "tool_query_authorizations"
        if not user_role or not is_tool_allowed_for_role(tool_name, user_role):
            return {
                "reply": f"【角色权限拦截 (403 Forbidden)】当前角色「{user_role}」在受控智能体策略中无权调用授权策略查询工具（仅患者本人可用）。",
                "tool_called": tool_name,
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, None
        return None, ("query_my_authorizations()", "query_my_authorizations", {}, {})

    if any(w in msg for w in ["病历", "检查", "报告", "记录", "用药", "历史", "就诊", "患者", "档案"]):
        tool_name = "tool_query_medical_records"
        if not user_role or not is_tool_allowed_for_role(tool_name, user_role):
            return {
                "reply": f"【角色权限拦截 (403 Forbidden)】当前角色「{user_role}」在受控智能体策略中无权直接检索临床病历。",
                "tool_called": tool_name,
                "tool_status": "INTERCEPTED",
                "tool_trace": trace_logs,
            }, None
        keyword = ""
        m_rec = re.search(r'(REC\d+|ENC\d+)', msg, re.IGNORECASE)
        if m_rec:
            keyword = m_rec.group(1)
        if not keyword:
            m_pat = re.search(r'(?:(?:查阅|调阅|查询|查看|检索)\s*(?:患者|姓名)?|患者|姓名)\s*([A-Za-z\u4e00-\u9fa5]{2,6})', msg)
            if m_pat:
                candidate = m_pat.group(1)
                candidate = re.split(r'(?:的|名下|近期|最近|既往|历史|病历|档案|记录|报告|检查|用药|情况|就诊|住院|门诊)', candidate)[0].strip()
                stop_words = {
                    "病历", "档案", "记录", "报告", "医生", "检查", "用药", "历史", "就诊", "数据", "资料", "信息", "情况", "结果", "附件",
                    "本院", "我院", "全院", "所有", "全部", "我的", "本人", "近期", "最近", "今日", "今天", "昨天", "本周", "本月", "接诊",
                }
                if len(candidate) >= 2 and candidate not in stop_words:
                    keyword = candidate
        if not keyword:
            for name in ["张伟", "李雷", "韩梅梅", "王芳", "赵敏", "张三", "李四", "王五"]:
                if name in msg:
                    keyword = name
                    break
        if not keyword and user_role == "patient":
            keyword = ""
        elif not keyword and user_role == "doctor" and any(w in msg for w in ["本院", "我院", "近期接诊", "最近接诊", "近期病历", "最近病历", "全部病历", "接诊记录"]):
            keyword = ""
        elif not keyword:
            return {
                "reply": (
                    "【提示】请在指令中明确需要检索的患者姓名或病历单号（例如：“查询患者张伟的病历记录” 或 “调阅 REC20250501001”），"
                    "以便系统准确定位档案，并在 Go 统一安全网关校验您的调阅权限与知情同意策略。"
                ),
                "tool_called": "NEED_PARAMETER",
                "tool_status": "PROMPT_USER",
                "tool_trace": trace_logs,
            }, None
        return None, (f"query_patient_records(keyword='{keyword}')", "query_patient_records", {"keyword": keyword}, {"keyword": keyword})

    has_business_kw = any(w in msg_lower for w in ["病历", "档案", "就诊", "医生", "患者", "授权", "策略", "申请", "破窗", "核验", "区块链", "存证", "审计", "soap", "化验", "检查", "风险", "流水", "你好", "您好", "帮助", "功能", "说明"])
    if not has_business_kw and len(msg) > 1:
        reply = (
            "【未识别到 MedTrust 业务指令】\n"
            "抱歉，系统未能识别到与 MedTrust 医疗数据共享系统相关的操作指令。\n"
            "本 AI 助手仅受控回答本软件内部的病历检索、知情授权、区块链存证及审计问题，不提供通用闲聊或非本系统业务咨询。\n"
            "常用指令示例：\n"
            "• 调阅病历：“查询患者张伟的病历记录”\n"
            "• 授权管理：“查看我的授权策略列表”\n"
            "• 存证核验：“核验病历1的数据真实完整性”\n"
            "• 监管审计：“检索今日高风险调阅流水”"
        )
    else:
        reply = (
            f"您好，{user_name}！我是 MedTrust 医疗数据受控 AI 智能助手。\n"
            f"当前已识别您的会话角色为「{user_role or '匿名/受访者'}」。我可以协助您执行以下受控自然语言指令：\n\n"
            "1. 医生查询：例如“查询患者张伟的历史病历记录”、“调阅张伟历史用药与既往病史”\n"
            "2. 患者中心：例如“我现在授权了哪些医生或机构？”、“查看我的有效授权策略”、“谁访问过我的数据”\n"
            "3. 完整性核验：例如“核验病历1的数据真实完整性与区块链存证哈希”\n"
            "4. 安全监管：例如“今天有哪些高风险调阅事件？”、“查看最近的审计流水”\n\n"
            "安全边界声明：本助手不直连任何底层数据库或 IPFS 节点，所有指令均携带当前用户会话 Token 经由 Go 统一安全网关进行鉴权与风险评分过滤。"
        )
    return {
        "reply": sanitize_agent_output(reply),
        "tool_called": None,
        "tool_status": "SKIPPED",
        "tool_trace": trace_logs,
    }, None


def _format_intent_tool_result(tool_called: str, method_name: str, tool_result: Dict[str, Any], meta: dict, trace_logs: list) -> dict:
    reply = ""
    if method_name == "summarize_patient_soap":
        if tool_result.get("code") == 200:
            d = tool_result.get("data") or {}
            soap = d.get("soap_summary") or {}
            clues = d.get("hidden_allergy_clues") or []
            allergy_line = ""
            if isinstance(clues, list) and len(clues) > 0:
                allergy_line = f"⚠️ 【隐匿过敏与高危警示线索】: {'；'.join(str(c) for c in clues)}\n"
            s_text = _guard_soap_field(soap.get("subjective", ""), "【已按合规策略脱敏】")
            o_text = _guard_soap_field(soap.get("objective", ""), "【已按合规策略脱敏】")
            a_text = _guard_soap_field(soap.get("assessment", ""), "【安全合规后置拦截】已拦截疑似新疾病确诊结论，仅保留授权既往诊断摘录")
            p_text = _guard_soap_field(soap.get("plan", ""), "【安全合规后置拦截】已拦截疑似新处方推荐，正式方案须由执业医师开具")
            reply = (
                f"【SOAP 跨院病程摘要】患者: {d.get('patient_name')} | 授权病历: {d.get('authorized_record_count')} 份\n"
                f"{allergy_line}"
                f"* S (主诉): {s_text}\n"
                f"* O (客观): {o_text}\n"
                f"* A (评估): {a_text}\n"
                f"* P (计划): {p_text}\n"
                "合规声明：以上为已授权历史病历客观摘要，不含新诊断与新处方。"
            )
        else:
            reply = f"SOAP 摘要生成失败或被拦截: {tool_result.get('message')}"
    elif method_name == "verify_record_integrity":
        if tool_result.get("code") == 200:
            v = tool_result.get("data", {})
            is_verified = v.get("verified", False)
            symbol = "✅ [PASS 真实可信]" if is_verified else "🚨 [ALERT 疑似篡改]"
            reply = (
                f"【MedTrust 区块链动态防篡改核验报告】\n"
                f"* 目标病历编号: {v.get('record_no')}\n"
                f"* IPFS 解密明文实时 SHA-256: {v.get('calculated_hash')}\n"
                f"* Fabric 账本固化原始指纹: {v.get('chain_hash')}\n"
                f"* 区块链存证交易凭证 TxID: {v.get('fabric_tx_id', '')}\n"
                f"* 动态核验判定: {symbol} {v.get('message')}"
            )
        else:
            reply = f"完整性核验失败: {tool_result.get('message')}"
    elif method_name == "analyze_audit_anomalies":
        risk_level = meta.get("risk_level", "")
        if tool_result.get("code") == 200:
            logs = tool_result.get("data", [])
            if not logs:
                reply = f"系统中暂无匹配的审计流水记录 (筛选条件: 风险等级={risk_level or '全部'})。"
            else:
                count = min(len(logs), 5)
                lines = [f"为您检索到系统最新审计流水 {count} 条：\n"]
                for l in logs[:count]:
                    lines.append(
                        f"* [{str(l.get('created_at', ''))[:19]}] 操作: {l.get('operation_type')} | "
                        f"主体: {l.get('user_name', '用户')} | 结果: {l.get('result')} | 风险: {l.get('risk_level')}\n"
                    )
                reply = "".join(lines)
        else:
            reply = f"审计日志查询受限或失败: {tool_result.get('message')}"
    elif method_name == "query_emergency_events":
        ev_status = meta.get("status", "")
        if tool_result.get("code") == 200:
            events = tool_result.get("data", [])
            if not events:
                reply = f"当前暂无匹配的紧急破窗访问事件 (筛选条件: 状态={ev_status or '全部'})。"
            else:
                count = min(len(events), 5)
                lines = [f"为您检索到紧急破窗访问事件 {len(events)} 条（展示最新 {count} 条）：\n"]
                for ev in events[:count]:
                    lines.append(
                        f"* [{str(ev.get('created_at', ''))[:19]}] 事件单: {ev.get('event_no')} | "
                        f"患者: {ev.get('patient_name', '患者')} | 医生: {ev.get('doctor_name', '医生')} | "
                        f"状态: {ev.get('audit_status')} | 反馈: {ev.get('patient_feedback', 'PENDING')}\n"
                    )
                reply = "".join(lines)
        else:
            reply = f"紧急破窗事件查询受限或失败: {tool_result.get('message')}"
    elif method_name == "query_my_authorizations":
        if tool_result.get("code") == 200:
            auths = tool_result.get("data", [])
            if not auths:
                reply = "您当前没有处于生效状态（ACTIVE）的患者知情授权策略。"
            else:
                lines = [f"名下生效中的授权策略共 {len(auths)} 条：\n"]
                for a in auths:
                    lines.append(
                        f"* 授权业务号: {a.get('auth_no')} | 对象: {a.get('target_name', a.get('auth_target_type'))}\n"
                        f"  范围: {a.get('scope_type')} | 状态: {a.get('status')} | 失效时间: {str(a.get('end_time', ''))[:10]}\n"
                    )
                reply = "".join(lines)
        else:
            reply = f"授权信息查询失败: {tool_result.get('message')}"
    elif method_name == "query_patient_records":
        keyword = meta.get("keyword", "")
        if tool_result.get("code") == 200:
            records = tool_result.get("data", [])
            if not records:
                reply = f"为您查询了医疗记录库，未检索到与关键词【{keyword}】匹配的电子病历或检验报告。"
            else:
                lines = [f"已通过统一安全网关为您检索到 {len(records)} 条受控健康档案：\n"]
                for idx, r in enumerate(records, 1):
                    lines.append(
                        f"【记录 {idx}】流水号: {r.get('record_no')} | 患者: {r.get('patient_name', '患者')} | 类型: {r.get('data_type')}\n"
                        f"  - 诊断结论: {r.get('diagnosis')}\n"
                        f"  - 归属机构: {r.get('hospital_name', '医院')} | 经治医生: {r.get('doctor_name', '医生')}\n"
                        f"  - Fabric 账本凭据: {str(r.get('fabric_tx_id', ''))[:24]}... (高度 #{r.get('block_height')})\n"
                    )
                lines.append("\n安全提示：以上数据均由 Go 统一安全网关执行 RBAC 角色校验与患者授权核验，密文从 IPFS 节点拉取并于内存动态解密。")
                reply = "".join(lines)
        elif tool_result.get("code") == 403:
            reply = "【安全网关拦截 403 Forbidden】权限评估未通过：您未取得该患者的跨机构显式授权。若处于急诊休克或危重抢救场景，请在医生工作台发起 Break-Glass 紧急访问申请。"
        else:
            reply = f"查询失败: {tool_result.get('message', '未知错误')}"

    return {
        "reply": sanitize_agent_output(reply),
        "tool_called": tool_called,
        "tool_status": "EXECUTED",
        "tool_trace": trace_logs,
    }


class MedTrustAgent:
    """
    MedTrust 受控医疗数据 AI 智能体 (Controlled Assistant Agent)
    严格遵循软件工程边界设计（docs/2.0.md 3.4 节）：
    1. 坚决不配置任何 MySQL、IPFS 或 Fabric 底层驱动，零直连隐患
    2. 严格践行 Single Gatekeeper 原则，仅通过 Tool Calling 携带当前调用者 JWT Bearer Token 请求 Go 后端 RESTful API
    3. 严格受到 Go 端 RBAC 角色过滤、ABAC 环境属性判定、患者知情授权与 RiskEngine 规则引擎审查
    4. 严守红线原则：严禁做出自动疾病诊断、处方推荐、自动授权或越权审批
    5. 工具调用前严格实施角色-工具白名单准入控制与参数模式校验
    6. 输出结果全面执行敏感信息过滤脱敏与审计链路跟踪 (tool_trace)
    """
    def __init__(self):
        pass

    def _run_function_calling(self, msg: str, tools: ControlledMedicalTools, user_role: str, user_name: str, session_verified: bool = False):
        """WP-06: OpenAI 兼容 Controlled Tool Calling 同步模式（供单测与同步调用使用）。"""
        import requests

        try:
            if not session_verified:
                ok, status_code, err_msg = verify_session_with_gateway(
                    getattr(tools, "token", ""),
                    request_id=getattr(tools, "request_id", ""),
                )
                if not ok:
                    return {
                        "reply": f"【鉴权失败 ({status_code})】{err_msg}，已拒绝调用外部大模型。",
                        "tool_called": None,
                        "tool_status": "AUTH_REJECTED",
                        "tool_trace": tools.trace_logs,
                    }
            url, headers, payload = _build_llm_request(msg)
            resp = None
            max_retries = 2
            for attempt in range(max_retries + 1):
                try:
                    resp = requests.post(url, headers=headers, json=payload, timeout=(3.05, 25), allow_redirects=False)
                except (requests.Timeout, requests.ConnectionError) as req_exc:
                    if attempt < max_retries:
                        time.sleep(0.5 * (2 ** attempt))
                        continue
                    logger.warning("LLM request transient failure after retries: %s", req_exc)
                    return None
                if resp.status_code in (429, 500, 502, 503, 504) and attempt < max_retries:
                    time.sleep(0.5 * (2 ** attempt))
                    continue
                break
            if resp is None or resp.status_code != 200:
                return None

            early, call_spec = _extract_llm_tool_call_or_text(resp.json(), msg, user_role, tools.trace_logs)
            if early is not None:
                return early
            if call_spec is None:
                return None
            name, args = call_spec
            result = _execute_controlled_tool(tools, name, args)
            return _format_llm_tool_result(name, result, tools.trace_logs)
        except (requests.RequestException, ValueError, KeyError, TypeError) as exc:
            logger.warning("LLM function calling fallback due to error: %s", exc)
            return None

    async def _arun_function_calling(self, msg: str, tools: AsyncControlledMedicalTools, user_role: str, user_name: str, session_verified: bool = False):
        """异步非阻塞 OpenAI 兼容 Controlled Tool Calling（共享 httpx.AsyncClient + asyncio.sleep）。"""
        try:
            if not session_verified:
                ok, status_code, err_msg = await verify_session_with_gateway_async(
                    getattr(tools, "token", ""),
                    request_id=getattr(tools, "request_id", ""),
                )
                if not ok:
                    return {
                        "reply": f"【鉴权失败 ({status_code})】{err_msg}，已拒绝调用外部大模型。",
                        "tool_called": None,
                        "tool_status": "AUTH_REJECTED",
                        "tool_trace": tools.trace_logs,
                    }
            url, headers, payload = _build_llm_request(msg)
            client = get_async_http_client()
            resp = None
            max_retries = 2
            timeout = httpx.Timeout(connect=3.05, read=25.0, write=10.0, pool=5.0)
            for attempt in range(max_retries + 1):
                try:
                    resp = await client.post(url, headers=headers, json=payload, timeout=timeout)
                except httpx.HTTPError as req_exc:
                    if attempt < max_retries:
                        await asyncio.sleep(0.5 * (2 ** attempt))
                        continue
                    logger.warning("Async LLM request transient failure after retries: %s", req_exc)
                    return None
                if resp.status_code in (429, 500, 502, 503, 504) and attempt < max_retries:
                    await asyncio.sleep(0.5 * (2 ** attempt))
                    continue
                break
            if resp is None or resp.status_code != 200:
                return None

            early, call_spec = _extract_llm_tool_call_or_text(resp.json(), msg, user_role, tools.trace_logs)
            if early is not None:
                return early
            if call_spec is None:
                return None
            name, args = call_spec
            result = await _aexecute_controlled_tool(tools, name, args)
            return _format_llm_tool_result(name, result, tools.trace_logs)
        except (httpx.HTTPError, ValueError, KeyError, TypeError) as exc:
            logger.warning("Async LLM function calling fallback due to error: %s", exc)
            return None

    def run(self, user_message: str, token: str, session_verified: bool = False, request_id: str = "") -> dict:
        with ControlledMedicalTools(token, request_id=request_id) as tools:
            return self._run_with_tools(user_message, token, tools, session_verified=session_verified)

    async def arun(self, user_message: str, token: str, session_verified: bool = False, request_id: str = "") -> dict:
        tools = AsyncControlledMedicalTools(token, request_id=request_id)
        return await self._arun_with_tools(user_message, token, tools, session_verified=session_verified)

    def _run_with_tools(self, user_message: str, token: str, tools: ControlledMedicalTools, session_verified: bool = False) -> dict:
        early, msg, msg_lower, user_role, user_name = _precheck_and_extract_context(user_message, token, tools.trace_logs)
        if early is not None:
            return early

        if _LLM_API_KEY and _LLM_API_URL:
            llm_result = self._run_function_calling(msg, tools, user_role, user_name, session_verified=session_verified)
            if llm_result is not None:
                return llm_result

        early_intent, action = _prepare_intent_action(msg, msg_lower, user_role, user_name, tools.trace_logs)
        if early_intent is not None:
            return early_intent
        tool_called, method_name, kwargs, meta = action
        tool_result = getattr(tools, method_name)(**kwargs)
        return _format_intent_tool_result(tool_called, method_name, tool_result, meta, tools.trace_logs)

    async def _arun_with_tools(self, user_message: str, token: str, tools: AsyncControlledMedicalTools, session_verified: bool = False) -> dict:
        early, msg, msg_lower, user_role, user_name = _precheck_and_extract_context(user_message, token, tools.trace_logs)
        if early is not None:
            return early

        if _LLM_API_KEY and _LLM_API_URL:
            llm_result = await self._arun_function_calling(msg, tools, user_role, user_name, session_verified=session_verified)
            if llm_result is not None:
                return llm_result

        early_intent, action = _prepare_intent_action(msg, msg_lower, user_role, user_name, tools.trace_logs)
        if early_intent is not None:
            return early_intent
        tool_called, method_name, kwargs, meta = action
        tool_result = await getattr(tools, method_name)(**kwargs)
        return _format_intent_tool_result(tool_called, method_name, tool_result, meta, tools.trace_logs)
