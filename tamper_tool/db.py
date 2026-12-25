# -*- coding: utf-8 -*-
"""防篡改演练控制台 MySQL 连接配置解析与线程安全原始快照持久化。"""
from __future__ import annotations

import json
import os
import re
import threading
from typing import Any, Callable, Dict, Optional, Tuple

import pymysql

SNAPSHOT_FIELDS: Tuple[str, ...] = (
    'onset_time',
    'duration',
    'symptoms',
    'chief_complaint',
    'etiology',
    'treatment_plan',
    'vital_signs',
    'diagnosis',
)

_SNAPSHOT_LOCK = threading.Lock()


def _load_dotenv_defaults(env_path: str) -> None:
    """加载项目根目录 .env 作为默认配置（不覆盖已显式设置的环境变量）。"""
    if not os.path.exists(env_path):
        return
    try:
        with open(env_path, 'r', encoding='utf-8') as f:
            for raw_line in f:
                line = raw_line.strip()
                if not line or line.startswith('#') or '=' not in line:
                    continue
                k, v = line.split('=', 1)
                key = k.strip()
                val = v.strip().strip('"').strip("'")
                if key and key not in os.environ:
                    os.environ[key] = val
    except Exception:
        pass


def _parse_mysql_dsn(dsn: str) -> Dict[str, Any]:
    """解析 Go 风格 DB_DSN (user:pass@tcp(host:port)/db?...) 作为连接兜底。"""
    if not dsn:
        return {}
    m = re.match(r'^([^:@]+)(?::([^@]*))?@tcp\(([^):]+)(?::(\d+))?\)/([^?]+)', dsn.strip())
    if not m:
        return {}
    return {
        'user': m.group(1) or 'root',
        'password': m.group(2) or '',
        'host': m.group(3) or '127.0.0.1',
        'port': int(m.group(4) or 3306),
        'database': m.group(5) or 'medtrust',
    }


def build_db_config(
    load_dotenv_fn: Optional[Callable[[str], None]] = None,
    env_dir: Optional[str] = None,
) -> Dict[str, Any]:
    # 先记录进程启动前显式传入的环境变量，避免被 .env 中的 Docker 模板端口 (MYSQL_PORT=3307) 覆盖 DB_DSN (3306)
    explicit_keys = ('MYSQL_HOST', 'MYSQL_PORT', 'MYSQL_USER', 'MYSQL_PASSWORD', 'MYSQL_DATABASE')
    explicit = {k: os.environ[k] for k in explicit_keys if k in os.environ}

    resolved_dir = env_dir or os.path.dirname(os.path.abspath(__file__))
    loader = load_dotenv_fn or _load_dotenv_defaults
    loader(os.path.join(resolved_dir, '..', '.env'))
    dsn_cfg = _parse_mysql_dsn(os.environ.get('DB_DSN', ''))

    host = explicit.get('MYSQL_HOST') or dsn_cfg.get('host') or os.environ.get('MYSQL_HOST') or '127.0.0.1'
    port_raw = explicit.get('MYSQL_PORT') or dsn_cfg.get('port') or os.environ.get('MYSQL_PORT') or '3306'
    try:
        port = int(port_raw)
    except (TypeError, ValueError):
        port = 3306
    user = explicit.get('MYSQL_USER') or dsn_cfg.get('user') or os.environ.get('MYSQL_USER') or 'root'
    if 'MYSQL_PASSWORD' in explicit:
        password = explicit['MYSQL_PASSWORD']
    elif 'password' in dsn_cfg:
        password = str(dsn_cfg['password'])
    elif os.environ.get('MYSQL_PASSWORD') is not None:
        password = os.environ['MYSQL_PASSWORD']
    elif os.environ.get('MYSQL_ROOT_PASSWORD') is not None:
        password = os.environ['MYSQL_ROOT_PASSWORD']
    else:
        password = ''
    database = explicit.get('MYSQL_DATABASE') or dsn_cfg.get('database') or os.environ.get('MYSQL_DATABASE') or 'medtrust'
    return {
        'host': host,
        'port': port,
        'user': user,
        'password': password,
        'database': database,
        'charset': 'utf8mb4',
        'autocommit': True,
        'connect_timeout': 5,
        'read_timeout': 10,
        'write_timeout': 10,
    }


def connect_mysql(db_config: Dict[str, Any]) -> Any:
    return pymysql.connect(**db_config)


def select_demo_target_row(cur: Any) -> Any:
    cur.execute(
        """
        SELECT id, record_no FROM medical_records
        WHERE record_no = 'REC20250501001'
        LIMIT 1
        """
    )
    return cur.fetchone()


def _load_snapshots_unlocked(snapshot_file: str) -> Dict[str, Any]:
    if not os.path.exists(snapshot_file):
        return {}
    try:
        with open(snapshot_file, 'r', encoding='utf-8') as f:
            data = json.load(f)
        return data if isinstance(data, dict) else {}
    except Exception:
        return {}


def _save_snapshots_unlocked(snapshot_file: str, snaps: Dict[str, Any]) -> None:
    tmp_path = f'{snapshot_file}.{os.getpid()}.{threading.get_ident()}.tmp'
    with open(tmp_path, 'w', encoding='utf-8') as f:
        json.dump(snaps, f, ensure_ascii=False, indent=2)
    os.replace(tmp_path, snapshot_file)


def load_snapshots(snapshot_file: str) -> Dict[str, Any]:
    with _SNAPSHOT_LOCK:
        return _load_snapshots_unlocked(snapshot_file)


def save_snapshots(snapshot_file: str, snaps: Dict[str, Any]) -> None:
    with _SNAPSHOT_LOCK:
        _save_snapshots_unlocked(snapshot_file, snaps)


def capture_snapshot_if_absent(cur: Any, rec_id: int, snapshot_file: str) -> None:
    key = str(rec_id)
    with _SNAPSHOT_LOCK:
        snaps = _load_snapshots_unlocked(snapshot_file)
        if key in snaps:
            return
        cols = ', '.join(SNAPSHOT_FIELDS)
        cur.execute(f'SELECT {cols} FROM medical_records WHERE id = %s', (rec_id,))
        row = cur.fetchone()
        if not row:
            return
        if isinstance(row, dict):
            snap = {col: row.get(col) for col in SNAPSHOT_FIELDS}
        else:
            snap = {col: row[idx] for idx, col in enumerate(SNAPSHOT_FIELDS)}
        snaps[key] = snap
        _save_snapshots_unlocked(snapshot_file, snaps)


def get_snapshot(rec_id: int, snapshot_file: str) -> Optional[Dict[str, Any]]:
    key = str(rec_id)
    with _SNAPSHOT_LOCK:
        snaps = _load_snapshots_unlocked(snapshot_file)
        snap = snaps.get(key)
        return dict(snap) if isinstance(snap, dict) and snap else None


def delete_snapshot(rec_id: int, snapshot_file: str) -> None:
    key = str(rec_id)
    with _SNAPSHOT_LOCK:
        snaps = _load_snapshots_unlocked(snapshot_file)
        if key in snaps:
            snaps.pop(key, None)
            _save_snapshots_unlocked(snapshot_file, snaps)


def pop_snapshot(rec_id: int, snapshot_file: str) -> Optional[Dict[str, Any]]:
    key = str(rec_id)
    with _SNAPSHOT_LOCK:
        snaps = _load_snapshots_unlocked(snapshot_file)
        snap = snaps.get(key)
        if isinstance(snap, dict) and snap:
            snaps.pop(key, None)
            _save_snapshots_unlocked(snapshot_file, snaps)
            return snap
        return None
