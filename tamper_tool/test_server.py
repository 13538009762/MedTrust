import hashlib
import json
import unittest
from unittest.mock import MagicMock, patch

import server


class TestTamperServerSecurity(unittest.TestCase):
    def setUp(self):
        server.app.config["TESTING"] = True
        self.client = server.app.test_client()

    def test_get_records_requires_session_token(self):
        resp_missing = self.client.get("/api/records")
        self.assertEqual(resp_missing.status_code, 403, "/api/records without token must return 403")
        resp_bad = self.client.get("/api/records", headers={"X-Tamper-Token": "wrong-token"})
        self.assertEqual(resp_bad.status_code, 403, "/api/records with invalid token must return 403")

        mock_cur = MagicMock()
        mock_cur.fetchall.return_value = []
        mock_conn = MagicMock()
        mock_conn.cursor.return_value.__enter__.return_value = mock_cur
        with patch.object(server, "get_db", return_value=mock_conn):
            resp_ok = self.client.get("/api/records", headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN})
            self.assertEqual(resp_ok.status_code, 200)
            self.assertEqual(resp_ok.get_json(), [])
            sql_executed = mock_cur.execute.call_args[0][0]
            self.assertIn("LIMIT 200", sql_executed)
            self.assertNotIn("LEFT JOIN medical_files", sql_executed)
            self.assertIn("LOWER(f.file_name) LIKE '%.pdf'", sql_executed)
            mock_conn.close.assert_called_once()

    def test_mutating_endpoints_require_session_token(self):
        for path, body in (
            ("/api/attack", None),
            ("/api/rollback", None),
            ("/api/custom_tamper", {"id": 1, "field": "diagnosis", "value": "x"}),
        ):
            resp = self.client.post(path, json=body)
            self.assertEqual(resp.status_code, 403, f"{path} without token must return 403")
            resp_bad = self.client.post(path, json=body, headers={"X-Tamper-Token": "wrong"})
            self.assertEqual(resp_bad.status_code, 403, f"{path} with wrong token must return 403")

    def test_index_renders_xss_escaping_and_security_headers(self):
        resp = self.client.get("/")
        self.assertEqual(resp.status_code, 200)
        self.assertEqual(resp.headers.get("X-Content-Type-Options"), "nosniff")
        self.assertEqual(resp.headers.get("X-Frame-Options"), "SAMEORIGIN")
        html = resp.get_data(as_text=True)
        self.assertIn("function escapeHtml", html)
        self.assertIn("escapeHtml(r.etiology", html)
        self.assertIn("X-Tamper-Token", html)

    def test_compute_hash_matches_go_json_html_escaping(self):
        rec = {
            "record_no": "REC-TEST-01",
            "treatment_plan": "每日<5g & 监测",
        }
        got = server.compute_hash(rec, "fh123")
        expected_raw = (
            '{"record_no":"REC-TEST-01","data_type":"","encounter_type":"","department_name":"",'
            '"onset_time":"","duration":"","symptoms":"","etiology":"","treatment_plan":"每日\\u003c5g \\u0026 监测",'
            '"diagnosis":"","chief_complaint":"","present_illness":"","vital_signs":"",'
            '"initial_diagnosis":"","diagnostic_basis":"","exam_items":"","exam_reason":"","exam_result":"",'
            '"file_hash":"fh123"}'
        )
        expected = hashlib.sha256(expected_raw.encode("utf-8")).hexdigest()
        self.assertEqual(got, expected)

    def test_dns_rebinding_host_and_origin_rejected_with_403(self):
        resp_bad_host = self.client.get(
            "/api/records",
            headers={"Host": "evil.attacker.com:8090", "X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
        )
        self.assertEqual(resp_bad_host.status_code, 403, "untrusted Host must be rejected with 403")

        resp_bad_origin = self.client.post(
            "/api/attack",
            headers={"Origin": "http://evil.attacker.com", "X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
        )
        self.assertEqual(resp_bad_origin.status_code, 403, "untrusted Origin must be rejected with 403")

    def test_tamper_cli_production_guard_no_or_id_1_and_html_escaped_hash(self):
        import os
        import inspect
        import tamper_cli

        rec = {"record_no": "REC-CLI-01", "treatment_plan": "每日<5g & 监测"}
        self.assertEqual(
            tamper_cli.compute_hash(rec, "fh123"),
            server.compute_hash(rec, "fh123"),
            "tamper_cli.compute_hash must match Go/server HTML-escaped JSON hash",
        )
        src = inspect.getsource(tamper_cli)
        self.assertNotIn("OR id = 1", src, "tamper_cli must not use dangerous OR id = 1 fallback")
        with patch.dict(os.environ, {"APP_ENV": "production"}):
            with self.assertRaises(SystemExit):
                tamper_cli.main()


if __name__ == "__main__":
    unittest.main()
