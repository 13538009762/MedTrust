import asyncio
from collections import OrderedDict
from contextlib import asynccontextmanager
import inspect
import os
import re
import threading
import time
import uuid
from typing import Any, Dict, List

import uvicorn
from fastapi import FastAPI, Header, HTTPException, Request
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import JSONResponse
from pydantic import BaseModel, ConfigDict, Field
from agent import MedTrustAgent
from tools import (
    JWTAuthError,
    _is_tech_profile,
    close_async_http_client,
    extract_jwt_claims,
    get_async_http_client,
    verify_session_with_gateway,
    verify_session_with_gateway_async,
)

_ORIG_VERIFY_SESSION_FN = verify_session_with_gateway


@asynccontextmanager
async def lifespan(_app: FastAPI):
    get_async_http_client()
    try:
        yield
    finally:
        await close_async_http_client()


app = FastAPI(
    title="MedTrust Controlled AI Agent Service",
    description="Python FastAPI AI Agent with Tool Calling strictly authenticated via Go Backend Gateway",
    version="2.0.0",
    lifespan=lifespan,
)

_REQUEST_ID_PATTERN = re.compile(r"^[A-Za-z0-9._:-]{1,128}$")


@app.middleware("http")
async def request_id_middleware(request: Request, call_next):
    raw_id = (request.headers.get("X-Request-ID") or "").strip()
    req_id = raw_id if _REQUEST_ID_PATTERN.match(raw_id) else uuid.uuid4().hex
    request.state.request_id = req_id
    response = await call_next(request)
    response.headers["X-Request-ID"] = req_id
    return response


@app.exception_handler(HTTPException)
async def http_exception_handler(_request: Request, exc: HTTPException):
    detail_str = str(exc.detail)
    return JSONResponse(
        status_code=exc.status_code,
        content={
            "code": exc.status_code,
            "message": detail_str,
            "detail": detail_str,
            "data": None,
        },
    )


# WP-04: 收紧 CORS——禁止 allow_origins=["*"] 与 allow_credentials=True 组合
_default_origins = ["http://localhost:5173", "http://127.0.0.1:5173", "http://localhost:8080"]
_origins_raw = os.environ.get("MEDTRUST_CORS_ORIGINS", "")
allow_origins = [o.strip() for o in _origins_raw.split(",") if o.strip() and o.strip() != "*"] if _origins_raw else _default_origins
if not allow_origins:
    allow_origins = _default_origins

app.add_middleware(
    CORSMiddleware,
    allow_origins=allow_origins,
    allow_credentials=True,
    allow_methods=["GET", "POST", "OPTIONS"],
    allow_headers=["Authorization", "Content-Type", "X-Request-ID"],
    expose_headers=["X-Request-ID"],
)

agent = MedTrustAgent()

def _parse_positive_int_env(name: str, default: int, minimum: int = 1) -> int:
    raw = (os.environ.get(name) or "").strip()
    if not raw:
        return default
    try:
        val = int(raw)
    except ValueError:
        return default
    return max(val, minimum)


# V-08 / Task 8: OrderedDict LRU (8192 桶上限) + time.monotonic() 单调时钟滑动窗口限流保护
AI_CHAT_RATE_LIMIT = _parse_positive_int_env("AI_CHAT_RATE_LIMIT", 30, minimum=1)
AI_CHAT_RATE_WINDOW = _parse_positive_int_env("AI_CHAT_RATE_WINDOW", 60, minimum=1)
AI_CHAT_RATE_MAX_BUCKETS = 8192
_rate_limit_buckets: "OrderedDict[str, List[float]]" = OrderedDict()
_rate_limit_lock = threading.Lock()


def _check_rate_limit(subject_key: str) -> bool:
    now = time.monotonic()
    cutoff = now - AI_CHAT_RATE_WINDOW
    with _rate_limit_lock:
        timestamps = [ts for ts in _rate_limit_buckets.get(subject_key, []) if ts > cutoff]
        if len(timestamps) >= AI_CHAT_RATE_LIMIT:
            _rate_limit_buckets[subject_key] = timestamps
            _rate_limit_buckets.move_to_end(subject_key)
            return False
        timestamps.append(now)
        _rate_limit_buckets[subject_key] = timestamps
        _rate_limit_buckets.move_to_end(subject_key)
        if len(_rate_limit_buckets) > AI_CHAT_RATE_MAX_BUCKETS:
            stale_keys = [k for k, v in _rate_limit_buckets.items() if not v or v[-1] <= cutoff]
            for k in stale_keys:
                _rate_limit_buckets.pop(k, None)
            while len(_rate_limit_buckets) > AI_CHAT_RATE_MAX_BUCKETS:
                _rate_limit_buckets.popitem(last=False)
        return True


class ChatRequest(BaseModel):
    model_config = ConfigDict(populate_by_name=True, extra="ignore")
    message: str = Field(..., min_length=1, max_length=2000)


@app.get("/health")
async def health() -> Dict[str, str]:
    return {"status": "ok", "service": "MedTrust AI Agent"}


@app.post("/api/v1/ai/chat")
@app.post("/api/ai/chat")
async def chat(req: ChatRequest, request: Request, authorization: str | None = Header(None)) -> Dict[str, Any]:
    token = ""
    if authorization:
        auth_str = authorization.strip()
        if auth_str.lower().startswith("bearer "):
            token = auth_str[7:].strip()
        else:
            token = auth_str

    if not token:
        raise HTTPException(status_code=401, detail="Missing or invalid Bearer authorization token")

    # 1. 本地密码学验签 + 过期校验 (快速拦截伪造令牌)
    try:
        claims = extract_jwt_claims(token)
    except JWTAuthError as exc:
        raise HTTPException(status_code=401, detail=str(exc))

    # 1.5 五角色职责隔离：医技角色及 tech_*/TECH* 账号禁止调用临床 AI 助手
    if _is_tech_profile(
        str(claims.get("role", "")),
        str(claims.get("username", "")),
        str(claims.get("user_no", "")),
    ):
        raise HTTPException(
            status_code=403,
            detail="职责隔离拦截：医技角色仅限使用检验/影像检查工作台，禁止调用受控 AI 辅助检索",
        )

    # 2. 按用户维度执行滑动窗口限流保护
    client_host = request.client.host if request.client else "unknown"
    rate_key = f"uid:{claims.get('user_id', client_host)}"
    if not _check_rate_limit(rate_key):
        raise HTTPException(status_code=429, detail="AI 对话请求过于频繁，请稍后再试")

    request_id = getattr(request.state, "request_id", "")

    # 3. 向 Go 统一安全网关实时核验会话有效性（直接走事件循环异步 httpx 连接池，不占用工作线程池）
    if verify_session_with_gateway is _ORIG_VERIFY_SESSION_FN:
        ok, status_code, err_msg = await verify_session_with_gateway_async(token, request_id, expected_claims=claims)
    else:
        maybe_verified = verify_session_with_gateway(token, request_id)
        if inspect.isawaitable(maybe_verified):
            ok, status_code, err_msg = await maybe_verified
        else:
            ok, status_code, err_msg = maybe_verified
    if not ok:
        raise HTTPException(status_code=status_code, detail=err_msg)

    # 4. 非阻塞异步执行 Agent 与后端网关/LLM 请求，避免慢请求占满 AnyIO 线程池饿死 /health
    if getattr(agent.run, "__func__", None) is MedTrustAgent.run:
        res = await agent.arun(req.message, token, True, request_id)
    else:
        maybe_res = agent.run(req.message, token, True, request_id)
        if inspect.isawaitable(maybe_res):
            res = await maybe_res
        else:
            res = maybe_res
    if res.get("tool_status") == "AUTH_REJECTED":
        raise HTTPException(status_code=401, detail=res.get("reply", "Unauthorized"))
    # RBAC_DENIED (HTTP 403) 仅用于账号级硬阻断（如 technician 职责隔离）；对话内单个越权工具软拦截返回 INTERCEPTED (HTTP 200)
    if res.get("tool_status") == "RBAC_DENIED":
        raise HTTPException(status_code=403, detail=res.get("reply", "Forbidden"))

    if isinstance(res, dict) and request_id:
        res.setdefault("request_id", request_id)

    return {
        "code": 200,
        "message": "AI 解析响应成功",
        "data": res,
    }


if __name__ == "__main__":
    uvicorn.run("main:app", host="127.0.0.1", port=8000, reload=False)
