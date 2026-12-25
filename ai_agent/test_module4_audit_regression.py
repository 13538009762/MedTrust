# -*- coding: utf-8 -*-
"""Module 4A 审计回归测试：规则降级后置守卫、字母数字病历号提取、域外误杀修复、Round 2 关闭思考与预算降级、401 透传、限流环境解析。"""
import base64
import hashlib
import hmac
import json
import os
import time
import unittest
from unittest.mock import MagicMock, patch

import agent as agent_module
import main as main_module
import tools


def _make_jwt(secret: str, claims: dict) -> str:
    payload_claims = dict(claims)
    if "exp" not in payload_claims:
        payload_claims["exp"] = int(time.time()) + 3600
    hdr = base64.urlsafe_b64encode(json.dumps({"alg": "HS256", "typ": "JWT"}).encode()).decode().rstrip("=")
    pay = base64.urlsafe_b64encode(json.dumps(payload_claims).encode()).decode().rstrip("=")
    sig = hmac.new(secret.encode("utf-8"), f"{hdr}.{pay}".encode("ascii"), hashlib.sha256).digest()
    return f"{hdr}.{pay}.{base64.urlsafe_b64encode(sig).decode().rstrip('=')}"


class TestModule4A_AuditRegression(unittest.TestCase):
    def setUp(self):
        self._saved_secret = tools.MEDTRUST_JWT_SECRET
        tools.MEDTRUST_JWT_SECRET = "module4a-audit-secret-2026"
        self.doc_tok = _make_jwt(tools.MEDTRUST_JWT_SECRET, {"role": "doctor", "user_id": 7, "username": "doc_m4"})
        self.agent = agent_module.MedTrustAgent()

    def tearDown(self):
        tools.MEDTRUST_JWT_SECRET = self._saved_secret

    def test_rule_fallback_runs_post_guard_and_splits_masked_records(self):
        evil_records = {
            "code": 200,
            "data": [
                {
                    "record_no": "REC20260720C01",
                    "patient_name": "张三",
                    "diagnosis": "建议服用阿莫西林胶囊 500mg tid",
                    "has_access": True,
                }
            ],
        }
        blocked_res = agent_module._format_intent_tool_result(
            "query_patient_records(keyword='张三')",
            "query_patient_records",
            evil_records,
            {"keyword": "张三"},
            [],
        )
        self.assertEqual(blocked_res["tool_status"], "INTERCEPTED")
        self.assertEqual(blocked_res["tool_called"], "BLOCKED_BY_SAFETY_POST_GUARD")
        self.assertIn("安全合规后置拦截", blocked_res["reply"])

        mixed_records = {
            "code": 200,
            "data": [
                {"record_no": "REC-AUTH-1", "patient_name": "张三", "diagnosis": "既往高血压", "has_access": True},
                {"record_no": "REC-MASK-2", "patient_name": "张三", "diagnosis": "【受控访问限制·未授权掩码】", "has_access": False},
            ],
        }
        ok_res = agent_module._format_intent_tool_result(
            "query_patient_records(keyword='张三')",
            "query_patient_records",
            mixed_records,
            {"keyword": "张三"},
            [],
        )
        self.assertEqual(ok_res["tool_status"], "EXECUTED")
        self.assertEqual(ok_res["tool_called"], "query_patient_records(keyword='张三')")
        self.assertIn("已授权可查阅病历", ok_res["reply"])
        self.assertIn("外院未授权病历（已掩码保护）", ok_res["reply"])

    def test_alphanumeric_record_no_extraction(self):
        with patch.object(agent_module, "_LLM_API_KEY", ""):
            for prompt, expected_kw in (
                ("调阅 REC20260720C01 的病历", "REC20260720C01"),
                ("查询ENC20261201146a9326病历记录", "ENC20261201146a9326"),
            ):
                early, action = agent_module._prepare_intent_action(prompt, prompt.lower(), "doctor", "doc_m4", [])
                self.assertIsNone(early, prompt)
                self.assertIsNotNone(action, prompt)
                self.assertEqual(action[2]["keyword"], expected_kw)

    def test_out_of_domain_math_does_not_block_medtrust_queries(self):
        self.assertFalse(agent_module._is_out_of_domain_query("帮我算一下张三有几条高风险审计记录"))
        self.assertFalse(agent_module._is_out_of_domain_query("计算一下本月病历总数"))
        self.assertTrue(agent_module._is_out_of_domain_query("帮我算一下 1+1 等于多少"))

    def test_round2_disables_thinking_and_skips_when_budget_exhausted(self):
        round1_payload = {
            "model": "deepseek-flash",
            "messages": [{"role": "system", "content": "s"}, {"role": "user", "content": "u"}],
        }
        assistant_msg = {"role": "assistant", "content": "", "tool_calls": [{"id": "c1", "type": "function", "function": {"name": "search_medical_records", "arguments": "{}"}}]}
        with patch.object(agent_module, "_LLM_THINKING", "enabled"), \
             patch.object(agent_module, "_LLM_REASONING_EFFORT", "high"):
            synth = agent_module._build_llm_synthesis_request(round1_payload, assistant_msg, "c1", "{}", "https://api.deepseek.com/chat/completions")
        self.assertEqual(synth["thinking"], {"type": "disabled"})
        self.assertNotIn("reasoning_effort", synth)
        self.assertEqual(synth["temperature"], 0.2)

        round1_resp = MagicMock(status_code=200)
        round1_resp.json.return_value = {"choices": [{"message": assistant_msg}]}
        # 时间预算耗尽时直接走本地 Markdown fallback，不发 Round 2 请求
        with patch.object(agent_module, "_LLM_API_KEY", "k"), \
             patch.object(agent_module, "_LLM_API_URL", "https://api.deepseek.com"), \
             patch.object(agent_module, "AI_AGENT_TOTAL_BUDGET_SECONDS", 1.0), \
             patch.object(tools.ControlledMedicalTools, "query_patient_records", return_value={"code": 200, "data": [{"record_no": "REC-1", "diagnosis": "随访", "has_access": True}]}), \
             patch("requests.post", return_value=round1_resp) as mock_post, \
             patch("time.monotonic", side_effect=[100.0, 100.1, 101.0]):
            res = self.agent.run("查询患者张三病历", self.doc_tok, session_verified=True)
        self.assertEqual(mock_post.call_count, 1)
        self.assertEqual(res["tool_status"], "EXECUTED")
        self.assertIn("### 病历检索概览", res["reply"])

    def test_mid_conversation_gateway_401_propagates_auth_rejected(self):
        # 1. 规则路径
        rule_res = agent_module._format_intent_tool_result(
            "query_patient_records(keyword='张三')",
            "query_patient_records",
            {"code": 401, "message": "令牌已被吊销"},
            {"keyword": "张三"},
            [],
        )
        self.assertEqual(rule_res["tool_status"], "AUTH_REJECTED")

        # 2. LLM 工具调用路径遇 401 短路返回 AUTH_REJECTED 且不发 Round 2
        assistant_msg = {"role": "assistant", "content": "", "tool_calls": [{"id": "c1", "type": "function", "function": {"name": "search_medical_records", "arguments": '{"keyword":"张三"}'}}]}
        round1_resp = MagicMock(status_code=200)
        round1_resp.json.return_value = {"choices": [{"message": assistant_msg}]}
        with patch.object(agent_module, "_LLM_API_KEY", "k"), \
             patch.object(agent_module, "_LLM_API_URL", "https://api.deepseek.com"), \
             patch.object(tools.ControlledMedicalTools, "query_patient_records", return_value={"code": 401, "message": "会话已失效"}), \
             patch("requests.post", return_value=round1_resp) as mock_post:
            llm_res = self.agent.run("查询患者张三病历", self.doc_tok, session_verified=True)
        self.assertEqual(mock_post.call_count, 1)
        self.assertEqual(llm_res["tool_status"], "AUTH_REJECTED")

    def test_parse_positive_int_env_and_jwt_auth_error_alias(self):
        with patch.dict(os.environ, {"TEST_RATE_VAR": ""}, clear=False):
            self.assertEqual(main_module._parse_positive_int_env("TEST_RATE_VAR", 30), 30)
        with patch.dict(os.environ, {"TEST_RATE_VAR": "invalid"}, clear=False):
            self.assertEqual(main_module._parse_positive_int_env("TEST_RATE_VAR", 30), 30)
        with patch.dict(os.environ, {"TEST_RATE_VAR": "0"}, clear=False):
            self.assertEqual(main_module._parse_positive_int_env("TEST_RATE_VAR", 30, minimum=1), 1)
        with patch.dict(os.environ, {"TEST_RATE_VAR": "45"}, clear=False):
            self.assertEqual(main_module._parse_positive_int_env("TEST_RATE_VAR", 30), 45)
        self.assertIs(tools.PermissionError, tools.JWTAuthError)
        self.assertNotIn("tool_query_medical_records", tools.__dict__)


if __name__ == "__main__":
    unittest.main()
