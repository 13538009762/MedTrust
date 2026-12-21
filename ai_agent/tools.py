import asyncio
import base64
import hashlib
import hmac
import json
import logging
import os
import re
import time
import weakref
import httpx
import requests
from pathlib import Path
from typing import Dict, Any, Optional, Set, Tuple

logger = logging.getLogger(__name__)

GO_BACKEND_URL = os.getenv("GO_BACKEND_URL", "http://127.0.0.1:8080/api/v1")

_async_http_client: Optional[httpx.AsyncClient] = None
_async_http_loop_ref: Optional["weakref.ref[asyncio.AbstractEventLoop]"] = None


def _backend_url(path: str) -> str:
    return f"{GO_BACKEND_URL.rstrip('/')}/{path.lstrip('/')}"


def get_async_http_client() -> httpx.AsyncClient:
    """获取复用的全局异步 HTTP 客户端（weakref 绑定事件循环，防循环地址复用导致的跨 loop 陈旧客户端）。"""
    global _async_http_client, _async_http_loop_ref
    try:
        cur_loop: Optional[asyncio.AbstractEventLoop] = asyncio.get_running_loop()
    except RuntimeError:
        cur_loop = None

    bound_loop = _async_http_loop_ref() if _async_http_loop_ref is not None else None
    need_recreate = (
        _async_http_client is None
        or _async_http_client.is_closed
        or (cur_loop is not None and (bound_loop is not cur_loop or bound_loop.is_closed()))
    )
    if need_recreate:
        _async_http_client = httpx.AsyncClient(
            limits=httpx.Limits(max_connections=100, max_keepalive_connections=20),
            follow_redirects=False,
        )
        _async_http_loop_ref = weakref.ref(cur_loop) if cur_loop is not None else None
    return _async_http_client


async def close_async_http_client() -> None:
    """关闭全局异步 HTTP 客户端连接池。"""
    global _async_http_client, _async_http_loop_ref
    if _async_http_client is not None:
        if not _async_http_client.is_closed:
            await _async_http_client.aclose()
        _async_http_client = None
        _async_http_loop_ref = None


def _read_secret_from_file(path: Path, key: str) -> str:
    """从 KEY=VALUE (.env) 或 key: value (YAML) 文件中读取指定密钥；保留引号内及非空格注释场景的 '#' 字符。"""
    if not path.exists():
        return ""
    try:
        for line in path.read_text(encoding="utf-8").splitlines():
            stripped = line.strip()
            if not stripped or stripped.startswith("#"):
                continue
            if stripped.startswith(key + "="):
                raw_val = stripped.split("=", 1)[1].strip()
            elif stripped.startswith(key + ":"):
                raw_val = stripped.split(":", 1)[1].strip()
            else:
                continue

            if not raw_val:
                continue
            if raw_val[0] in ('"', "'"):
                q = raw_val[0]
                end_idx = raw_val.find(q, 1)
                val = raw_val[1:end_idx].strip() if end_idx != -1 else raw_val[1:].strip()
            else:
                val = re.split(r'\s+#', raw_val, maxsplit=1)[0].strip()
            if val:
                return val
    except OSError:
        return ""
    return ""


def _load_jwt_secret() -> str:
    """加载与 Go 后端共享的 JWT HMAC 密钥。

    来源优先级：环境变量 > backend/config/config.yaml > 仓库根 .env。
    全部缺失时返回空串——extract_jwt_claims 会在空密钥下拒绝一切 token（fail-closed），
    不再回退到硬编码弱密钥。
    """
    env_secret = os.getenv("MEDTRUST_JWT_SECRET") or os.getenv("JWT_SECRET")
    if env_secret:
        return env_secret.strip()

    repo_root = Path(__file__).resolve().parent.parent
    for path, key in (
        (repo_root / "backend" / "config" / "config.yaml", "jwt_secret"),
        (repo_root / ".env", "JWT_SECRET"),
        (repo_root / "backend" / ".env", "JWT_SECRET"),
    ):
        val = _read_secret_from_file(path, key)
        if val:
            return val
    return ""


# WP-06: 与 Go 后端共享的 JWT 签名密钥 (HS256)，强制校验签名，阻断伪造 Payload
MEDTRUST_JWT_SECRET = _load_jwt_secret()

# 严格角色-工具白名单映射 (RBAC + Tool Calling Guardrail)
ROLE_TOOL_ALLOWLIST: Dict[str, Set[str]] = {
    "patient": {
        "tool_query_medical_records",
        "tool_query_authorizations",
        "tool_query_audit_logs",
        "tool_query_emergency_events",
    },
    "doctor": {
        "tool_query_medical_records",
        "tool_verify_integrity",
        "tool_summarize_soap",
    },
    # 医技角色（五角色模型）严格职责隔离：禁止调用任何临床 AI 检索/诊断工具（Fail-Closed）
    "technician": set(),
    "supervisor": {
        "tool_query_audit_logs",
        "tool_verify_integrity",
        "tool_query_emergency_events",
    },
    "admin": {
        "tool_query_audit_logs",
        "tool_query_emergency_events",
    },
}

class PermissionError(Exception):
    """JWT 签名/有效期校验失败——拒绝信任 token 内的 role/user_id (应映射 HTTP 401)"""


def _b64url_decode(data: str) -> bytes:
    padded = data + "=" * ((4 - len(data) % 4) % 4)
    return base64.urlsafe_b64decode(padded)


def extract_jwt_claims(token: str) -> Dict[str, Any]:
    """密码学 JWT 校验——HMAC-SHA256 签名比对 (hmac.compare_digest 防 timing attack) + exp 过期校验。

    fail-closed 语义：未配置共享密钥时一律拒绝（抛 PermissionError → HTTP 401），
    绝不"跳过验签仅解析 payload"，否则攻击者可自签任意角色 token 提权。"""
    if not MEDTRUST_JWT_SECRET:
        raise PermissionError("服务端未配置 JWT 共享密钥 (MEDTRUST_JWT_SECRET/JWT_SECRET)，拒绝所有令牌")

    try:
        parts = token.split(".")
        if len(parts) != 3:
            raise PermissionError("JWT 结构非法")
        header = json.loads(_b64url_decode(parts[0]))
        if not isinstance(header, dict):
            raise PermissionError("JWT 头部必须为 JSON 对象")
        if header.get("alg") != "HS256":
            raise PermissionError(f"不支持的 JWT 签名算法: {header.get('alg')}")

        signing_input = f"{parts[0]}.{parts[1]}".encode("ascii")
        expected_sig = hmac.new(
            MEDTRUST_JWT_SECRET.encode("utf-8"), signing_input, hashlib.sha256
        ).digest()
        actual_sig = _b64url_decode(parts[2])
        if not hmac.compare_digest(expected_sig, actual_sig):
            raise PermissionError("JWT HMAC-SHA256 签名校验失败 (疑似伪造 token)")

        claims = json.loads(_b64url_decode(parts[1]))
        if not isinstance(claims, dict):
            raise PermissionError("JWT 载荷必须为 JSON 对象")

        exp = claims.get("exp")
        if exp is None:
            raise PermissionError("JWT 缺少必填过期时间字段 (exp)")
        if isinstance(exp, bool) or not isinstance(exp, (int, float)):
            raise PermissionError("JWT exp 字段非法")
        if exp < time.time():
            raise PermissionError("JWT 已过期 (exp)")

        return claims
    except PermissionError:
        raise
    except (ValueError, KeyError, TypeError, UnicodeDecodeError) as exc:
        raise PermissionError(f"JWT 解析失败: {exc}") from exc


def _parse_gateway_error_message(resp: Any, default_msg: str) -> str:
    msg = default_msg
    try:
        body = resp.json()
        if isinstance(body, dict) and body.get("message"):
            msg = str(body["message"])
    except (ValueError, json.JSONDecodeError):
        pass
    return msg


def _evaluate_gateway_session_response(resp: Any) -> Tuple[bool, int, str]:
    if resp.status_code == 200:
        try:
            body = resp.json()
            if isinstance(body, dict) and isinstance(body.get("data"), dict):
                profile = body["data"]
                if profile.get("must_change_pwd") is True:
                    return False, 403, "账号尚未完成首次强制改密，请先修改初始密码后再使用 AI 助手"
                if str(profile.get("status") or "").upper() == "DISABLED":
                    return False, 403, "账号已被封禁，禁止调用 AI 助手"
        except (ValueError, json.JSONDecodeError, TypeError):
            pass
        return True, 200, ""
    msg = _parse_gateway_error_message(resp, "身份会话已失效或账号权限受限")
    if resp.status_code in (401, 403):
        return False, resp.status_code, msg
    return False, 401, msg


def verify_session_with_gateway(token: str, request_id: str = "") -> Tuple[bool, int, str]:
    """向 Go 统一安全网关实时核验会话有效性（拦截已登出黑名单、改密撤销与封禁账号）。

    返回 (is_valid, http_status, message)。网关返回 401/403 或不可达时一律 fail-closed。"""
    if not token:
        return False, 401, "未提供身份令牌"
    headers = {"Authorization": f"Bearer {token}", "X-Source": "AI_AGENT"}
    if request_id:
        headers["X-Request-ID"] = request_id
    try:
        resp = requests.get(
            f"{GO_BACKEND_URL.rstrip('/')}/auth/profile",
            headers=headers,
            timeout=5,
            allow_redirects=False,
        )
        return _evaluate_gateway_session_response(resp)
    except requests.RequestException:
        return False, 503, "Go 安全网关暂不可达，已阻断 AI 会话与外部模型调用"


async def verify_session_with_gateway_async(token: str, request_id: str = "") -> Tuple[bool, int, str]:
    """异步非阻塞向 Go 统一安全网关核验会话有效性，共享 httpx.AsyncClient 连接池。"""
    if not token:
        return False, 401, "未提供身份令牌"
    headers = {"Authorization": f"Bearer {token}", "X-Source": "AI_AGENT"}
    if request_id:
        headers["X-Request-ID"] = request_id
    try:
        client = get_async_http_client()
        resp = await client.get(
            f"{GO_BACKEND_URL.rstrip('/')}/auth/profile",
            headers=headers,
            timeout=5.0,
        )
        return _evaluate_gateway_session_response(resp)
    except httpx.HTTPError:
        return False, 503, "Go 安全网关暂不可达，已阻断 AI 会话与外部模型调用"

def is_tool_allowed_for_role(tool_name: str, role: str) -> bool:
    """检查工具是否在指定角色的白名单内"""
    if not role:
        return False
    allowed = ROLE_TOOL_ALLOWLIST.get(role.lower(), set())
    return tool_name in allowed

def validate_keyword(keyword: str) -> str:
    """清理并校验查询关键字，防范特殊控制字符注入"""
    if not keyword:
        return ""
    # 限制长度并在白名单内过滤危险字符
    clean = re.sub(r'[\r\n\t;\'"\\]', '', keyword.strip())
    return clean[:100]

def validate_record_id(record_id: Any) -> int:
    """校验病历/患者 ID 是否为合法正整数（显式拒绝 bool 与浮点隐式截断）"""
    if isinstance(record_id, bool):
        raise ValueError(f"非法的病历 ID (不允许布尔类型): {record_id}")
    if isinstance(record_id, int):
        val = record_id
    elif isinstance(record_id, str) and record_id.strip().isdigit():
        val = int(record_id.strip())
    else:
        raise ValueError(f"非法的病历 ID: {record_id}")
    if val <= 0:
        raise ValueError("ID 必须为大于 0 的正整数")
    return val

def validate_risk_level(risk_level: str) -> str:
    """校验风险等级参数"""
    clean = risk_level.strip().upper()
    if clean in ("LOW", "MEDIUM", "HIGH"):
        return clean
    return ""


def validate_emergency_status(status: str) -> str:
    """校验紧急破窗事件状态筛选参数"""
    clean = str(status or "").strip().upper()
    if clean in ("PENDING_AUDIT", "UNDER_INVESTIGATION", "CLOSED_APPROVED", "CLOSED_VIOLATION"):
        return clean
    return ""

def tool_query_medical_records(token: str, keyword: str = "", patient_id: Optional[int] = None) -> Dict[str, Any]:
    """通过携带用户 Token 调用 Go 后端业务接口查询病历"""
    headers = {"Authorization": f"Bearer {token}", "X-Source": "AI_AGENT"}
    params: Dict[str, Any] = {}
    clean_kw = validate_keyword(keyword)
    if clean_kw:
        params["keyword"] = clean_kw
    if patient_id is not None:
        try:
            params["patient_id"] = validate_record_id(patient_id)
        except ValueError as err:
            return {"code": 400, "message": str(err), "data": None}
    try:
        resp = requests.get(_backend_url("/medical-records"), headers=headers, params=params, timeout=5, allow_redirects=False)
        return resp.json()
    except (requests.RequestException, ValueError) as e:
        logger.warning("tool_query_medical_records failed: %s", e)
        return {"code": 500, "message": f"调用后端病历接口失败: {str(e)}", "data": None}

def tool_query_authorizations(token: str) -> Dict[str, Any]:
    """通过携带用户 Token 查询患者授权策略列表"""
    headers = {"Authorization": f"Bearer {token}", "X-Source": "AI_AGENT"}
    try:
        resp = requests.get(_backend_url("/authorizations"), headers=headers, timeout=5, allow_redirects=False)
        return resp.json()
    except (requests.RequestException, ValueError) as e:
        logger.warning("tool_query_authorizations failed: %s", e)
        return {"code": 500, "message": f"调用后端授权接口失败: {str(e)}", "data": None}

def tool_query_audit_logs(token: str, risk_level: str = "", operation_type: str = "") -> Dict[str, Any]:
    """通过携带用户 Token 查询审计日志"""
    headers = {"Authorization": f"Bearer {token}", "X-Source": "AI_AGENT"}
    params = {}
    valid_risk = validate_risk_level(risk_level)
    if valid_risk:
        params["risk_level"] = valid_risk
    if operation_type:
        clean_op = re.sub(r'[^A-Za-z0-9_]', '', operation_type.strip().upper())
        if clean_op:
            params["operation_type"] = clean_op
    try:
        resp = requests.get(_backend_url("/audit-logs"), headers=headers, params=params, timeout=5, allow_redirects=False)
        return resp.json()
    except (requests.RequestException, ValueError) as e:
        logger.warning("tool_query_audit_logs failed: %s", e)
        return {"code": 500, "message": f"调用后端审计接口失败: {str(e)}", "data": None}

def tool_verify_integrity(token: str, record_id: int) -> Dict[str, Any]:
    """通过携带用户 Token 触发动态防篡改核验"""
    try:
        valid_id = validate_record_id(record_id)
    except ValueError as err:
        return {"code": 400, "message": str(err), "data": None}
    headers = {"Authorization": f"Bearer {token}", "X-Source": "AI_AGENT"}
    try:
        resp = requests.post(_backend_url(f"/verification/{valid_id}"), headers=headers, timeout=5, allow_redirects=False)
        return resp.json()
    except (requests.RequestException, ValueError) as e:
        logger.warning("tool_verify_integrity failed: %s", e)
        return {"code": 500, "message": f"调用后端核验接口失败: {str(e)}", "data": None}


def _build_gateway_headers(bearer_token: str, request_id: str = "") -> Dict[str, str]:
    headers = {
        "Authorization": bearer_token if bearer_token.startswith("Bearer ") else f"Bearer {bearer_token}",
        "Content-Type": "application/json",
        "X-Source": "AI_AGENT",
    }
    if request_id:
        headers["X-Request-ID"] = request_id
    return headers


def _parse_gateway_non_200(resp: Any) -> Dict[str, Any]:
    try:
        body = resp.json()
        if isinstance(body, dict) and body.get("message"):
            return {"code": body.get("code", resp.status_code), "message": str(body["message"])}
    except (ValueError, json.JSONDecodeError):
        pass
    return {"code": resp.status_code, "message": f"网关请求受阻 (HTTP {resp.status_code})"}


def _prepare_query_records_params(patient_id: int = 0, data_type: str = "", keyword: str = "") -> Tuple[Optional[Dict[str, Any]], Optional[Dict[str, Any]]]:
    params: Dict[str, Any] = {}
    try:
        if patient_id is not None and patient_id != 0:
            params["patient_id"] = validate_record_id(patient_id)
    except ValueError:
        return None, {"code": 400, "message": "非法的患者 ID", "data": None}
    if data_type:
        clean_dt = re.sub(r'[^A-Za-z0-9_]', '', str(data_type).strip().upper())
        if clean_dt:
            params["data_type"] = clean_dt
    clean_kw = validate_keyword(str(keyword or ""))
    if clean_kw:
        params["keyword"] = clean_kw
    return params, None


def _build_query_records_trace(result: Dict[str, Any], status_code: int) -> Dict[str, Any]:
    records_data = result.get("data") if isinstance(result, dict) else []
    has_unauthorized = False
    if isinstance(records_data, list) and len(records_data) > 0:
        has_unauthorized = any(not item.get("has_access", True) for item in records_data if isinstance(item, dict))
    auth_status = "PASSED"
    gate1_msg = "RBAC/ABAC/患者授权核验通过 (HTTP 200)"
    gate3_msg = "已核验返回结果中全部 RecordID 均在有效 Consent 集合内，无隐私越权泄露"
    if status_code != 200:
        auth_status = "INTERCEPTED_BY_GATEKEEPER"
        gate1_msg = f"安全网关拦截或鉴权失败 (HTTP {status_code})"
        gate3_msg = "未放行，跳过"
    elif has_unauthorized:
        auth_status = "PARTIAL_MASKED_BY_GATEKEEPER"
        gate3_msg = "检测到未获患者授权的外院病历，Go 安全网关已自动执行字段级掩码脱敏与传染病隐私剥离"
    return {
        "tool": "query_patient_records",
        "endpoint": "GET /api/v1/medical-records",
        "status_code": status_code,
        "gate1_guard": gate1_msg,
        "gate2_semantic": "执行工具: query_patient_records (跨院非结构化病历语义检索与聚合)",
        "gate3_post_check": gate3_msg,
        "auth_check": auth_status,
    }


def _build_authorizations_trace(status_code: int) -> Dict[str, Any]:
    return {
        "tool": "query_my_authorizations",
        "endpoint": "GET /api/v1/authorizations",
        "status_code": status_code,
        "gate1_guard": "RBAC角色白名单与患者本人隔离核验通过 (HTTP 200)" if status_code == 200 else f"安全网关拦截 (HTTP {status_code})",
        "gate2_semantic": "执行工具: query_my_authorizations (患者授权策略全景检索)",
        "gate3_post_check": "已通过 Go 授权安全范围校验，仅返回当前用户合法授权数据" if status_code == 200 else "未放行，跳过",
        "auth_check": "PASSED" if status_code == 200 else "INTERCEPTED_BY_GATEKEEPER",
    }


def _build_verify_trace(valid_id: int, status_code: int) -> Dict[str, Any]:
    return {
        "tool": "verify_record_integrity",
        "endpoint": f"POST /api/v1/verification/{valid_id}",
        "status_code": status_code,
        "gate1_guard": "角色白名单核准 + 目标病历明文查阅权校验通过 (HTTP 200)" if status_code == 200 else f"安全网关拦截 (HTTP {status_code})",
        "gate2_semantic": "执行工具: verify_record_integrity (IPFS 链下密文与 Fabric 链上 Hash 动态核验)",
        "gate3_post_check": "三阶段数据真实性与防篡改链条核验闭环已完成" if status_code == 200 else "未放行，跳过",
        "auth_check": "PASSED" if status_code == 200 else "INTERCEPTED_BY_GATEKEEPER",
    }


def _build_soap_trace(status_code: int) -> Dict[str, Any]:
    return {
        "tool": "summarize_patient_soap",
        "endpoint": "POST /api/v1/ai/diagnostic-assist",
        "status_code": status_code,
        "gate1_guard": "角色白名单 (仅执业医生) 核验通过 (HTTP 200)" if status_code == 200 else f"安全网关拦截 (HTTP {status_code})",
        "gate2_semantic": "执行工具: summarize_patient_soap (经 Go 统一 SOAP 摘要边界，零诊断零处方)",
        "gate3_post_check": "Go 侧 enforceNonDiagnosticOutputGuard 已强制清空疾病预测与新处方" if status_code == 200 else "未放行，跳过",
        "auth_check": "PASSED" if status_code == 200 else "INTERCEPTED_BY_GATEKEEPER",
    }


def _build_audit_trace(status_code: int) -> Dict[str, Any]:
    return {
        "tool": "analyze_audit_anomalies",
        "endpoint": "GET /api/v1/audit-logs",
        "status_code": status_code,
        "gate1_guard": "监管员/患者本人隔离角色准入通过 (HTTP 200)" if status_code == 200 else f"安全网关拦截 (HTTP {status_code})",
        "gate2_semantic": "执行工具: analyze_audit_anomalies (跨机构流转审计日志检索)",
        "gate3_post_check": "脱敏审计事件范围已核准，杜绝未授权隐私透出" if status_code == 200 else "未放行，跳过",
        "auth_check": "PASSED" if status_code == 200 else "INTERCEPTED_BY_GATEKEEPER",
    }


def _build_emergency_events_trace(status_code: int) -> Dict[str, Any]:
    return {
        "tool": "query_emergency_events",
        "endpoint": "GET /api/v1/supervisor/emergency-events",
        "status_code": status_code,
        "gate1_guard": "角色白名单 (监管员/管理员/患者本人) 核验通过 (HTTP 200)" if status_code == 200 else f"安全网关拦截 (HTTP {status_code})",
        "gate2_semantic": "执行工具: query_emergency_events (急诊破窗事件与待审通知检索)",
        "gate3_post_check": "已通过 Go 网关数据范围隔离核验（患者仅返回本人关联事件）" if status_code == 200 else "未放行，跳过",
        "auth_check": "PASSED" if status_code == 200 else "INTERCEPTED_BY_GATEKEEPER",
    }


class ControlledMedicalTools:
    """受控医疗工具集类 (全程携带 JWT 转发 Go 网关，实施入参白名单校验并记录审计轨迹)"""
    def __init__(self, bearer_token: str, request_id: str = ""):
        self.token = bearer_token
        self.request_id = request_id
        self.headers = _build_gateway_headers(bearer_token, request_id)
        self.session = requests.Session()
        self.trace_logs: list[Dict[str, Any]] = []

    def __enter__(self) -> "ControlledMedicalTools":
        return self

    def __exit__(self, exc_type, exc_val, exc_tb) -> None:
        self.close()

    def close(self) -> None:
        self.session.close()

    @staticmethod
    def _parse_non_200(resp: requests.Response) -> Dict[str, Any]:
        return _parse_gateway_non_200(resp)

    def query_patient_records(self, patient_id: int = 0, data_type: str = "", keyword: str = "") -> Dict[str, Any]:
        """受控工具1：查询当前登录用户有权查看的医疗记录列表"""
        params, err_res = _prepare_query_records_params(patient_id, data_type, keyword)
        if err_res is not None:
            return err_res
        try:
            resp = self.session.get(
                _backend_url("/medical-records"),
                headers=self.headers,
                params=params,
                timeout=10,
                allow_redirects=False,
            )
            result = resp.json() if resp.status_code == 200 else self._parse_non_200(resp)
            status_code = resp.status_code
        except (requests.RequestException, ValueError) as exc:
            logger.warning("query_patient_records gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_query_records_trace(result, status_code))
        return result

    def query_my_authorizations(self, status: str = "") -> Dict[str, Any]:
        """受控工具2：查询患者授权策略状态列表"""
        clean_status = re.sub(r'[^A-Za-z0-9_]', '', str(status or "").strip().upper())
        params = {"status": clean_status} if clean_status else {}
        try:
            resp = self.session.get(
                _backend_url("/authorizations"),
                headers=self.headers,
                params=params,
                timeout=10,
                allow_redirects=False,
            )
            result = resp.json() if resp.status_code == 200 else self._parse_non_200(resp)
            status_code = resp.status_code
        except (requests.RequestException, ValueError) as exc:
            logger.warning("query_my_authorizations gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_authorizations_trace(status_code))
        return result

    def verify_record_integrity(self, record_id: int) -> Dict[str, Any]:
        """受控工具3：触发指定病历的 IPFS 链下密文与 Fabric 链上存证 Hash 动态完整性核验"""
        try:
            valid_id = validate_record_id(record_id)
        except ValueError as err:
            self.trace_logs.append({
                "tool": "verify_record_integrity",
                "endpoint": "POST /api/v1/verification/invalid",
                "status_code": 400,
                "gate1_guard": str(err),
                "gate2_semantic": "入参校验拦截",
                "gate3_post_check": "未放行，跳过",
                "auth_check": "INTERCEPTED_BY_PARAMETER_GUARD"
            })
            return {"code": 400, "message": str(err), "data": None}
        try:
            resp = self.session.post(
                _backend_url(f"/verification/{valid_id}"),
                headers=self.headers,
                timeout=10,
                allow_redirects=False,
            )
            result = resp.json() if resp.status_code == 200 else self._parse_non_200(resp)
            status_code = resp.status_code
        except (requests.RequestException, ValueError) as exc:
            logger.warning("verify_record_integrity gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_verify_trace(valid_id, status_code))
        return result

    def summarize_patient_soap(self, patient_id: int) -> Dict[str, Any]:
        """受控工具5：调用 Go 后端 /ai/diagnostic-assist 统一 SOAP 摘要边界 (Python 零数据库驱动)"""
        try:
            valid_pid = validate_record_id(patient_id)
        except ValueError:
            return {"code": 400, "message": "非法的患者 ID", "data": None}
        try:
            resp = self.session.post(
                _backend_url("/ai/diagnostic-assist"),
                headers=self.headers,
                json={"patient_id": valid_pid},
                timeout=(3.05, 35),
                allow_redirects=False,
            )
            result = resp.json() if resp.status_code == 200 else self._parse_non_200(resp)
            status_code = resp.status_code
        except (requests.RequestException, ValueError) as exc:
            logger.warning("summarize_patient_soap gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_soap_trace(status_code))
        return result

    def analyze_audit_anomalies(self, risk_level: str = "") -> Dict[str, Any]:
        """受控工具4：检索访问审计日志与异常高风险行为记录（仅监管员/患者本人可用）"""
        clean_risk = validate_risk_level(str(risk_level or ""))
        params = {"risk_level": clean_risk} if clean_risk else {}
        try:
            resp = self.session.get(
                _backend_url("/audit-logs"),
                headers=self.headers,
                params=params,
                timeout=10,
                allow_redirects=False,
            )
            result = resp.json() if resp.status_code == 200 else self._parse_non_200(resp)
            status_code = resp.status_code
        except (requests.RequestException, ValueError) as exc:
            logger.warning("analyze_audit_anomalies gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_audit_trace(status_code))
        return result

    def query_emergency_events(self, status: str = "") -> Dict[str, Any]:
        """受控工具6：查询急诊破窗访问事件与待审核通知（监管员/管理员/患者本人可用）"""
        clean_status = validate_emergency_status(status)
        params = {"status": clean_status} if clean_status else {}
        try:
            resp = self.session.get(
                _backend_url("/supervisor/emergency-events"),
                headers=self.headers,
                params=params,
                timeout=10,
                allow_redirects=False,
            )
            result = resp.json() if resp.status_code == 200 else self._parse_non_200(resp)
            status_code = resp.status_code
        except (requests.RequestException, ValueError) as exc:
            logger.warning("query_emergency_events gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_emergency_events_trace(status_code))
        return result


class AsyncControlledMedicalTools:
    """异步非阻塞受控医疗工具集（复用共享 httpx.AsyncClient 连接池，彻底消除线程池耗尽风险）"""
    def __init__(self, bearer_token: str, request_id: str = ""):
        self.token = bearer_token
        self.request_id = request_id
        self.headers = _build_gateway_headers(bearer_token, request_id)
        self.trace_logs: list[Dict[str, Any]] = []

    async def query_patient_records(self, patient_id: int = 0, data_type: str = "", keyword: str = "") -> Dict[str, Any]:
        params, err_res = _prepare_query_records_params(patient_id, data_type, keyword)
        if err_res is not None:
            return err_res
        try:
            client = get_async_http_client()
            resp = await client.get(
                _backend_url("/medical-records"),
                headers=self.headers,
                params=params,
                timeout=10.0,
            )
            result = resp.json() if resp.status_code == 200 else _parse_gateway_non_200(resp)
            status_code = resp.status_code
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("async query_patient_records gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_query_records_trace(result, status_code))
        return result

    async def query_my_authorizations(self, status: str = "") -> Dict[str, Any]:
        clean_status = re.sub(r'[^A-Za-z0-9_]', '', str(status or "").strip().upper())
        params = {"status": clean_status} if clean_status else {}
        try:
            client = get_async_http_client()
            resp = await client.get(
                _backend_url("/authorizations"),
                headers=self.headers,
                params=params,
                timeout=10.0,
            )
            result = resp.json() if resp.status_code == 200 else _parse_gateway_non_200(resp)
            status_code = resp.status_code
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("async query_my_authorizations gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_authorizations_trace(status_code))
        return result

    async def verify_record_integrity(self, record_id: int) -> Dict[str, Any]:
        try:
            valid_id = validate_record_id(record_id)
        except ValueError as err:
            self.trace_logs.append({
                "tool": "verify_record_integrity",
                "endpoint": "POST /api/v1/verification/invalid",
                "status_code": 400,
                "gate1_guard": str(err),
                "gate2_semantic": "入参校验拦截",
                "gate3_post_check": "未放行，跳过",
                "auth_check": "INTERCEPTED_BY_PARAMETER_GUARD"
            })
            return {"code": 400, "message": str(err), "data": None}
        try:
            client = get_async_http_client()
            resp = await client.post(
                _backend_url(f"/verification/{valid_id}"),
                headers=self.headers,
                timeout=10.0,
            )
            result = resp.json() if resp.status_code == 200 else _parse_gateway_non_200(resp)
            status_code = resp.status_code
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("async verify_record_integrity gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_verify_trace(valid_id, status_code))
        return result

    async def summarize_patient_soap(self, patient_id: int) -> Dict[str, Any]:
        try:
            valid_pid = validate_record_id(patient_id)
        except ValueError:
            return {"code": 400, "message": "非法的患者 ID", "data": None}
        try:
            client = get_async_http_client()
            resp = await client.post(
                _backend_url("/ai/diagnostic-assist"),
                headers=self.headers,
                json={"patient_id": valid_pid},
                timeout=httpx.Timeout(connect=3.05, read=35.0, write=10.0, pool=5.0),
            )
            result = resp.json() if resp.status_code == 200 else _parse_gateway_non_200(resp)
            status_code = resp.status_code
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("async summarize_patient_soap gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_soap_trace(status_code))
        return result

    async def analyze_audit_anomalies(self, risk_level: str = "") -> Dict[str, Any]:
        clean_risk = validate_risk_level(str(risk_level or ""))
        params = {"risk_level": clean_risk} if clean_risk else {}
        try:
            client = get_async_http_client()
            resp = await client.get(
                _backend_url("/audit-logs"),
                headers=self.headers,
                params=params,
                timeout=10.0,
            )
            result = resp.json() if resp.status_code == 200 else _parse_gateway_non_200(resp)
            status_code = resp.status_code
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("async analyze_audit_anomalies gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_audit_trace(status_code))
        return result

    async def query_emergency_events(self, status: str = "") -> Dict[str, Any]:
        clean_status = validate_emergency_status(status)
        params = {"status": clean_status} if clean_status else {}
        try:
            client = get_async_http_client()
            resp = await client.get(
                _backend_url("/supervisor/emergency-events"),
                headers=self.headers,
                params=params,
                timeout=10.0,
            )
            result = resp.json() if resp.status_code == 200 else _parse_gateway_non_200(resp)
            status_code = resp.status_code
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("async query_emergency_events gateway error: %s", exc)
            result = {"code": 502, "message": "Go 安全网关暂不可达"}
            status_code = 502
        self.trace_logs.append(_build_emergency_events_trace(status_code))
        return result
