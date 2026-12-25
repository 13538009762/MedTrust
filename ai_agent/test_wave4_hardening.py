# -*- coding: utf-8 -*-
"""Wave 4 回归测试：会话实时一致性拦截、多工具调用、SOAP 白名单扩展、三态验真文案与 ID 提取防误判"""
import base64
import hashlib
import hmac
import json
import time
import unittest
from unittest.mock import MagicMock, patch
import requests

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


class TestWave4_AIAgentHardening(unittest.TestCase):
    def _mock_profile_resp(self, profile: dict, status_code: int = 200):
        resp = MagicMock(status_code=status_code)
        resp.json.return_value = {"code": status_code, "data": profile}
        return resp

    def test_gateway_session_checks_role_hospital_tech_and_hospital_status(self):
        # 1. role 变更 -> 401
        r_role = self._mock_profile_resp({"role": "patient", "username": "u1", "user_no": "P001", "hospital_id": 1, "hospital_status": 1})
        ok, code, _ = tools._evaluate_gateway_session_response(r_role, expected_claims={"role": "doctor", "hospital_id": 1})
        self.assertFalse(ok)
        self.assertEqual(code, 401)

        # 2. hospital_id 变更 -> 401
        r_hosp = self._mock_profile_resp({"role": "doctor", "username": "doc1", "user_no": "D001", "hospital_id": 2, "hospital_status": 1})
        ok, code, _ = tools._evaluate_gateway_session_response(r_hosp, expected_claims={"role": "doctor", "hospital_id": 1})
        self.assertFalse(ok)
        self.assertEqual(code, 401)

        # 3. tech_* 账号（即使 role=doctor）-> 403
        r_tech = self._mock_profile_resp({"role": "doctor", "username": "tech_lab", "user_no": "TECH001", "hospital_id": 1, "hospital_status": 1})
        ok, code, _ = tools._evaluate_gateway_session_response(r_tech, expected_claims={"role": "doctor", "hospital_id": 1})
        self.assertFalse(ok)
        self.assertEqual(code, 403)

        # 4. hospital_status == 0 -> 403
        r_hdis = self._mock_profile_resp({"role": "doctor", "username": "doc1", "user_no": "D001", "hospital_id": 1, "hospital_status": 0})
        ok, code, _ = tools._evaluate_gateway_session_response(r_hdis, expected_claims={"role": "doctor", "hospital_id": 1})
        self.assertFalse(ok)
        self.assertEqual(code, 403)

        # 5. 一致正常账号 -> True, 200
        r_ok = self._mock_profile_resp({"role": "doctor", "username": "doc1", "user_no": "D001", "hospital_id": 1, "hospital_status": 1})
        ok, code, _ = tools._evaluate_gateway_session_response(r_ok, expected_claims={"role": "doctor", "hospital_id": 1})
        self.assertTrue(ok)
        self.assertEqual(code, 200)

    def test_multi_tool_calls_executes_both_and_falls_back_cleanly(self):
        saved_secret = tools.MEDTRUST_JWT_SECRET
        tools.MEDTRUST_JWT_SECRET = "wave4-multi-tool-secret"
        try:
            doc_tok = _make_jwt(tools.MEDTRUST_JWT_SECRET, {"role": "doctor", "user_id": 5, "username": "doc_li", "hospital_id": 1})
            ag = agent_module.MedTrustAgent()

            round1_resp = MagicMock(status_code=200)
            round1_resp.json.return_value = {
                "choices": [{
                    "message": {
                        "role": "assistant",
                        "content": "",
                        "tool_calls": [
                            {
                                "id": "call_1",
                                "type": "function",
                                "function": {"name": "search_medical_records", "arguments": '{"keyword":"张三"}'},
                            },
                            {
                                "id": "call_2",
                                "type": "function",
                                "function": {"name": "verify_record_integrity", "arguments": '{"record_id":12}'},
                            },
                        ],
                    }
                }]
            }
            round2_resp = MagicMock(status_code=200)
            round2_resp.json.return_value = {
                "choices": [{
                    "message": {
                        "role": "assistant",
                        "content": "已完成病历检索与完整性核验。\n> 安全提示：以上结果经由 MedTrust Go 统一安全网关鉴权、脱敏并返回，仅作辅助查阅参考，不构成临床诊断或处方建议。",
                    }
                }]
            }

            with patch.object(agent_module, "_LLM_API_KEY", "test-key"), \
                 patch.object(agent_module, "_LLM_API_URL", "https://api.deepseek.com"), \
                 patch.object(agent_module, "_LLM_MODEL", "deepseek-flash"), \
                 patch.object(tools.ControlledMedicalTools, "query_patient_records", return_value={"code": 200, "data": [{"record_no": "REC1", "diagnosis": "正常"}]}), \
                 patch.object(tools.ControlledMedicalTools, "verify_record_integrity", return_value={"code": 200, "data": {"record_no": "REC1", "verified": True, "is_tampered": False}}), \
                 patch("requests.post", side_effect=[round1_resp, round2_resp]) as mock_post:
                res = ag.run("查张三病历并核验12号", doc_tok, session_verified=True)

            self.assertEqual(mock_post.call_count, 2)
            r2_msgs = mock_post.call_args_list[1].kwargs["json"]["messages"]
            tool_msgs = [m for m in r2_msgs if m.get("role") == "tool"]
            self.assertEqual(len(tool_msgs), 2)
            self.assertEqual({m["tool_call_id"] for m in tool_msgs}, {"call_1", "call_2"})
            self.assertEqual(res["tool_status"], "EXECUTED")

            # Round 2 失败时干净降级（不抛异常，不泄露裸 JSON）
            with patch.object(agent_module, "_LLM_API_KEY", "test-key"), \
                 patch.object(agent_module, "_LLM_API_URL", "https://api.deepseek.com"), \
                 patch.object(agent_module, "_LLM_MODEL", "deepseek-flash"), \
                 patch.object(tools.ControlledMedicalTools, "query_patient_records", return_value={"code": 200, "data": [{"record_no": "REC1", "diagnosis": "随访"}]}), \
                 patch.object(tools.ControlledMedicalTools, "verify_record_integrity", return_value={"code": 200, "data": {"record_no": "REC1", "verified": False, "is_tampered": False}}), \
                 patch("requests.post", side_effect=[round1_resp, requests.exceptions.Timeout("round2 timeout"), requests.exceptions.Timeout("round2 timeout")]):
                fb = ag.run("查张三病历并核验12号", doc_tok, session_verified=True)
            self.assertEqual(fb["tool_status"], "EXECUTED")
            self.assertIn("UNVERIFIED", fb["reply"])
        finally:
            tools.MEDTRUST_JWT_SECRET = saved_secret

    def test_soap_whitelist_and_clue_formatting(self):
        raw = {
            "patient_name": "张三",
            "authorized_record_count": 2,
            "analysis_summary": "客观历史病程汇总",
            "soap_summary": {"subjective": "咳嗽", "objective": "体温37.2", "assessment": "既往急性上感", "plan": "随访观察"},
            "hidden_allergy_clues": [
                {"clue_type": "药物过敏", "content": "青霉素皮疹", "source_record_no": "REC20250501001", "source_hospital": "第一医院"},
                {"clue_type": "越权处方", "content": "建议服用阿莫西林胶囊 500mg tid", "source_record_no": "REC20250501002"},
            ],
            "semantic_contradictions": [
                {"contradiction_type": "过敏史差异", "description": "两院记载不一致", "verification_advice": "当面核实", "involved_records": ["REC20250501001"]},
            ],
            "clinical_warnings": ["注意核实青霉素皮试史", "建议静滴头孢曲松钠 2g"],
            "excluded_tampered_records": ["REC_BAD_01"],
            "recommended_treatment": {"treatment_plan_text": "既往保守观察", "suggested_orders": ["复查血常规"]},
        }
        proj = agent_module._project_tool_data_whitelist("summarize_patient_soap", raw)
        self.assertEqual(len(proj["hidden_allergy_clues"]), 1)
        self.assertEqual(len(proj["semantic_contradictions"]), 1)
        self.assertEqual(len(proj["clinical_warnings"]), 1)
        self.assertEqual(proj["excluded_tampered_records"], ["REC_BAD_01"])
        formatted = agent_module._format_clue_item(proj["hidden_allergy_clues"][0])
        self.assertIn("药物过敏：青霉素皮疹", formatted)
        self.assertIn("REC20250501001", formatted)

    def test_verify_verdict_three_states_and_id_extraction(self):
        self.assertIn("PASS", agent_module._format_verify_verdict_md({"verified": True, "is_tampered": False}))
        self.assertIn("ALERT", agent_module._format_verify_verdict_md({"verified": False, "is_tampered": True}))
        self.assertIn("UNVERIFIED", agent_module._format_verify_verdict_md({"verified": False, "is_tampered": False}))
        self.assertIn("PASS", agent_module._format_verify_verdict_plain({"verified": True, "is_tampered": False}))
        self.assertIn("ALERT", agent_module._format_verify_verdict_plain({"verified": False, "is_tampered": True}))
        self.assertIn("UNVERIFIED", agent_module._format_verify_verdict_plain({"verified": False, "is_tampered": False}))

        # 不得把 REC20250501001 或 2026年 误解析为整数 ID
        self.assertEqual(agent_module._extract_target_int_id("核验病历 REC20250501001 的完整性", r'(?:病历|record)\s*(?:id|ID|#|:|：)?\s*(\d{1,9})(?![A-Za-z0-9])'), 0)
        self.assertEqual(agent_module._extract_target_int_id("生成 2026年 的 SOAP 摘要", r'(?:患者|patient)\s*(?:id|ID|#|:|：)?\s*(\d{1,9})(?![A-Za-z0-9])'), 0)
        self.assertEqual(agent_module._extract_target_int_id("生成2026年患者 7 的 SOAP 摘要", r'(?:患者|patient)\s*(?:id|ID|#|:|：)?\s*(\d{1,9})(?![A-Za-z0-9])'), 7)


if __name__ == "__main__":
    unittest.main()
