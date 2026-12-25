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

    def test_compute_hash_v2_matches_go_json_and_sorted_attachments(self):
        rec = {
            "record_no": " REC-V2-01 ",
            "patient_id": 10,
            "doctor_id": 2,
            "hospital_id": 1,
            "data_type": "EMR",
            "title": "测试\r\n标题",
            "encounter_type": "OUTPATIENT",
            "department_name": "心内科",
            "onset_time": "2025-05-01",
            "duration": "1周",
            "symptoms": "胸闷",
            "etiology": "劳累",
            "treatment_plan": "每日<5g & 监测",
            "diagnosis": "待查",
            "chief_complaint": "主诉",
            "present_illness": "现病史",
            "vital_signs": "BP 120/80",
            "initial_diagnosis": "初诊",
            "diagnostic_basis": "依据",
            "need_exam": True,
            "exam_items": "ECG",
            "exam_reason": "排查",
            "exam_result": "正常",
            "exam_doctor": "王技师",
            "exam_time": "2025-05-01 10:00",
            "created_at": "2025-05-01 09:00:00",
        }
        files = [
            {"file_hash": " h2 ", "ipfs_cid": "Qm2", "file_name": "b.pdf"},
            {"file_hash": "h1", "ipfs_cid": " Qm1 ", "file_name": "a.pdf"},
        ]
        got = server.compute_hash_v2(rec, " fh_main ", files)
        expected_raw = (
            '{"v":2,"record_no":"REC-V2-01","patient_id":10,"doctor_id":2,"hospital_id":1,'
            '"data_type":"EMR","title":"测试\\n标题","encounter_type":"OUTPATIENT","department_name":"心内科",'
            '"onset_time":"2025-05-01","duration":"1周","symptoms":"胸闷","etiology":"劳累",'
            '"treatment_plan":"每日\\u003c5g \\u0026 监测","diagnosis":"待查","chief_complaint":"主诉",'
            '"present_illness":"现病史","vital_signs":"BP 120/80","initial_diagnosis":"初诊",'
            '"diagnostic_basis":"依据","need_exam":true,"exam_items":"ECG","exam_reason":"排查",'
            '"exam_result":"正常","exam_doctor":"王技师","exam_time":"2025-05-01 10:00",'
            '"created_at":"2025-05-01T09:00:00Z","file_hash":"fh_main",'
            '"attachment_hashes":["h1|Qm1|a.pdf","h2|Qm2|b.pdf"]}'
        )
        expected = hashlib.sha256(expected_raw.encode("utf-8")).hexdigest()
        self.assertEqual(got, expected)

    def test_rollback_without_snapshot_returns_400_instead_of_overwriting(self):
        mock_cur = MagicMock()
        mock_cur.fetchone.return_value = {"id": 999, "record_no": "REC-REAL-999"}
        mock_conn = MagicMock()
        mock_conn.cursor.return_value.__enter__.return_value = mock_cur
        with patch.object(server, "get_db", return_value=mock_conn), patch.object(
            server, "_get_snapshot", return_value=None
        ):
            resp = self.client.post(
                "/api/rollback",
                json={"id": 999},
                headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
            )
            self.assertEqual(resp.status_code, 400)
            payload = resp.get_json()
            self.assertEqual(payload.get("ok"), False)
            self.assertIn("原始快照", payload.get("message", ""))
            # Ensure no UPDATE executed when snapshot is missing
            for call in mock_cur.execute.call_args_list:
                self.assertNotIn("UPDATE medical_records", call[0][0])

    def test_index_has_no_hardcoded_record_options(self):
        resp = self.client.get("/")
        self.assertEqual(resp.status_code, 200)
        html = resp.get_data(as_text=True)
        self.assertNotIn("ID: 1 (REC202609001 - 张三 门诊病历)", html)
        self.assertIn(server.DB_TARGET_LABEL, html)

    def test_records_returns_503_json_on_db_error(self):
        with patch.object(server, "get_db", side_effect=RuntimeError("conn refused")):
            resp = self.client.get("/api/records", headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN})
            self.assertEqual(resp.status_code, 503)
            payload = resp.get_json()
            self.assertEqual(payload.get("code"), 503)
            self.assertIn("连接 MySQL", payload.get("message", ""))
            self.assertNotIn("conn refused", payload.get("message", ""))

    def test_records_includes_live_metadata_and_attack_accepts_id(self):
        mock_cur = MagicMock()
        mock_cur.fetchall.side_effect = [
            [{"id": 7, "record_no": "REC-LIVE-7", "patient_name": "测试患者", "etiology": "e", "treatment_plan": "p", "diagnosis": "d"}],
            [],
        ]
        mock_conn = MagicMock()
        mock_conn.cursor.return_value.__enter__.return_value = mock_cur
        with patch.object(server, "get_db", return_value=mock_conn), patch.object(
            server, "_load_snapshots", return_value={"7": {"diagnosis": "d"}}
        ), patch.object(
            server, "load_chain_hash_with_source", return_value=("", "none")
        ):
            resp = self.client.get("/api/records", headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN})
            self.assertEqual(resp.status_code, 200)
            rows = resp.get_json()
            self.assertEqual(len(rows), 1)
            self.assertTrue(rows[0]["has_snapshot"])
            self.assertEqual(rows[0]["hash_source"], "none")
            self.assertFalse(rows[0]["is_tampered"])

        attack_cur = MagicMock()
        attack_cur.fetchone.return_value = {"id": 7, "record_no": "REC-LIVE-7"}
        attack_conn = MagicMock()
        attack_conn.cursor.return_value.__enter__.return_value = attack_cur
        with patch.object(server, "get_db", return_value=attack_conn), patch.object(
            server, "_capture_snapshot_if_absent"
        ) as mock_snap:
            resp = self.client.post(
                "/api/attack",
                json={"id": 7},
                headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
            )
            self.assertEqual(resp.status_code, 200)
            self.assertEqual(resp.get_json().get("target_id"), 7)
            mock_snap.assert_called_once()

    def test_status_endpoint_requires_token_and_reports_db_state(self):
        self.assertEqual(self.client.get("/api/status").status_code, 403)
        mock_cur = MagicMock()
        mock_cur.fetchone.return_value = (12,)
        mock_conn = MagicMock()
        mock_conn.cursor.return_value.__enter__.return_value = mock_cur
        with patch.object(server, "get_db", return_value=mock_conn), patch.object(
            server, "_load_snapshots", return_value={"1": {}}
        ):
            resp = self.client.get("/api/status", headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN})
            self.assertEqual(resp.status_code, 200)
            data = resp.get_json()
            self.assertTrue(data["connected"])
            self.assertEqual(data["total_records"], 12)
            self.assertEqual(data["snapshot_count"], 1)

    def test_build_db_config_prefers_db_dsn_over_dotenv_mysql_port(self):
        import os

        def fake_dotenv(_path):
            os.environ.setdefault("DB_DSN", "appuser:secret@tcp(127.0.0.1:3306)/medtrust?charset=utf8mb4")
            os.environ.setdefault("MYSQL_PORT", "3307")
            os.environ.setdefault("MYSQL_ROOT_PASSWORD", "dockerpwd")

        with patch.dict(os.environ, {}, clear=True), patch.object(server, "_load_dotenv_defaults", side_effect=fake_dotenv):
            cfg = server._build_db_config()
            self.assertEqual(cfg["port"], 3306)
            self.assertEqual(cfg["user"], "appuser")
            self.assertEqual(cfg["password"], "secret")
            self.assertEqual(cfg["database"], "medtrust")

        # 显式传入的进程环境变量仍优先于 DB_DSN
        with patch.dict(os.environ, {"MYSQL_PORT": "3308"}, clear=True), patch.object(server, "_load_dotenv_defaults", side_effect=fake_dotenv):
            cfg = server._build_db_config()
            self.assertEqual(cfg["port"], 3308)

    def test_format_rfc3339_utc_converts_naive_datetime_from_local_tz(self):
        import datetime as dt

        local_dt = dt.datetime(2026, 9, 1, 10, 30, 0)
        expected = local_dt.astimezone(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
        self.assertEqual(server._format_rfc3339_utc(local_dt), expected)

    def test_rollback_preserves_snapshot_on_db_failure_and_validates_id(self):
        import os
        import tempfile

        resp_bad_id = self.client.post(
            "/api/rollback",
            json={"id": 0},
            headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
        )
        self.assertEqual(resp_bad_id.status_code, 400)

        with tempfile.TemporaryDirectory() as tmp:
            snap_file = os.path.join(tmp, ".tamper_snapshots.json")
            with open(snap_file, "w", encoding="utf-8") as f:
                json.dump({"5": {col: f"orig_{col}" for col in server.SNAPSHOT_FIELDS}}, f)

            fail_cur = MagicMock()
            fail_cur.fetchone.return_value = {"id": 5, "record_no": "REC-5"}
            fail_cur.execute.side_effect = [None, RuntimeError("mysql timeout")]
            fail_conn = MagicMock()
            fail_conn.cursor.return_value.__enter__.return_value = fail_cur
            with patch.object(server, "SNAPSHOT_FILE", snap_file), patch.object(server, "get_db", return_value=fail_conn):
                resp_fail = self.client.post(
                    "/api/rollback",
                    json={"id": 5},
                    headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
                )
                self.assertEqual(resp_fail.status_code, 503)
                self.assertNotIn("mysql timeout", resp_fail.get_json().get("message", ""))
                self.assertIn("5", server._load_snapshots(), "snapshot must be preserved when UPDATE fails")

            ok_cur = MagicMock()
            ok_cur.fetchone.return_value = {"id": 5, "record_no": "REC-5"}
            ok_conn = MagicMock()
            ok_conn.cursor.return_value.__enter__.return_value = ok_cur
            with patch.object(server, "SNAPSHOT_FILE", snap_file), patch.object(server, "get_db", return_value=ok_conn):
                resp_ok = self.client.post(
                    "/api/rollback",
                    json={"id": 5},
                    headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
                )
                self.assertEqual(resp_ok.status_code, 200)
                self.assertNotIn("5", server._load_snapshots(), "snapshot must be deleted after successful UPDATE")

    def test_custom_tamper_handles_non_json_and_db_errors(self):
        resp_non_json = self.client.post(
            "/api/custom_tamper",
            data="not json",
            content_type="text/plain",
            headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
        )
        self.assertEqual(resp_non_json.status_code, 400)
        self.assertIsNotNone(resp_non_json.get_json())

        with patch.object(server, "get_db", side_effect=RuntimeError("db down")):
            resp_err = self.client.post(
                "/api/custom_tamper",
                json={"id": 1, "field": "diagnosis", "value": "x"},
                headers={"X-Tamper-Token": server.TAMPER_SESSION_TOKEN},
            )
            self.assertEqual(resp_err.status_code, 503)
            self.assertNotIn("db down", resp_err.get_json().get("message", ""))

    def test_index_offline_icons_frontend_url_and_tamper_cli_reuse(self):
        import tamper_cli

        with patch.object(server, "FRONTEND_URL", "http://192.168.1.50:5173"):
            resp = self.client.get("/")
        self.assertEqual(resp.status_code, 200)
        html = resp.get_data(as_text=True)
        self.assertNotIn("cdnjs.cloudflare.com", html)
        self.assertIn("http://192.168.1.50:5173", html)
        self.assertIn("isMutating", html)
        self.assertIs(tamper_cli.compute_hash_v2, server.compute_hash_v2)
        self.assertIs(tamper_cli.DB_CONFIG, server.DB_CONFIG)

        mock_cur = MagicMock()
        mock_cur.fetchone.return_value = {"id": 8, "record_no": "REC-8"}
        mock_conn = MagicMock()
        mock_conn.cursor.return_value.__enter__.return_value = mock_cur
        with patch.object(tamper_cli, "get_db", return_value=mock_conn), patch.object(
            tamper_cli, "_get_snapshot", return_value=None
        ):
            with self.assertRaises(SystemExit):
                tamper_cli.do_rollback(8)

    def test_compute_hash_v2_matches_cross_language_golden_vectors(self):
        import datetime as dt
        from pathlib import Path

        vec_path = Path(__file__).resolve().parent.parent / "tests" / "golden" / "record_hash_v2_vectors.json"
        vectors = json.loads(vec_path.read_text(encoding="utf-8"))
        self.assertGreaterEqual(len(vectors), 5)

        for vec in vectors:
            with self.subTest(vector=vec["name"]):
                got = server.compute_hash_v2(vec["record"], vec["primary_file_hash"], vec["files"])
                self.assertEqual(got, vec["expected_hash"])

                created_raw = vec["record"].get("created_at") or ""
                if created_raw:
                    rec_dt = dict(vec["record"])
                    iso = created_raw[:-1] + "+00:00" if created_raw.endswith("Z") else created_raw
                    rec_dt["created_at"] = dt.datetime.fromisoformat(iso)
                    self.assertEqual(
                        server.compute_hash_v2(rec_dt, vec["primary_file_hash"], vec["files"]),
                        vec["expected_hash"],
                    )


if __name__ == "__main__":
    unittest.main()
