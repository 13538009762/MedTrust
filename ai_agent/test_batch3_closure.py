# -*- coding: utf-8 -*-
"""Batch 3 回归测试：AI Agent 业务闭环/安全加固 + Tamper Tool 生产阻断/快照回滚/Pytest 可收集性"""
import base64
import hashlib
import hmac
import importlib
import json
import os
import sys
import tempfile
import time
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

import agent as agent_module
import tools


def _make_jwt(secret: str, claims: dict) -> str:
    payload_claims = dict(claims)
    if "exp" not in payload_claims:
        payload_claims["exp"] = int(time.time()) + 3600
    hdr = base64.urlsafe_b64encode(json.dumps({"alg": "HS256", "typ": "JWT"}).encode()).decode().rstrip("=")
    pay = base64.urlsafe_b64encode(json.dumps(payload_claims).encode()).decode().rstrip("=")
    sig = hmac.new(secret.encode("utf-8"), f"{hdr}.{pay}".encode("ascii"), hashlib.sha256).digest()
    return f"{hdr}.{pay}.{base64.urlsafe_b64encode(sig).decode().rstrip('=')}"


class TestBatch3_AIAgentClosureAndHardening(unittest.TestCase):
    def test_verify_tool_in_llm_schema_and_url_normalization(self):
        names = {item["function"]["name"] for item in agent_module.CONTROLLED_TOOLS_SCHEMA}
        self.assertIn("verify_record_integrity", names)
        self.assertIn("verify_record_integrity", agent_module._TOOL_ARGS_MODELS)
        self.assertIn("verify_record_integrity", agent_module._TOOL_NAME_MAP)

        with patch.object(agent_module, "_LLM_API_URL", "https://llm.local/v1/chat/completions"):
            url, _, _ = agent_module._build_llm_request("hello")
            self.assertEqual(url, "https://llm.local/v1/chat/completions")

        with patch.object(agent_module, "_LLM_API_URL", "https://llm.local/v1"):
            url, _, _ = agent_module._build_llm_request("hello")
            self.assertEqual(url, "https://llm.local/v1/chat/completions")

    def test_malformed_llm_tool_args_rejected_without_empty_fallback(self):
        resp_json = {
            "choices": [{
                "message": {
                    "tool_calls": [{
                        "function": {"name": "search_medical_records", "arguments": "{bad json"}
                    }]
                }
            }]
        }
        early, spec = agent_module._extract_llm_tool_call_or_text(resp_json, "查询病历", "doctor", [])
        self.assertIsNone(spec)
        self.assertEqual(early["tool_status"], "INTERCEPTED")
        self.assertIn("参数解析拦截", early["reply"])

        resp_list = {
            "choices": [{
                "message": {
                    "tool_calls": [{
                        "function": {"name": "search_medical_records", "arguments": "[\"not-dict\"]"}
                    }]
                }
            }]
        }
        early2, spec2 = agent_module._extract_llm_tool_call_or_text(resp_list, "查询病历", "doctor", [])
        self.assertIsNone(spec2)
        self.assertEqual(early2["tool_status"], "INTERCEPTED")

    def test_soap_rbac_blocks_patient_and_supervisor_and_surfaces_allergies(self):
        saved_secret = tools.MEDTRUST_JWT_SECRET
        tools.MEDTRUST_JWT_SECRET = "batch3-soap-secret"
        try:
            ag = agent_module.MedTrustAgent()
            for role in ("patient", "supervisor"):
                tok = _make_jwt(tools.MEDTRUST_JWT_SECRET, {"role": role, "user_id": 10})
                res = ag.run("生成患者 4 的 SOAP 病程摘要", tok)
                self.assertEqual(res["tool_called"], "tool_summarize_soap")
                self.assertEqual(res["tool_status"], "INTERCEPTED")
                self.assertIn("403 Forbidden", res["reply"])

            doc_tok = _make_jwt(tools.MEDTRUST_JWT_SECRET, {"role": "doctor", "user_id": 1})
            soap_resp = {
                "code": 200,
                "data": {
                    "patient_name": "张三",
                    "authorized_record_count": 2,
                    "hidden_allergy_clues": ["青霉素过敏", "头孢类严重过敏史"],
                    "soap_summary": {"subjective": "胸痛3天", "objective": "BP 155/98", "assessment": "高血压", "plan": "心电图"},
                },
            }
            with patch.object(tools.ControlledMedicalTools, "summarize_patient_soap", return_value=soap_resp):
                res_doc = ag.run("生成患者 4 的 SOAP 病程摘要", doc_tok)
                self.assertEqual(res_doc["tool_status"], "EXECUTED")
                self.assertIn("隐匿过敏与高危警示线索", res_doc["reply"])
                self.assertIn("青霉素过敏", res_doc["reply"])
        finally:
            tools.MEDTRUST_JWT_SECRET = saved_secret

    def test_secret_reader_hash_jwt_validation_gateway_checks_and_sanitize(self):
        # 1. '#' preserved inside env secret value
        with tempfile.TemporaryDirectory() as tmp:
            env_path = Path(tmp) / ".env"
            env_path.write_text('JWT_SECRET=my#strong#secret # trailing comment\n', encoding="utf-8")
            self.assertEqual(tools._read_secret_from_file(env_path, "JWT_SECRET"), "my#strong#secret")

            quoted_path = Path(tmp) / ".env.quoted"
            quoted_path.write_text('JWT_SECRET="abc#def#123" # comment\n', encoding="utf-8")
            self.assertEqual(tools._read_secret_from_file(quoted_path, "JWT_SECRET"), "abc#def#123")

        # 2. Non-dict JSON claims and boolean exp rejected without 500
        saved_secret = tools.MEDTRUST_JWT_SECRET
        tools.MEDTRUST_JWT_SECRET = "batch3-jwt-secret"
        try:
            hdr = base64.urlsafe_b64encode(json.dumps({"alg": "HS256"}).encode()).decode().rstrip("=")
            arr_pay = base64.urlsafe_b64encode(b'["not","a","dict"]').decode().rstrip("=")
            sig = hmac.new(tools.MEDTRUST_JWT_SECRET.encode(), f"{hdr}.{arr_pay}".encode("ascii"), hashlib.sha256).digest()
            arr_tok = f"{hdr}.{arr_pay}.{base64.urlsafe_b64encode(sig).decode().rstrip('=')}"
            with self.assertRaises(tools.PermissionError):
                tools.extract_jwt_claims(arr_tok)

            bad_exp_tok = _make_jwt(tools.MEDTRUST_JWT_SECRET, {"role": "doctor", "exp": True})
            with self.assertRaises(tools.PermissionError):
                tools.extract_jwt_claims(bad_exp_tok)
        finally:
            tools.MEDTRUST_JWT_SECRET = saved_secret

        # 3. _evaluate_gateway_session_response enforces must_change_pwd and DISABLED
        resp_pwd = MagicMock()
        resp_pwd.status_code = 200
        resp_pwd.json.return_value = {"code": 200, "data": {"must_change_pwd": True, "status": "NORMAL"}}
        ok, code, _ = tools._evaluate_gateway_session_response(resp_pwd)
        self.assertFalse(ok)
        self.assertEqual(code, 403)

        resp_dis = MagicMock()
        resp_dis.status_code = 200
        resp_dis.json.return_value = {"code": 200, "data": {"must_change_pwd": False, "status": "DISABLED"}}
        ok2, code2, _ = tools._evaluate_gateway_session_response(resp_dis)
        self.assertFalse(ok2)
        self.assertEqual(code2, 403)

        # 4. sanitize_agent_output masks JSON passwords & sk- keys
        masked = agent_module.sanitize_agent_output('{"password": "MySecret999"} api=sk-testapikey1234567890abcdef')
        self.assertNotIn("MySecret999", masked)
        self.assertIn("********", masked)
        self.assertNotIn("sk-testapikey1234567890abcdef", masked)
        self.assertIn("[API_KEY_MASKED]", masked)


class TestBatch3_TamperToolHardening(unittest.TestCase):
    def test_tamper_flow_import_safe_and_production_blocked_and_snapshot_rollback(self):
        repo_root = Path(__file__).resolve().parent.parent
        tamper_dir = str(repo_root / "tamper_tool")
        if tamper_dir not in sys.path:
            sys.path.insert(0, tamper_dir)

        import test_tamper_flow  # noqa: E402
        self.assertTrue(callable(getattr(test_tamper_flow, "run_tamper_flow_demo", None)))

        import server as tamper_server  # noqa: E402
        importlib.reload(tamper_server)

        with patch.dict(os.environ, {"APP_ENV": "production"}):
            client = tamper_server.app.test_client()
            resp = client.get("/api/records", headers={"X-Tamper-Token": tamper_server.TAMPER_SESSION_TOKEN})
            self.assertEqual(resp.status_code, 403)

        with tempfile.TemporaryDirectory() as tmp:
            snap_file = os.path.join(tmp, ".tamper_snapshots.json")
            with patch.object(tamper_server, "SNAPSHOT_FILE", snap_file):
                fake_cur = MagicMock()
                fake_cur.fetchone.return_value = {
                    col: f"orig_{col}" for col in tamper_server.SNAPSHOT_FIELDS
                }
                tamper_server._capture_snapshot_if_absent(fake_cur, 1)
                # Second capture must NOT overwrite original snapshot
                fake_cur.fetchone.return_value = {col: "tampered" for col in tamper_server.SNAPSHOT_FIELDS}
                tamper_server._capture_snapshot_if_absent(fake_cur, 1)
                snaps = tamper_server._load_snapshots()
                self.assertEqual(snaps["1"]["diagnosis"], "orig_diagnosis")


if __name__ == "__main__":
    unittest.main()
