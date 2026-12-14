# -*- coding: utf-8 -*-
"""Batch 2 回归测试：AI Agent 全链路异步 httpx.AsyncClient + async /health + tamper_tool 账本缓存"""
import asyncio
import inspect
import json
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import AsyncMock, MagicMock, patch

from fastapi.testclient import TestClient

import agent as agent_module
import main
import tools


class TestBatch2_AsyncHealthAndHttpxClient(unittest.TestCase):
    def test_health_endpoint_is_coroutine_and_returns_200(self):
        self.assertTrue(
            inspect.iscoroutinefunction(main.health),
            "GET /health 必须为 async def，避免工作线程池耗尽时饿死健康检查",
        )
        with TestClient(main.app) as client:
            resp = client.get("/health")
        self.assertEqual(resp.status_code, 200)
        self.assertEqual(resp.json().get("status"), "ok")

    def test_async_session_verify_and_agent_arun_use_shared_httpx(self):
        async def run_test():
            client = tools.get_async_http_client()
            client2 = tools.get_async_http_client()
            self.assertIs(client, client2)
            self.assertFalse(client.follow_redirects)

            fake_resp = MagicMock()
            fake_resp.status_code = 200
            fake_resp.json.return_value = {"code": 200, "data": []}

            with patch.object(client, "get", new=AsyncMock(return_value=fake_resp)) as mock_get, \
                 patch("requests.get", side_effect=AssertionError("async flow must not call sync requests.get")), \
                 patch("requests.post", side_effect=AssertionError("async flow must not call sync requests.post")):
                ok, code, msg = await tools.verify_session_with_gateway_async("tok-abc", request_id="rid-1")
                self.assertTrue(ok)
                self.assertEqual(code, 200)
                self.assertEqual(msg, "")
                mock_get.assert_awaited_once()

                atools = tools.AsyncControlledMedicalTools("tok-abc", request_id="rid-1")
                res = await atools.query_patient_records(keyword="张三")
                self.assertEqual(res["code"], 200)
                self.assertEqual(len(atools.trace_logs), 1)
                self.assertEqual(atools.trace_logs[0]["tool"], "query_patient_records")

                # Exercise MedTrustAgent.arun end-to-end
                import base64
                import hashlib
                import hmac
                import time
                saved_secret = tools.MEDTRUST_JWT_SECRET
                tools.MEDTRUST_JWT_SECRET = "batch2-async-test-secret"
                try:
                    hdr = base64.urlsafe_b64encode(json.dumps({"alg": "HS256"}).encode()).decode().rstrip("=")
                    pay = base64.urlsafe_b64encode(json.dumps({"role": "doctor", "user_id": 1, "exp": int(time.time()) + 3600}).encode()).decode().rstrip("=")
                    sig = hmac.new(tools.MEDTRUST_JWT_SECRET.encode(), f"{hdr}.{pay}".encode("ascii"), hashlib.sha256).digest()
                    doc_tok = f"{hdr}.{pay}.{base64.urlsafe_b64encode(sig).decode().rstrip('=')}"
                    ag = agent_module.MedTrustAgent()
                    arun_res = await ag.arun("查询患者张三的病历", doc_tok, session_verified=True, request_id="rid-2")
                    self.assertEqual(arun_res["tool_status"], "EXECUTED")
                    self.assertEqual(arun_res["tool_called"], "query_patient_records(keyword='张三')")
                finally:
                    tools.MEDTRUST_JWT_SECRET = saved_secret

        asyncio.run(run_test())


class TestBatch2_TamperLedgerCache(unittest.TestCase):
    def test_tamper_tool_loads_jsonl_and_caches_by_mtime(self):
        repo_root = Path(__file__).resolve().parent.parent
        tamper_dir = str(repo_root / "tamper_tool")
        if tamper_dir not in sys.path:
            sys.path.insert(0, tamper_dir)
        import server as tamper_server  # noqa: E402

        with tempfile.TemporaryDirectory() as tmp:
            jsonl_path = os.path.join(tmp, "ledger_history.jsonl")
            rec = {
                "asset_id": "REC_CACHE_01",
                "payload": {"clinical_hash": "hash-cached-jsonl-001"},
            }
            with open(jsonl_path, "w", encoding="utf-8") as f:
                f.write(json.dumps(rec) + "\n")

            tamper_server._LEDGER_HASH_CACHE.clear()
            hashes1 = tamper_server._get_cached_ledger_hashes(jsonl_path, is_jsonl=True)
            self.assertEqual(hashes1.get("REC_CACHE_01"), "hash-cached-jsonl-001")

            # 第二次命中缓存不应再次打开读取文件
            with patch("builtins.open", side_effect=AssertionError("expected mtime+size cache hit")):
                hashes2 = tamper_server._get_cached_ledger_hashes(jsonl_path, is_jsonl=True)
            self.assertEqual(hashes2.get("REC_CACHE_01"), "hash-cached-jsonl-001")


if __name__ == "__main__":
    unittest.main()
