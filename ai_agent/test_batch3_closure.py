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

    def test_deepseek_request_payload_defaults_and_non_thinking_mode(self):
        with patch.object(agent_module, "_LLM_API_URL", "https://api.deepseek.com"), \
             patch.object(agent_module, "_LLM_MODEL", "deepseek-flash"), \
             patch.object(agent_module, "_LLM_THINKING", "enabled"), \
             patch.object(agent_module, "_LLM_REASONING_EFFORT", "high"):
            url, _, payload = agent_module._build_llm_request("查询患者病历")
            self.assertEqual(url, "https://api.deepseek.com/chat/completions")
            self.assertEqual(payload["model"], "deepseek-flash")
            self.assertEqual(payload["thinking"], {"type": "enabled"})
            self.assertEqual(payload["reasoning_effort"], "high")
            self.assertIs(payload["stream"], False)
            self.assertEqual(payload["max_tokens"], 4096)
            self.assertNotIn("temperature", payload)

        with patch.object(agent_module, "_LLM_API_URL", "https://api.deepseek.com"), \
             patch.object(agent_module, "_LLM_MODEL", "deepseek-flash"), \
             patch.object(agent_module, "_LLM_THINKING", "disabled"), \
             patch.object(agent_module, "_LLM_REASONING_EFFORT", "high"):
            _, _, payload = agent_module._build_llm_request("查询患者病历")
            self.assertEqual(payload["thinking"], {"type": "disabled"})
            self.assertNotIn("reasoning_effort", payload)
            self.assertEqual(payload["temperature"], 0.2)

    def test_system_prompt_and_two_round_deepseek_synthesis_and_fallback(self):
        # 1. System prompt includes role context and unified Markdown / non-diagnostic constraints
        _, _, req_payload = agent_module._build_llm_request("查询患者张三的病历", user_role="doctor", user_name="李建国")
        sys_prompt = req_payload["messages"][0]["content"]
        self.assertIn("执业医生", sys_prompt)
        self.assertIn("李建国", sys_prompt)
        self.assertIn("Markdown", sys_prompt)
        self.assertIn("严禁直接输出原始 JSON", sys_prompt)
        self.assertIn("> 安全提示：以上结果经由 MedTrust Go 统一安全网关鉴权", sys_prompt)

        # 2. Two-round function calling preserves reasoning_content, sanitizes tool payload, sets tool_choice='none'
        saved_secret = tools.MEDTRUST_JWT_SECRET
        tools.MEDTRUST_JWT_SECRET = "batch3-two-round-secret"
        try:
            doc_tok = _make_jwt(tools.MEDTRUST_JWT_SECRET, {"role": "doctor", "user_id": 5, "username": "doc_li"})
            ag = agent_module.MedTrustAgent()

            round1_resp = MagicMock(status_code=200)
            round1_resp.json.return_value = {
                "choices": [{
                    "message": {
                        "role": "assistant",
                        "content": "",
                        "reasoning_content": "需要检索患者张三的病历记录。",
                        "tool_calls": [{
                            "id": "call_ds_01",
                            "type": "function",
                            "function": {"name": "search_medical_records", "arguments": '{"keyword":"张三"}'},
                        }],
                    }
                }]
            }
            round2_resp = MagicMock(status_code=200)
            round2_resp.json.return_value = {
                "choices": [{
                    "message": {
                        "role": "assistant",
                        "content": "【病历检索概览】\n共找到 2 条病历（已授权 1 条，未授权掩码 1 条）。\n安全提示：以上结果经由 MedTrust Go 统一安全网关鉴权、脱敏并返回，仅作辅助查阅参考，不构成临床诊断或处方建议。",
                    }
                }]
            }
            sample_records = {
                "code": 200,
                "data": [
                    {
                        "id": 975,
                        "record_no": "ENC20261201146a9326",
                        "patient_name": "张三",
                        "data_type": "EMR",
                        "diagnosis": "窦性心动过速 手机13812345678",
                        "hospital_name": "第一人民医院",
                        "department_name": "心内科",
                        "doctor_name": "李建国",
                        "has_access": True,
                        "access_type": "HOSPITAL",
                        "created_at": "2026-12-01T16:49:01.699+08:00",
                        "fabric_tx_id": "40c734ea6e2e9bf33280eb7c0114f6ec02a7a81f5bfb9bb4e750cd4f69b4eee8",
                        "block_height": 144,
                        "internal_debug_secret": "MUST_BE_STRIPPED",
                    },
                    {
                        "id": 145,
                        "record_no": "REC20250503003",
                        "patient_name": "张三",
                        "data_type": "EMR",
                        "diagnosis": "【受控访问限制·未授权掩码】",
                        "hospital_name": "省立中心医院",
                        "department_name": "急诊科",
                        "doctor_name": "陈建明",
                        "has_access": False,
                        "access_type": "UNAUTHORIZED",
                        "created_at": "2026-10-14T11:19:14.026+08:00",
                        "fabric_tx_id": "2476d60a8b34aa02c196afcbed0079660ffae481756b273a49cc521442c76cec",
                        "block_height": 104,
                    },
                ],
            }

            with patch.object(agent_module, "_LLM_API_KEY", "test-key"), \
                 patch.object(agent_module, "_LLM_API_URL", "https://api.deepseek.com"), \
                 patch.object(agent_module, "_LLM_MODEL", "deepseek-flash"), \
                 patch.object(tools.ControlledMedicalTools, "query_patient_records", return_value=sample_records), \
                 patch("requests.post", side_effect=[round1_resp, round2_resp]) as mock_post:
                res = ag.run("查询患者张三的病历", doc_tok, session_verified=True)

            self.assertEqual(mock_post.call_count, 2)
            r2_payload = mock_post.call_args_list[1].kwargs["json"]
            self.assertEqual(r2_payload["tool_choice"], "none")
            self.assertEqual(r2_payload["messages"][2]["reasoning_content"], "需要检索患者张三的病历记录。")
            self.assertEqual(r2_payload["messages"][3]["role"], "tool")
            self.assertEqual(r2_payload["messages"][3]["tool_call_id"], "call_ds_01")
            tool_content = r2_payload["messages"][3]["content"]
            self.assertNotIn("13812345678", tool_content)
            self.assertIn("138****5678", tool_content)
            self.assertNotIn("MUST_BE_STRIPPED", tool_content)
            self.assertEqual(res["tool_status"], "EXECUTED")
            self.assertIn("【病历检索概览】", res["reply"])

            # 3. Round 2 failure gracefully falls back to clean unified Markdown (no raw JSON)
            r2_fail = MagicMock(status_code=500)
            with patch.object(agent_module, "_LLM_API_KEY", "test-key"), \
                 patch.object(agent_module, "_LLM_API_URL", "https://api.deepseek.com"), \
                 patch.object(agent_module, "_LLM_MODEL", "deepseek-flash"), \
                 patch.object(tools.ControlledMedicalTools, "query_patient_records", return_value=sample_records), \
                 patch("requests.post", side_effect=[round1_resp, r2_fail, r2_fail]), \
                 patch("time.sleep"):
                fb_res = ag.run("查询患者张三的病历", doc_tok, session_verified=True)

            self.assertEqual(fb_res["tool_status"], "EXECUTED")
            self.assertIn("### 病历检索概览", fb_res["reply"])
            self.assertIn("#### 已授权可查阅病历", fb_res["reply"])
            self.assertIn("#### 外院未授权病历（已掩码保护）", fb_res["reply"])
            self.assertIn("| 流水号 | 就诊日期 |", fb_res["reply"])
            self.assertIn("窦性心动过速", fb_res["reply"])
            self.assertIn("> 安全提示：", fb_res["reply"])
            self.assertNotIn("fabric_tx_id", fb_res["reply"])
            self.assertIn("138****5678", fb_res["reply"])
            self.assertNotIn("13812345678", fb_res["reply"])

            # 4. Round 2 non-diagnostic post-guard blocks prescription leakage
            r2_bad = MagicMock(status_code=200)
            r2_bad.json.return_value = {
                "choices": [{"message": {"content": "建议服用阿司匹林肠溶片 100mg qd，为您开具以下处方。"}}]
            }
            blocked = agent_module._postprocess_synthesis_reply(r2_bad.json(), "search_medical_records", [])
            self.assertEqual(blocked["tool_status"], "INTERCEPTED")
            self.assertEqual(blocked["tool_called"], "BLOCKED_BY_SAFETY_POST_GUARD")
        finally:
            tools.MEDTRUST_JWT_SECRET = saved_secret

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
            with patch.object(agent_module, "_LLM_API_KEY", ""):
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
