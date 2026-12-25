# -*- coding: utf-8 -*-
"""与 Go 后端字节级对齐的病历综合哈希 (v1/v2) 与 Fabric 本地账本 mtime 缓存工具。"""
from __future__ import annotations

import hashlib
import json
import os
import threading
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional, Tuple

_LEDGER_HASH_CACHE: Dict[str, Tuple[int, int, Dict[str, str]]] = {}
_LEDGER_HASH_CACHE_LOCK = threading.Lock()


def _go_json_dumps(payload: Dict[str, Any]) -> str:
    """模拟 Go encoding/json.Marshal 的紧凑输出与 HTML/行分隔符转义规则。"""
    raw = json.dumps(payload, ensure_ascii=False, separators=(',', ':'))
    return (
        raw.replace('<', '\\u003c')
        .replace('>', '\\u003e')
        .replace('&', '\\u0026')
        .replace('\u2028', '\\u2028')
        .replace('\u2029', '\\u2029')
    )


def _norm_crlf(val: Any) -> str:
    return str(val or '').replace('\r\n', '\n')


def _format_rfc3339_utc(val: Any) -> str:
    if val is None or val == '':
        return ''
    if hasattr(val, 'strftime'):
        dt = val.astimezone(timezone.utc)
        return dt.strftime('%Y-%m-%dT%H:%M:%SZ')
    s = str(val).strip()
    if s.endswith('Z') or '+' in s[10:] or '-' in s[10:]:
        iso = s[:-1] + '+00:00' if s.endswith('Z') else s
        try:
            dt = datetime.fromisoformat(iso)
            return dt.astimezone(timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
        except ValueError:
            return s
    return s.replace(' ', 'T')[:19] + 'Z'


def _seed_clinical_hash(
    rec_no: Any,
    data_type: Any,
    onset: Any,
    duration: Any,
    symptoms: Any,
    etiology: Any,
    plan: Any,
    diag: Any,
    file_content: str,
    **extra: Any,
) -> str:
    fh = hashlib.sha256(file_content.encode('utf-8')).hexdigest()
    payload: Dict[str, Any] = {
        'record_no': str(rec_no or ''),
        'data_type': str(data_type or ''),
        'encounter_type': str(extra.get('encounter_type') or ''),
        'department_name': str(extra.get('department_name') or ''),
        'onset_time': str(onset or ''),
        'duration': str(duration or ''),
        'symptoms': str(symptoms or ''),
        'etiology': str(etiology or ''),
        'treatment_plan': str(plan or ''),
        'diagnosis': str(diag or ''),
        'chief_complaint': str(extra.get('chief_complaint') or ''),
        'present_illness': str(extra.get('present_illness') or ''),
        'vital_signs': str(extra.get('vital_signs') or ''),
        'initial_diagnosis': str(extra.get('initial_diagnosis') or ''),
        'diagnostic_basis': str(extra.get('diagnostic_basis') or ''),
        'exam_items': str(extra.get('exam_items') or ''),
        'exam_reason': str(extra.get('exam_reason') or ''),
        'exam_result': str(extra.get('exam_result') or ''),
        'file_hash': fh,
    }
    return hashlib.sha256(_go_json_dumps(payload).encode('utf-8')).hexdigest()


def compute_hash(r: Dict[str, Any], file_hash: str = '') -> str:
    """计算病历结构化综合哈希 v1（兼容存量已上链种子病历）。"""
    payload: Dict[str, Any] = {
        'record_no': str(r.get('record_no') or ''),
        'data_type': str(r.get('data_type') or ''),
        'encounter_type': str(r.get('encounter_type') or ''),
        'department_name': str(r.get('department_name') or ''),
        'onset_time': str(r.get('onset_time') or ''),
        'duration': str(r.get('duration') or ''),
        'symptoms': str(r.get('symptoms') or ''),
        'etiology': str(r.get('etiology') or ''),
        'treatment_plan': str(r.get('treatment_plan') or ''),
        'diagnosis': str(r.get('diagnosis') or ''),
        'chief_complaint': str(r.get('chief_complaint') or ''),
        'present_illness': str(r.get('present_illness') or ''),
        'vital_signs': str(r.get('vital_signs') or ''),
        'initial_diagnosis': str(r.get('initial_diagnosis') or ''),
        'diagnostic_basis': str(r.get('diagnostic_basis') or ''),
        'exam_items': str(r.get('exam_items') or ''),
        'exam_reason': str(r.get('exam_reason') or ''),
        'exam_result': str(r.get('exam_result') or ''),
        'file_hash': str(file_hash or ''),
    }
    return hashlib.sha256(_go_json_dumps(payload).encode('utf-8')).hexdigest()


def compute_hash_v2(
    r: Dict[str, Any],
    file_hash: str,
    files: Optional[List[Dict[str, Any]]] = None,
) -> str:
    """与 Go 后端 ComputeRecordHashV2WithFiles 保持字节级一致的 v2 摘要算法。"""
    att_entries: List[str] = []
    if files:
        for f in files:
            att_entries.append(
                f"{str(f.get('file_hash') or '').strip()}|"
                f"{str(f.get('ipfs_cid') or '').strip()}|"
                f"{str(f.get('file_name') or '').strip()}"
            )
        att_entries.sort()
    payload: Dict[str, Any] = {
        'v': 2,
        'record_no': str(r.get('record_no') or '').strip(),
        'patient_id': int(r.get('patient_id') or 0),
        'doctor_id': int(r.get('doctor_id') or 0),
        'hospital_id': int(r.get('hospital_id') or 0),
        'data_type': _norm_crlf(r.get('data_type')),
        'title': _norm_crlf(r.get('title')),
        'encounter_type': _norm_crlf(r.get('encounter_type')),
        'department_name': _norm_crlf(r.get('department_name')),
        'onset_time': _norm_crlf(r.get('onset_time')),
        'duration': _norm_crlf(r.get('duration')),
        'symptoms': _norm_crlf(r.get('symptoms')),
        'etiology': _norm_crlf(r.get('etiology')),
        'treatment_plan': _norm_crlf(r.get('treatment_plan')),
        'diagnosis': _norm_crlf(r.get('diagnosis')),
        'chief_complaint': _norm_crlf(r.get('chief_complaint')),
        'present_illness': _norm_crlf(r.get('present_illness')),
        'vital_signs': _norm_crlf(r.get('vital_signs')),
        'initial_diagnosis': _norm_crlf(r.get('initial_diagnosis')),
        'diagnostic_basis': _norm_crlf(r.get('diagnostic_basis')),
        'need_exam': bool(r.get('need_exam')),
        'exam_items': _norm_crlf(r.get('exam_items')),
        'exam_reason': _norm_crlf(r.get('exam_reason')),
        'exam_result': _norm_crlf(r.get('exam_result')),
        'exam_doctor': _norm_crlf(r.get('exam_doctor')),
        'exam_time': _norm_crlf(r.get('exam_time')),
        'created_at': _format_rfc3339_utc(r.get('created_at')),
        'file_hash': str(file_hash or '').strip(),
        'attachment_hashes': att_entries,
    }
    return hashlib.sha256(_go_json_dumps(payload).encode('utf-8')).hexdigest()


def _get_cached_ledger_hashes(path: str, is_jsonl: bool = False) -> Dict[str, str]:
    st = os.stat(path)
    sig = (st.st_mtime_ns, st.st_size)
    with _LEDGER_HASH_CACHE_LOCK:
        cached = _LEDGER_HASH_CACHE.get(path)
        if cached and cached[0] == sig[0] and cached[1] == sig[1]:
            return cached[2]

        hashes: Dict[str, str] = {}
        if is_jsonl:
            with open(path, 'r', encoding='utf-8') as f:
                for line in f:
                    line = line.strip()
                    if not line:
                        continue
                    try:
                        item = json.loads(line)
                    except Exception:
                        continue
                    asset_id = item.get('asset_id') or item.get('AssetID')
                    payload = item.get('payload') or item.get('Payload') or {}
                    ch = payload.get('clinical_hash') or payload.get('file_hash')
                    if asset_id and ch:
                        hashes[str(asset_id)] = str(ch)
        else:
            with open(path, 'r', encoding='utf-8') as f:
                items = json.load(f)
            for item in items:
                asset_id = item.get('asset_id') or item.get('AssetID')
                payload = item.get('payload') or item.get('Payload') or {}
                ch = payload.get('clinical_hash') or payload.get('file_hash')
                if asset_id and ch:
                    hashes[str(asset_id)] = str(ch)

        _LEDGER_HASH_CACHE[path] = (sig[0], sig[1], hashes)
        return hashes


def load_chain_hash_with_source(
    record_no: str,
    default_hash: str = '',
    *,
    baseline_hashes: Optional[Dict[str, str]] = None,
    base_dir: Optional[str] = None,
) -> Tuple[str, str]:
    resolved_base = base_dir or os.path.dirname(os.path.abspath(__file__))
    candidates = (
        (os.path.join(resolved_base, '..', 'backend', 'data', 'fabric_ledger', 'ledger_history.jsonl'), True),
        (os.path.join(resolved_base, '..', 'backend', 'ledger_data', 'ledger_history.jsonl'), True),
        (os.path.join(resolved_base, '..', 'backend', 'data', 'ledger_history.jsonl'), True),
        (os.path.join(resolved_base, '..', 'backend', 'data', 'fabric_ledger', 'ledger_history.json'), False),
        (os.path.join(resolved_base, '..', 'backend', 'ledger_data', 'ledger_history.json'), False),
        (os.path.join(resolved_base, '..', 'backend', 'data', 'ledger_history.json'), False),
    )
    for path, is_jsonl in candidates:
        if os.path.exists(path):
            try:
                hashes = _get_cached_ledger_hashes(path, is_jsonl=is_jsonl)
                if record_no in hashes:
                    return hashes[record_no], 'ledger'
            except Exception:
                pass
    if baseline_hashes and record_no in baseline_hashes:
        return baseline_hashes[record_no], 'baseline'
    return default_hash, 'none'


def load_chain_hash_from_ledger(
    record_no: str,
    default_hash: str = '',
    *,
    baseline_hashes: Optional[Dict[str, str]] = None,
    base_dir: Optional[str] = None,
) -> str:
    h, _ = load_chain_hash_with_source(
        record_no,
        default_hash,
        baseline_hashes=baseline_hashes,
        base_dir=base_dir,
    )
    return h
