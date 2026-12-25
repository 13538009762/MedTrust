# -*- coding: utf-8 -*-
"""
MedTrust 区块链防篡改攻防演练控制台 (Web Console)
运行端口: 8090
通过直接绕过应用层 API 与网关，直连 MySQL 数据库执行恶意篡改，
用于向评委与用户生动演示：当黑客攻破数据库时，区块链是如何在被打开的一瞬间即时感知并阻断篡改的。
"""
from __future__ import annotations

import hmac
import logging
import os
import secrets
import sys
from datetime import datetime
from typing import Any, Dict, Optional, Tuple
from urllib.parse import urlparse

from flask import Flask, jsonify, render_template, request
import pymysql

import db as _db
import hash_compat as _hash_compat
from db import (
    SNAPSHOT_FIELDS,
    _load_dotenv_defaults,
    _parse_mysql_dsn,
    select_demo_target_row as _select_demo_target_row,
)
from hash_compat import (
    _LEDGER_HASH_CACHE,
    _LEDGER_HASH_CACHE_LOCK,
    _format_rfc3339_utc,
    _get_cached_ledger_hashes,
    _norm_crlf,
    _seed_clinical_hash,
    compute_hash,
    compute_hash_v2,
)
from seed_baselines import (
    BASELINE_CHAIN_HASHES,
    LEGACY_RECORD_1,
    ORIGINAL_RECORD_1,
    TAMPERED_RECORD_1,
)

logger = logging.getLogger(__name__)

if hasattr(sys.stdout, 'reconfigure'):
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')

_BASE_DIR = os.path.dirname(os.path.abspath(__file__))
app = Flask(__name__, template_folder=os.path.join(_BASE_DIR, 'templates'))
TAMPER_SESSION_TOKEN = os.environ.get('TAMPER_CONSOLE_TOKEN') or secrets.token_urlsafe(32)
SNAPSHOT_FILE = os.path.join(_BASE_DIR, '.tamper_snapshots.json')

_ALLOWED_LOCAL_HOSTS = {'127.0.0.1', 'localhost', '::1', '[::1]'}


def _is_production_env() -> bool:
    return os.environ.get('APP_ENV', '').strip().lower() in ('prod', 'production')


def _require_tamper_token() -> Any:
    provided = request.headers.get('X-Tamper-Token', '')
    if not provided or not hmac.compare_digest(provided, TAMPER_SESSION_TOKEN):
        return jsonify({'code': 403, 'message': '安全拦截：缺少或无效的本地演示控制台会话令牌 (X-Tamper-Token)'}), 403
    return None


def _is_allowed_local_host(raw_host: str) -> bool:
    host = (raw_host or '').strip().lower()
    if not host:
        return False
    if host.startswith('['):
        bracket_end = host.find(']')
        hostname = host[:bracket_end + 1] if bracket_end != -1 else host
    else:
        hostname = host.split(':', 1)[0]
    return hostname in _ALLOWED_LOCAL_HOSTS


def _is_allowed_local_origin(raw_origin: str) -> bool:
    origin = (raw_origin or '').strip()
    if not origin:
        return True
    parsed = urlparse(origin)
    if parsed.scheme not in ('http', 'https'):
        return False
    return (parsed.hostname or '').lower() in {'127.0.0.1', 'localhost', '::1'}


@app.before_request
def _block_in_production() -> Any:
    if _is_production_env():
        return jsonify({'code': 403, 'message': '生产环境 (APP_ENV=production) 严禁启用防篡改攻防演示控制台'}), 403
    # Task 8: Host 与 Origin 本机白名单校验，防范 DNS Rebinding 跨站攻击本机靶场服务
    if not _is_allowed_local_host(request.host):
        return jsonify({'code': 403, 'message': '安全拦截：非本机可信 Host 头，已阻断 DNS Rebinding 探测'}), 403
    origin = request.headers.get('Origin', '')
    if origin and not _is_allowed_local_origin(origin):
        return jsonify({'code': 403, 'message': '安全拦截：非本机可信 Origin 来源，禁止跨站访问攻防控制台'}), 403
    return None


@app.after_request
def _add_security_headers(resp: Any) -> Any:
    resp.headers['X-Content-Type-Options'] = 'nosniff'
    resp.headers['X-Frame-Options'] = 'SAMEORIGIN'
    return resp


def _load_snapshots() -> Dict[str, Any]:
    return _db.load_snapshots(SNAPSHOT_FILE)


def _save_snapshots(snaps: Dict[str, Any]) -> None:
    _db.save_snapshots(SNAPSHOT_FILE, snaps)


def _capture_snapshot_if_absent(cur: Any, rec_id: int) -> None:
    _db.capture_snapshot_if_absent(cur, rec_id, SNAPSHOT_FILE)


def _get_snapshot(rec_id: int) -> Optional[Dict[str, Any]]:
    return _db.get_snapshot(rec_id, SNAPSHOT_FILE)


def _delete_snapshot(rec_id: int) -> None:
    _db.delete_snapshot(rec_id, SNAPSHOT_FILE)


def _pop_snapshot(rec_id: int) -> Optional[Dict[str, Any]]:
    return _db.pop_snapshot(rec_id, SNAPSHOT_FILE)


def _build_db_config() -> Dict[str, Any]:
    return _db.build_db_config(load_dotenv_fn=_load_dotenv_defaults, env_dir=_BASE_DIR)


DB_CONFIG: Dict[str, Any] = _build_db_config()
DB_TARGET_LABEL: str = f"{DB_CONFIG['host']}:{DB_CONFIG['port']}/{DB_CONFIG['database']}"


def _load_frontend_url() -> str:
    raw = (os.environ.get('FRONTEND_URL') or '').strip().rstrip('/')
    if raw.startswith(('http://', 'https://')):
        return raw
    return 'http://localhost:5173'


FRONTEND_URL: str = _load_frontend_url()


def load_chain_hash_with_source(record_no: str, default_hash: str = '') -> Tuple[str, str]:
    return _hash_compat.load_chain_hash_with_source(
        record_no,
        default_hash,
        baseline_hashes=BASELINE_CHAIN_HASHES,
        base_dir=_BASE_DIR,
    )


def load_chain_hash_from_ledger(record_no: str, default_hash: str = '') -> str:
    h, _ = load_chain_hash_with_source(record_no, default_hash)
    return h


def get_db() -> Any:
    return _db.connect_mysql(DB_CONFIG)


@app.route('/')
def index() -> Any:
    return render_template(
        'index.html',
        tamper_token=TAMPER_SESSION_TOKEN,
        db_target=DB_TARGET_LABEL,
        frontend_url=FRONTEND_URL,
    )


@app.route('/api/status', methods=['GET'])
def api_status() -> Any:
    auth_err = _require_tamper_token()
    if auth_err is not None:
        return auth_err
    snaps = _load_snapshots()
    try:
        conn = get_db()
    except Exception:
        logger.exception('Failed to connect MySQL (%s) in /api/status', DB_TARGET_LABEL)
        return jsonify({
            'connected': False,
            'db_target': DB_TARGET_LABEL,
            'total_records': 0,
            'snapshot_count': len(snaps),
            'server_time': datetime.now().strftime('%H:%M:%S'),
            'error': f'连接 MySQL ({DB_TARGET_LABEL}) 失败，请检查本地数据库服务及控制台日志',
        }), 503
    try:
        with conn.cursor() as cur:
            cur.execute('SELECT COUNT(*) FROM medical_records')
            row = cur.fetchone()
            total = int(row[0] if not isinstance(row, dict) else list(row.values())[0]) if row else 0
    except Exception:
        logger.exception('Failed to query MySQL in /api/status')
        return jsonify({
            'connected': False,
            'db_target': DB_TARGET_LABEL,
            'total_records': 0,
            'snapshot_count': len(snaps),
            'server_time': datetime.now().strftime('%H:%M:%S'),
            'error': '查询 MySQL 失败，请检查控制台日志',
        }), 503
    finally:
        conn.close()
    return jsonify({
        'connected': True,
        'db_target': DB_TARGET_LABEL,
        'total_records': total,
        'snapshot_count': len(snaps),
        'server_time': datetime.now().strftime('%H:%M:%S'),
        'error': None,
    })


@app.route('/api/records', methods=['GET'])
def get_records() -> Any:
    auth_err = _require_tamper_token()
    if auth_err is not None:
        return auth_err
    try:
        conn = get_db()
    except Exception:
        logger.exception('Failed to connect MySQL (%s) in /api/records', DB_TARGET_LABEL)
        return jsonify({'code': 503, 'message': f'连接 MySQL ({DB_TARGET_LABEL}) 失败，请检查本地数据库服务及控制台日志'}), 503
    try:
        with conn.cursor(pymysql.cursors.DictCursor) as cur:
            cur.execute("""
                SELECT r.*,
                       (
                           SELECT f.file_hash
                           FROM medical_files f
                           WHERE f.record_id = r.id
                           ORDER BY CASE WHEN LOWER(f.file_name) LIKE '%.pdf' OR LOWER(f.file_type) = 'pdf' THEN 0 ELSE 1 END,
                                    f.id DESC
                           LIMIT 1
                       ) AS file_hash,
                       u.real_name as patient_name
                FROM medical_records r
                LEFT JOIN users u ON u.id = r.patient_id
                ORDER BY r.id ASC
                LIMIT 200
            """)
            rows = cur.fetchall()
            files_by_record: Dict[int, list[Dict[str, Any]]] = {}
            if rows:
                rec_ids = [int(r['id']) for r in rows if r.get('id') is not None]
                if rec_ids:
                    placeholders = ','.join(['%s'] * len(rec_ids))
                    cur.execute(
                        f"SELECT record_id, file_hash, ipfs_cid, file_name FROM medical_files WHERE record_id IN ({placeholders})",
                        tuple(rec_ids),
                    )
                    for frow in cur.fetchall() or []:
                        rid = int(frow['record_id'])
                        files_by_record.setdefault(rid, []).append(frow)
    except Exception:
        logger.exception('Failed to query MySQL in /api/records')
        return jsonify({'code': 503, 'message': '查询 MySQL 失败，请检查控制台日志'}), 503
    finally:
        conn.close()

    snaps = _load_snapshots()
    result = []
    for r in rows:
        file_hash = r.get('file_hash') or ''
        curr_hash_v1 = compute_hash(r, file_hash)
        curr_hash_v2 = compute_hash_v2(r, file_hash, files_by_record.get(int(r['id']), []))
        chain_hash, hash_source = load_chain_hash_with_source(r['record_no'], curr_hash_v2)
        matched = (chain_hash == curr_hash_v2) or (chain_hash == curr_hash_v1)
        curr_hash = curr_hash_v1 if (chain_hash == curr_hash_v1 and chain_hash != curr_hash_v2) else curr_hash_v2
        is_tampered = (hash_source != 'none') and bool(chain_hash) and (not matched)
        result.append({
            'id': r['id'],
            'record_no': r['record_no'],
            'patient_name': r.get('patient_name'),
            'data_type': r.get('data_type'),
            'onset_time': r.get('onset_time'),
            'duration': r.get('duration'),
            'symptoms': r.get('symptoms'),
            'etiology': r.get('etiology'),
            'treatment_plan': r.get('treatment_plan'),
            'diagnosis': r.get('diagnosis'),
            'current_hash': curr_hash,
            'chain_hash': chain_hash if hash_source != 'none' else '',
            'hash_source': hash_source,
            'has_snapshot': str(r['id']) in snaps,
            'is_demo_target': r.get('record_no') == 'REC20250501001',
            'is_tampered': is_tampered,
        })
    return jsonify(result)


@app.route('/api/attack', methods=['POST'])
def attack() -> Any:
    auth_err = _require_tamper_token()
    if auth_err is not None:
        return auth_err
    body = request.get_json(silent=True) or {}
    req_id = body.get('id') if isinstance(body, dict) else None
    try:
        conn = get_db()
    except Exception:
        logger.exception('Failed to connect MySQL (%s) in /api/attack', DB_TARGET_LABEL)
        return jsonify({'code': 503, 'message': f'连接 MySQL ({DB_TARGET_LABEL}) 失败，请检查本地数据库服务及控制台日志'}), 503
    target = None
    try:
        with conn.cursor(pymysql.cursors.DictCursor) as cur:
            if req_id is not None:
                try:
                    tid = int(req_id)
                    if tid <= 0:
                        raise ValueError
                except (TypeError, ValueError):
                    return jsonify({'code': 400, 'message': '非法的病历 ID'}), 400
                cur.execute("SELECT id, record_no FROM medical_records WHERE id = %s", (tid,))
                target = cur.fetchone()
            else:
                target = _select_demo_target_row(cur)
            if not target:
                return jsonify({'code': 404, 'message': '未找到可演示篡改的病历记录'}), 404
            _capture_snapshot_if_absent(cur, int(target['id']))
            cur.execute("""
                UPDATE medical_records
                SET etiology = %s, treatment_plan = %s, diagnosis = %s
                WHERE id = %s
            """, (TAMPERED_RECORD_1['etiology'], TAMPERED_RECORD_1['treatment_plan'], TAMPERED_RECORD_1['diagnosis'], target['id']))
    except Exception:
        logger.exception('Failed to execute tamper SQL in /api/attack')
        return jsonify({'code': 503, 'message': '执行篡改 SQL 失败，请检查控制台日志'}), 503
    finally:
        conn.close()
    return jsonify({
        'code': 200,
        'target_id': target['id'],
        'record_no': target['record_no'],
        'message': f"🚨 [ATTACK SUCCESS] 攻击完成！病历 #{target['id']} ({target['record_no']}) 的临床诱因、诊断与处置方案已在底层 MySQL 数据库中被直接篡改！",
    })


@app.route('/api/rollback', methods=['POST'])
def rollback() -> Any:
    auth_err = _require_tamper_token()
    if auth_err is not None:
        return auth_err
    body = request.get_json(silent=True)
    req_id = body.get('id') if isinstance(body, dict) else None
    if req_id is not None:
        try:
            tid: Optional[int] = int(req_id)
            if tid <= 0:
                raise ValueError
        except (TypeError, ValueError):
            return jsonify({'code': 400, 'message': '非法的病历 ID'}), 400
    else:
        tid = None

    try:
        conn = get_db()
    except Exception:
        logger.exception('Failed to connect MySQL (%s) in /api/rollback', DB_TARGET_LABEL)
        return jsonify({'code': 503, 'message': f'连接 MySQL ({DB_TARGET_LABEL}) 失败，请检查本地数据库服务及控制台日志'}), 503
    target = None
    try:
        with conn.cursor(pymysql.cursors.DictCursor) as cur:
            if tid is not None:
                cur.execute("SELECT id, record_no FROM medical_records WHERE id = %s", (tid,))
                target = cur.fetchone()
            else:
                target = _select_demo_target_row(cur)

            if not target:
                return jsonify({'code': 404, 'message': '未找到需要还原的病历记录'}), 404

            target_id = int(target['id'])
            snap = _get_snapshot(target_id)
            if not (isinstance(snap, dict) and snap):
                msg = f"未找到病历 #{target_id} ({target['record_no']}) 的演练前原始快照，已拒绝使用默认基准覆盖以免损坏真实病历数据"
                return jsonify({'code': 400, 'ok': False, 'error': msg, 'message': msg}), 400
            set_clause = ', '.join(f'{col} = %s' for col in SNAPSHOT_FIELDS)
            vals = [snap.get(col) for col in SNAPSHOT_FIELDS] + [target_id]
            cur.execute(f'UPDATE medical_records SET {set_clause} WHERE id = %s', tuple(vals))
            # 仅在数据库 UPDATE 成功后才移除原始快照，防止 DB 故障时快照永久丢失
            _delete_snapshot(target_id)
    except Exception:
        logger.exception('Failed to execute rollback SQL in /api/rollback')
        return jsonify({'code': 503, 'message': '执行还原 SQL 失败（原始快照已安全保留），请检查控制台日志'}), 503
    finally:
        conn.close()
    return jsonify({
        'code': 200,
        'message': f"✅ [ROLLBACK SUCCESS] 还原完成！已依据动态攻击前快照将病历 #{target['id']} ({target['record_no']}) 重置为原始医疗数据！",
    })


@app.route('/api/custom_tamper', methods=['POST'])
def custom_tamper() -> Any:
    auth_err = _require_tamper_token()
    if auth_err is not None:
        return auth_err
    raw_data = request.get_json(silent=True)
    data = raw_data if isinstance(raw_data, dict) else {}
    try:
        rec_id = int(data.get('id'))  # type: ignore[arg-type]
        if rec_id <= 0:
            raise ValueError
    except (TypeError, ValueError):
        return jsonify({'code': 400, 'message': '非法的病历 ID'}), 400

    field = data.get('field')
    val = str(data.get('value') or '')

    allowed_field_sql = {
        'symptoms': 'UPDATE medical_records SET symptoms = %s WHERE id = %s',
        'etiology': 'UPDATE medical_records SET etiology = %s WHERE id = %s',
        'treatment_plan': 'UPDATE medical_records SET treatment_plan = %s WHERE id = %s',
        'diagnosis': 'UPDATE medical_records SET diagnosis = %s WHERE id = %s',
        'onset_time': 'UPDATE medical_records SET onset_time = %s WHERE id = %s',
        'duration': 'UPDATE medical_records SET duration = %s WHERE id = %s',
    }
    sql = allowed_field_sql.get(str(field or ''))
    if not sql:
        return jsonify({'code': 400, 'message': '非法的字段选择'}), 400

    try:
        conn = get_db()
    except Exception:
        logger.exception('Failed to connect MySQL (%s) in /api/custom_tamper', DB_TARGET_LABEL)
        return jsonify({'code': 503, 'message': f'连接 MySQL ({DB_TARGET_LABEL}) 失败，请检查本地数据库服务及控制台日志'}), 503
    try:
        with conn.cursor(pymysql.cursors.DictCursor) as cur:
            _capture_snapshot_if_absent(cur, rec_id)
            cur.execute(sql, (val, rec_id))
            if cur.rowcount == 0:
                return jsonify({'code': 404, 'message': f'记录 ID={rec_id} 不存在或值未变更'}), 404
    except Exception:
        logger.exception('Failed to execute custom tamper SQL in /api/custom_tamper')
        return jsonify({'code': 503, 'message': '执行自定义篡改 SQL 失败，请检查控制台日志'}), 503
    finally:
        conn.close()
    return jsonify({
        'code': 200,
        'message': f'⚡ [INJECTION SUCCESS] 已直接篡改记录 ID={rec_id} 的字段 {field}！',
    })


if __name__ == '__main__':
    if _is_production_env():
        print('[ERROR] 生产环境 (APP_ENV=production) 严禁启动 Tamper Tool 防篡改演练控制台！', file=sys.stderr)
        sys.exit(1)
    print("=" * 70)
    print(" MedTrust 区块链防篡改攻防演示控制台启动中...")
    print(f" 目标数据库: {DB_TARGET_LABEL}")
    print(" 访问地址: http://127.0.0.1:8090")
    print("=" * 70)
    app.run(host='127.0.0.1', port=8090, debug=False)
