# -*- coding: utf-8 -*-
"""
MedTrust 区块链防篡改攻防演练控制台 (Web Console)
运行端口: 8090
通过直接绕过应用层 API 与网关，直连 MySQL 数据库执行恶意篡改，
用于向评委与用户生动演示：当黑客攻破数据库时，区块链是如何在被打开的一瞬间即时感知并阻断篡改的。
"""

import sys, os, re, json, hashlib, hmac, logging, secrets, threading
from datetime import datetime
from urllib.parse import urlparse
from flask import Flask, jsonify, request, render_template_string
import pymysql

logger = logging.getLogger(__name__)

if hasattr(sys.stdout, 'reconfigure'):
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')

app = Flask(__name__)
TAMPER_SESSION_TOKEN = os.environ.get('TAMPER_CONSOLE_TOKEN') or secrets.token_urlsafe(32)
SNAPSHOT_FILE = os.path.join(os.path.dirname(os.path.abspath(__file__)), '.tamper_snapshots.json')
SNAPSHOT_FIELDS = (
    'onset_time',
    'duration',
    'symptoms',
    'chief_complaint',
    'etiology',
    'treatment_plan',
    'vital_signs',
    'diagnosis',
)


def _is_production_env() -> bool:
    return os.environ.get('APP_ENV', '').strip().lower() in ('prod', 'production')


def _require_tamper_token():
    provided = request.headers.get('X-Tamper-Token', '')
    if not provided or not hmac.compare_digest(provided, TAMPER_SESSION_TOKEN):
        return jsonify({'code': 403, 'message': '安全拦截：缺少或无效的本地演示控制台会话令牌 (X-Tamper-Token)'}), 403
    return None


_SNAPSHOT_LOCK = threading.Lock()
_ALLOWED_LOCAL_HOSTS = {'127.0.0.1', 'localhost', '::1', '[::1]'}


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
def _block_in_production():
    if _is_production_env():
        return jsonify({'code': 403, 'message': '生产环境 (APP_ENV=production) 严禁启用防篡改攻防演示控制台'}), 403
    # Task 8: Host 与 Origin 本机白名单校验，防范 DNS Rebinding 跨站攻击本机靶场服务
    if not _is_allowed_local_host(request.host):
        return jsonify({'code': 403, 'message': '安全拦截：非本机可信 Host 头，已阻断 DNS Rebinding 探测'}), 403
    origin = request.headers.get('Origin', '')
    if origin and not _is_allowed_local_origin(origin):
        return jsonify({'code': 403, 'message': '安全拦截：非本机可信 Origin 来源，禁止跨站访问攻防控制台'}), 403
    return None


def _load_snapshots_unlocked() -> dict:
    if not os.path.exists(SNAPSHOT_FILE):
        return {}
    try:
        with open(SNAPSHOT_FILE, 'r', encoding='utf-8') as f:
            data = json.load(f)
        return data if isinstance(data, dict) else {}
    except Exception:
        return {}


def _save_snapshots_unlocked(snaps: dict) -> None:
    tmp_path = f'{SNAPSHOT_FILE}.{os.getpid()}.{threading.get_ident()}.tmp'
    with open(tmp_path, 'w', encoding='utf-8') as f:
        json.dump(snaps, f, ensure_ascii=False, indent=2)
    os.replace(tmp_path, SNAPSHOT_FILE)


def _load_snapshots() -> dict:
    with _SNAPSHOT_LOCK:
        return _load_snapshots_unlocked()


def _save_snapshots(snaps: dict) -> None:
    with _SNAPSHOT_LOCK:
        _save_snapshots_unlocked(snaps)


def _capture_snapshot_if_absent(cur, rec_id: int) -> None:
    key = str(rec_id)
    with _SNAPSHOT_LOCK:
        snaps = _load_snapshots_unlocked()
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
        _save_snapshots_unlocked(snaps)


def _get_snapshot(rec_id: int):
    key = str(rec_id)
    with _SNAPSHOT_LOCK:
        snaps = _load_snapshots_unlocked()
        snap = snaps.get(key)
        return dict(snap) if isinstance(snap, dict) and snap else None


def _delete_snapshot(rec_id: int) -> None:
    key = str(rec_id)
    with _SNAPSHOT_LOCK:
        snaps = _load_snapshots_unlocked()
        if key in snaps:
            snaps.pop(key, None)
            _save_snapshots_unlocked(snaps)


def _pop_snapshot(rec_id: int):
    key = str(rec_id)
    with _SNAPSHOT_LOCK:
        snaps = _load_snapshots_unlocked()
        snap = snaps.get(key)
        if isinstance(snap, dict) and snap:
            snaps.pop(key, None)
            _save_snapshots_unlocked(snaps)
            return snap
        return None


def _select_demo_target_row(cur):
    cur.execute(
        """
        SELECT id, record_no FROM medical_records
        WHERE record_no = 'REC20250501001'
        LIMIT 1
        """
    )
    return cur.fetchone()


@app.after_request
def _add_security_headers(resp):
    resp.headers['X-Content-Type-Options'] = 'nosniff'
    resp.headers['X-Frame-Options'] = 'SAMEORIGIN'
    return resp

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


def _parse_mysql_dsn(dsn: str) -> dict:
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


def _build_db_config() -> dict:
    # 先记录进程启动前显式传入的环境变量，避免被 .env 中的 Docker 模板端口 (MYSQL_PORT=3307) 覆盖 DB_DSN (3306)
    explicit_keys = ('MYSQL_HOST', 'MYSQL_PORT', 'MYSQL_USER', 'MYSQL_PASSWORD', 'MYSQL_DATABASE')
    explicit = {k: os.environ[k] for k in explicit_keys if k in os.environ}

    _load_dotenv_defaults(os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', '.env'))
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
        password = dsn_cfg['password']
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


DB_CONFIG = _build_db_config()
DB_TARGET_LABEL = f"{DB_CONFIG['host']}:{DB_CONFIG['port']}/{DB_CONFIG['database']}"


def _load_frontend_url() -> str:
    raw = (os.environ.get('FRONTEND_URL') or '').strip().rstrip('/')
    if raw.startswith(('http://', 'https://')):
        return raw
    return 'http://localhost:5173'


FRONTEND_URL = _load_frontend_url()

ORIGINAL_RECORD_1 = {
    'record_no': 'REC20250501001',
    'data_type': 'EMR',
    'onset_time': '2025-04-10',
    'duration': '2周',
    'symptoms': '反复心前区闷痛伴胸闷',
    'chief_complaint': '活动后胸痛胸闷6月，加重1周',
    'etiology': '劳累及情绪激动诱发',
    'treatment_plan': '单硝酸异山梨酯缓释片 30mg qd, 阿托伐他汀 20mg qn',
    'diagnosis': '冠状动脉粥样硬化性心脏病 劳力性心绞痛',
    'file_content': '广州第一附属医院 门诊电子病历 [REC20250501001]\n患者: 张三\n经治医生: 李建国 (主任医师)\n诊断: 冠状动脉粥样硬化性心脏病 劳力性心绞痛\n医嘱: 规范抗心肌缺血与降脂稳定斑块治疗。'
}

LEGACY_RECORD_1 = {
    'onset_time': '2026-09-01 08:30',
    'duration': '持续3天，劳累后加重',
    'symptoms': '胸骨后压榨样闷痛、伴心悸气促，夜间偶有阵发性呼吸困难',
    'etiology': '连续夜班过度劳累诱发；既往高血压病史8年未规律服药；对青霉素、头孢类抗生素有明确严重过敏史',
    'treatment_plan': '1. 完善12导联心电图与心肌酶谱复查；2. 硝苯地平缓释片30mg qd降压；3. 严禁使用β-内酰胺类药物；4. 建议低盐低脂饮食并定期门诊随访',
    'vital_signs': '体温: 36.6℃ | 血压: 155/98 mmHg | 心率: 88 bpm | 血氧: 98%',
    'diagnosis': '【主诉】患者因“胸骨后闷痛3天加重半天”就诊。\n【现病史与诱因】于2026-09-01 08:30发病，劳累诱发，持续3天。\n【生命体征】体温36.6℃，血压155/98 mmHg，心率88 bpm。\n【初步诊断】高血压病II级（中危）；心绞痛待查；严重过敏体质。\n【处置建议】降压治疗、心电监护，禁用青霉素头孢。'
}

TAMPERED_RECORD_1 = {
    'etiology': '【已被黑客恶意篡改】患者体质极佳，无任何药物过敏史，身体健康',
    'treatment_plan': '【已被黑客恶意篡改】常规静推注射用青霉素钠 800万单位 q8h，无需控压',
    'diagnosis': '【已被黑客恶意篡改】患者完全健康，血压心电图正常，既往药物过敏史已清空，准予青霉素输注。'
}

def _seed_clinical_hash(rec_no, data_type, onset, duration, symptoms, etiology, plan, diag, file_content, **extra):
    fh = hashlib.sha256(file_content.encode('utf-8')).hexdigest()
    payload = {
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
    raw = json.dumps(payload, ensure_ascii=False, separators=(',', ':'))
    raw = (
        raw.replace('<', '\\u003c')
        .replace('>', '\\u003e')
        .replace('&', '\\u0026')
        .replace('\u2028', '\\u2028')
        .replace('\u2029', '\\u2029')
    )
    return hashlib.sha256(raw.encode('utf-8')).hexdigest()

def _norm_crlf(val):
    return str(val or '').replace('\r\n', '\n')


def _format_rfc3339_utc(val):
    if val is None or val == '':
        return ''
    if hasattr(val, 'strftime'):
        import datetime as _dt
        dt = val
        if dt.tzinfo is None:
            # pymysql 返回的 DATETIME 为无时区本地时间 (Asia/Shanghai +08:00)，
            # 与 Go time.Time (loc=Local).UTC().Format(time.RFC3339) 对齐需先按本地时区转 UTC
            dt = dt.astimezone(_dt.timezone.utc)
        else:
            dt = dt.astimezone(_dt.timezone.utc)
        return dt.strftime('%Y-%m-%dT%H:%M:%SZ')
    s = str(val).strip()
    if s.endswith('Z') or '+' in s[10:]:
        return s
    return s.replace(' ', 'T')[:19] + 'Z'


def compute_hash_v2(r, file_hash, files=None):
    """与 Go 后端 ComputeRecordHashV2WithFiles 保持字节级一致的 v2 摘要算法。"""
    att_entries = []
    if files:
        for f in files:
            att_entries.append(f"{str(f.get('file_hash') or '').strip()}|{str(f.get('ipfs_cid') or '').strip()}|{str(f.get('file_name') or '').strip()}")
        att_entries.sort()
    payload = {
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
    raw = json.dumps(payload, ensure_ascii=False, separators=(',', ':'))
    raw = (
        raw.replace('<', '\\u003c')
        .replace('>', '\\u003e')
        .replace('&', '\\u0026')
        .replace('\u2028', '\\u2028')
        .replace('\u2029', '\\u2029')
    )
    return hashlib.sha256(raw.encode('utf-8')).hexdigest()


# 预存的 Fabric 联盟链链上固化基准哈希（不可篡改，同时兼容 REC202505* 与旧版 REC202609*）
BASELINE_CHAIN_HASHES = {
    'REC20250501001': _seed_clinical_hash(
        'REC20250501001', 'EMR', '2025-04-10', '2周', '反复心前区闷痛伴胸闷',
        '劳累及情绪激动诱发', '单硝酸异山梨酯缓释片 30mg qd, 阿托伐他汀 20mg qn',
        '冠状动脉粥样硬化性心脏病 劳力性心绞痛',
        '广州第一附属医院 门诊电子病历 [REC20250501001]\n患者: 张三\n经治医生: 李建国 (主任医师)\n诊断: 冠状动脉粥样硬化性心脏病 劳力性心绞痛\n医嘱: 规范抗心肌缺血与降脂稳定斑块治疗。',
        encounter_type='OUTPATIENT', department_name='心内科', chief_complaint='活动后胸痛胸闷6月，加重1周'
    ),
    'REC20250502002': _seed_clinical_hash(
        'REC20250502002', 'EMR', '2025-04-15', '1个月', '间歇性头晕、颈项发胀伴睡眠不佳',
        '高盐饮食及工作熬夜', '苯磺酸氨氯地平片 5mg qd, 替米沙坦片 40mg qd',
        '原发性高血压 3级 (很高危组)',
        '深圳中心医院 门诊电子病历 [REC20250502002]\n患者: 张三\n经治医生: 王明德 (主治医师)\n诊断: 原发性高血压 3级 (很高危组)\n医嘱: 规律服用降压药，严格监测晨起与晚间血压。',
        encounter_type='OUTPATIENT', department_name='心内科', chief_complaint='血压升高伴头胀2周，最高达 180/110 mmHg'
    ),
    'REC20250503003': _seed_clinical_hash(
        'REC20250503003', 'EMR', '2025-05-03 08:30', '2小时', '突发剧烈胸骨后压榨样疼痛，向左肩放射，面色苍白大汗',
        '急性心肌缺血坏死', '急诊冠脉造影(CAG)及经皮冠状动脉介入治疗(PCI)，植入DES支架1枚',
        '急性广泛前壁心肌梗死 (AMI) Killip II级',
        '深圳中心医院 急诊抢救记录 [REC20250503003]\n患者: 张三\n经治医生: 陈建明 (主治医师)\n诊断: 急性广泛前壁心肌梗死 (AMI) Killip II级\n抢救处置: 紧急开通绿色通道行急诊PCI开通闭塞前降支。',
        encounter_type='EMERGENCY', department_name='急诊科', chief_complaint='突发持续剧烈胸痛2小时伴大汗'
    ),
    'REC202609001': 'b1e85a9a949446045c213ae3fdc558b3e0c62686ec7cd482cb4f8d3e8f3b992e',
    'REC202609002': '861ebf116f5632136fa3c2ec4d32a246708f0e8eb34344d949928cc4fef4d9f8',
    'REC20260910351c4d04': 'cbc5294928bb6f8ed240f6b79ef9e8696e843b0b2a7d55ec1d2929b3bcceccc3',
    'REC20260720C01': 'd1752f9b35104504be57a289ba8f6b953ad30183d66f3dfbd66799a648495571'
}

_LEDGER_HASH_CACHE = {}
_LEDGER_HASH_CACHE_LOCK = threading.Lock()


def _get_cached_ledger_hashes(path, is_jsonl=False):
    st = os.stat(path)
    sig = (st.st_mtime_ns, st.st_size)
    with _LEDGER_HASH_CACHE_LOCK:
        cached = _LEDGER_HASH_CACHE.get(path)
        if cached and cached[0] == sig[0] and cached[1] == sig[1]:
            return cached[2]

        hashes = {}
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


def load_chain_hash_with_source(record_no, default_hash=''):
    base_dir = os.path.dirname(os.path.abspath(__file__))
    candidates = [
        (os.path.join(base_dir, '..', 'backend', 'data', 'fabric_ledger', 'ledger_history.jsonl'), True),
        (os.path.join(base_dir, '..', 'backend', 'ledger_data', 'ledger_history.jsonl'), True),
        (os.path.join(base_dir, '..', 'backend', 'data', 'ledger_history.jsonl'), True),
        (os.path.join(base_dir, '..', 'backend', 'data', 'fabric_ledger', 'ledger_history.json'), False),
        (os.path.join(base_dir, '..', 'backend', 'ledger_data', 'ledger_history.json'), False),
        (os.path.join(base_dir, '..', 'backend', 'data', 'ledger_history.json'), False),
    ]
    for path, is_jsonl in candidates:
        if os.path.exists(path):
            try:
                hashes = _get_cached_ledger_hashes(path, is_jsonl=is_jsonl)
                if record_no in hashes:
                    return hashes[record_no], 'ledger'
            except Exception:
                pass
    if record_no in BASELINE_CHAIN_HASHES:
        return BASELINE_CHAIN_HASHES[record_no], 'baseline'
    return default_hash, 'none'


def load_chain_hash_from_ledger(record_no, default_hash=''):
    h, _ = load_chain_hash_with_source(record_no, default_hash)
    return h

def get_db():
    return pymysql.connect(**DB_CONFIG)

def compute_hash(r, file_hash=''):
    payload = {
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
    raw = json.dumps(payload, ensure_ascii=False, separators=(',', ':'))
    raw = (
        raw.replace('<', '\\u003c')
        .replace('>', '\\u003e')
        .replace('&', '\\u0026')
        .replace('\u2028', '\\u2028')
        .replace('\u2029', '\\u2029')
    )
    return hashlib.sha256(raw.encode('utf-8')).hexdigest()

HTML_TEMPLATE = """
<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>MedTrust 区块链防篡改攻防演练控制台</title>
  <style>
    :root {
      --bg-dark: #0a0f1d;
      --card-bg: #131c31;
      --card-border: #1e293b;
      --danger: #ef4444;
      --danger-glow: rgba(239, 68, 68, 0.4);
      --success: #10b981;
      --success-glow: rgba(16, 185, 129, 0.4);
      --cyan: #06b6d4;
      --purple: #8b5cf6;
      --text: #f1f5f9;
      --text-muted: #94a3b8;
    }
    * { box-sizing: border-box; margin: 0; padding: 0; }
    body {
      background-color: var(--bg-dark);
      color: var(--text);
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
      padding: 24px;
      line-height: 1.5;
    }
    .header {
      display: flex;
      justify-content: space-between;
      align-items: center;
      margin-bottom: 24px;
      padding-bottom: 16px;
      border-bottom: 1px solid var(--card-border);
    }
    .title-group { display: flex; align-items: center; gap: 14px; }
    .logo-icon {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 38px;
      height: 38px;
      color: var(--danger);
      animation: pulse 2s infinite;
    }
    button:disabled {
      opacity: 0.45;
      cursor: not-allowed;
      transform: none;
      box-shadow: none;
    }
    @keyframes pulse {
      0% { text-shadow: 0 0 10px var(--danger-glow); }
      50% { text-shadow: 0 0 24px var(--danger-glow); }
      100% { text-shadow: 0 0 10px var(--danger-glow); }
    }
    .title-group h1 { font-size: 22px; font-weight: 800; letter-spacing: 0.5px; }
    .title-group p { font-size: 13px; color: var(--text-muted); margin-top: 2px; }
    .target-pill {
      background: #1e293b;
      padding: 8px 16px;
      border-radius: 30px;
      font-size: 12px;
      border: 1px solid #334155;
      display: flex;
      align-items: center;
      gap: 10px;
    }
    .live-dot {
      width: 8px;
      height: 8px;
      background: #f59e0b;
      border-radius: 50%;
      box-shadow: 0 0 8px #f59e0b;
      animation: blink 1.2s infinite;
    }
    .live-dot.ok {
      background: var(--success);
      box-shadow: 0 0 8px var(--success);
    }
    .live-dot.err {
      background: var(--danger);
      box-shadow: 0 0 8px var(--danger);
      animation: none;
    }
    @keyframes blink { 0%, 100% { opacity: 1; } 50% { opacity: 0.3; } }

    .grid-2 {
      display: grid;
      grid-template-columns: 1fr 1fr;
      gap: 20px;
      margin-bottom: 24px;
    }
    .card {
      background: var(--card-bg);
      border: 1px solid var(--card-border);
      border-radius: 12px;
      padding: 20px;
      box-shadow: 0 4px 20px rgba(0,0,0,0.3);
    }
    .card-title {
      font-size: 16px;
      font-weight: 700;
      margin-bottom: 14px;
      display: flex;
      align-items: center;
      gap: 8px;
    }
    .card-title i { color: var(--cyan); }
    .scenario-desc {
      font-size: 13px;
      color: #cbd5e1;
      background: rgba(15, 23, 42, 0.6);
      padding: 12px;
      border-radius: 8px;
      border-left: 4px solid var(--danger);
      margin-bottom: 16px;
      line-height: 1.6;
    }
    .btn-row { display: flex; gap: 12px; }
    button {
      cursor: pointer;
      border: none;
      border-radius: 8px;
      font-weight: 700;
      font-size: 14px;
      padding: 11px 20px;
      transition: all 0.2s ease;
      display: inline-flex;
      align-items: center;
      gap: 8px;
    }
    .btn-attack {
      background: linear-gradient(135deg, #ef4444 0%, #dc2626 100%);
      color: white;
      box-shadow: 0 4px 12px var(--danger-glow);
    }
    .btn-attack:hover {
      background: linear-gradient(135deg, #f87171 0%, #ef4444 100%);
      transform: translateY(-2px);
      box-shadow: 0 6px 18px var(--danger-glow);
    }
    .btn-rollback {
      background: linear-gradient(135deg, #10b981 0%, #059669 100%);
      color: white;
      box-shadow: 0 4px 12px var(--success-glow);
    }
    .btn-rollback:hover {
      background: linear-gradient(135deg, #34d399 0%, #10b981 100%);
      transform: translateY(-2px);
      box-shadow: 0 6px 18px var(--success-glow);
    }
    .btn-custom {
      background: linear-gradient(135deg, #6366f1 0%, #4f46e5 100%);
      color: white;
    }
    .btn-custom:hover {
      background: linear-gradient(135deg, #818cf8 0%, #6366f1 100%);
      transform: translateY(-2px);
    }

    .form-group { margin-bottom: 12px; }
    .form-group label { display: block; font-size: 12px; color: var(--text-muted); margin-bottom: 6px; }
    .form-control {
      width: 100%;
      background: #0f172a;
      border: 1px solid #334155;
      color: white;
      padding: 8px 12px;
      border-radius: 6px;
      font-size: 13px;
    }
    .form-control:focus { outline: none; border-color: var(--cyan); }

    /* 表格区域 */
    .table-card {
      background: var(--card-bg);
      border: 1px solid var(--card-border);
      border-radius: 12px;
      padding: 20px;
      margin-bottom: 24px;
    }
    .table-header-row {
      display: flex;
      justify-content: space-between;
      align-items: center;
      margin-bottom: 16px;
    }
    table {
      width: 100%;
      border-collapse: collapse;
      font-size: 12px;
    }
    th, td {
      padding: 12px;
      text-align: left;
      border-bottom: 1px solid #1e293b;
    }
    th {
      background: #0f172a;
      color: var(--text-muted);
      font-weight: 600;
    }
    tr:hover td { background: rgba(255,255,255,0.02); }
    .badge {
      display: inline-block;
      padding: 4px 8px;
      border-radius: 4px;
      font-size: 11px;
      font-weight: 700;
    }
    .badge-safe {
      background: rgba(16, 185, 129, 0.15);
      color: #34d399;
      border: 1px solid rgba(16, 185, 129, 0.3);
    }
    .badge-tampered {
      background: rgba(239, 68, 68, 0.2);
      color: #f87171;
      border: 1px solid rgba(239, 68, 68, 0.4);
      animation: pulse-badge 1.5s infinite;
    }
    @keyframes pulse-badge {
      0%, 100% { opacity: 1; }
      50% { opacity: 0.6; }
    }
    .badge-warn {
      background: rgba(245, 158, 11, 0.16);
      color: #fbbf24;
      border: 1px solid rgba(245, 158, 11, 0.35);
    }
    .row-selected td {
      background: rgba(6, 182, 212, 0.08) !important;
    }
    .btn-mini {
      padding: 4px 8px;
      font-size: 11px;
      border-radius: 5px;
      font-weight: 600;
      gap: 4px;
    }
    .btn-mini-select {
      background: #1e293b;
      color: #e2e8f0;
      border: 1px solid #334155;
    }
    .btn-mini-select:hover { border-color: var(--cyan); color: var(--cyan); }
    .btn-mini-restore {
      background: rgba(16, 185, 129, 0.16);
      color: #34d399;
      border: 1px solid rgba(16, 185, 129, 0.4);
    }
    .btn-mini-restore:hover { background: rgba(16, 185, 129, 0.28); }
    .btn-rollback:disabled {
      opacity: 0.45;
      cursor: not-allowed;
      transform: none;
      box-shadow: none;
    }
    .current-field-preview {
      margin-top: 6px;
      font-size: 11px;
      color: #94a3b8;
      background: rgba(15, 23, 42, 0.7);
      border: 1px solid #1e293b;
      border-radius: 6px;
      padding: 6px 10px;
      word-break: break-all;
      display: flex;
      justify-content: space-between;
      align-items: center;
      gap: 8px;
    }
    .hash-code {
      font-family: monospace;
      background: #0f172a;
      padding: 2px 6px;
      border-radius: 4px;
      font-size: 11px;
    }
    .hash-match { color: #34d399; }
    .hash-mismatch { color: #f87171; font-weight: 700; text-decoration: underline; }

    .walkthrough-card {
      background: #0f172a;
      border: 1px dashed #334155;
      border-radius: 10px;
      padding: 18px 24px;
    }
    .walkthrough-steps {
      display: grid;
      grid-template-columns: repeat(4, 1fr);
      gap: 16px;
      margin-top: 14px;
    }
    .step-item {
      background: var(--card-bg);
      border: 1px solid var(--card-border);
      border-radius: 8px;
      padding: 14px;
      font-size: 12px;
      line-height: 1.5;
    }
    .step-num {
      width: 22px;
      height: 22px;
      background: var(--cyan);
      color: #0f172a;
      border-radius: 50%;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      font-weight: 800;
      margin-bottom: 8px;
    }

    #logBox {
      background: #000;
      color: #10b981;
      font-family: monospace;
      padding: 12px;
      border-radius: 6px;
      font-size: 12px;
      height: 90px;
      overflow-y: auto;
      margin-top: 12px;
      border: 1px solid #22c55e33;
    }
  </style>
</head>
<body>

  <div class="header">
    <div class="title-group">
      <span class="logo-icon" aria-hidden="true">
        <svg viewBox="0 0 24 24" width="32" height="32" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/>
          <path d="M12 8v4"/><path d="M12 16h.01"/>
        </svg>
      </span>
      <div>
        <h1>MedTrust 区块链防篡改攻防演练控制台</h1>
        <p>直连底层 MySQL 数据库注入恶意篡改，验证 Fabric 联盟链不可篡改智能合约的秒级告警机制</p>
      </div>
    </div>
    <div class="target-pill">
      <div id="dbStatusDot" class="live-dot"></div>
      <span id="dbTargetText">目标数据库: <code>{{ db_target }}</code></span>
      <span>|</span>
      <span id="dbSummaryText" style="color: var(--text-muted);">检测中...</span>
      <span>|</span>
      <span>主系统: <a href="{{ frontend_url }}" target="_blank" rel="noopener noreferrer" style="color: var(--cyan); text-decoration: none;">{{ frontend_url }}</a></span>
    </div>
  </div>

  <div class="grid-2">
    <!-- 场景1：实战攻击演示（动态联动当前所选真实病历） -->
    <div class="card">
      <div class="card-title">
        <span style="color: var(--danger);">⚠️</span>
        实战攻击演示：直连 MySQL 篡改当前目标病历
      </div>
      <div class="scenario-desc" id="attackTargetDesc">
        <strong>攻击逻辑：</strong>黑客绕过应用层所有鉴权与日志，直接向 MySQL 执行原生 <code>UPDATE</code> 语句。<br>
        <strong>当前目标：</strong><span id="attackTargetLabel" style="color: #38bdf8;">等待实时拉取数据库病历...</span><br>
        <span id="attackTargetSnapshot" style="font-size: 12px; color: #94a3b8;">点击下方表格任意行的「选为目标」或使用右侧下拉框即可切换演示病历，系统会在篡改前自动保存原始快照用于一键无损还原。</span>
      </div>

      <div class="btn-row">
        <button id="btnAttack" class="btn-attack" onclick="triggerAttack()">
          💥 执行恶意攻击篡改数据库
        </button>
        <button id="btnRollback" class="btn-rollback" onclick="triggerRollback()">
          🔄 一键恢复真实原始数据
        </button>
      </div>

      <div id="logBox">> 等待连接数据库并拉取实时病历...</div>
    </div>

    <!-- 场景2：自定义字段精准攻击 -->
    <div class="card">
      <div class="card-title">
        <span style="color: var(--cyan);">⌨</span>
        自定义字段精准注入篡改
      </div>
      <div style="display: grid; grid-template-columns: 1fr 1fr; gap: 10px;">
        <div class="form-group">
          <label>目标病历（实时同步自 MySQL）</label>
          <select id="customId" class="form-control" onchange="onTargetChange()">
            <option value="">正在从 MySQL 加载真实病历...</option>
          </select>
        </div>
        <div class="form-group">
          <label>目标篡改字段</label>
          <select id="customField" class="form-control" onchange="updateFieldPreview()">
            <option value="etiology">病因与诱因 (etiology - 包含过敏史)</option>
            <option value="treatment_plan">处置方案 (treatment_plan)</option>
            <option value="diagnosis">诊断结论 (diagnosis)</option>
            <option value="symptoms">主要症状 (symptoms)</option>
            <option value="onset_time">发病时间 (onset_time)</option>
            <option value="duration">病程持续 (duration)</option>
          </select>
        </div>
      </div>
      <div class="form-group">
        <label>注入内容 (Payload)</label>
        <input type="text" id="customVal" class="form-control" placeholder="输入任意需要注入数据库的恶意篡改内容..." value="【SQL注入篡改】病情完全康复，无需治疗">
        <div class="current-field-preview">
          <span id="currentFieldValText">当前数据库原值: -</span>
          <button type="button" class="btn-mini btn-mini-select" onclick="fillCurrentFieldValue()">填入当前值</button>
        </div>
      </div>
      <button id="btnCustomTamper" class="btn-custom" onclick="triggerCustomTamper()" style="width: 100%; justify-content: center;">
        ⚡ 直接向 MySQL 注入篡改内容
      </button>
    </div>
  </div>

  <!-- 实时数据库看板 -->
  <div class="table-card">
    <div class="table-header-row">
      <div class="card-title" style="margin-bottom: 0;">
        <span style="color: var(--cyan);">🗄</span>
        MySQL 实时数据监控与区块链哈希一致性对比
      </div>
      <div style="font-size: 12px; color: var(--text-muted); display: flex; align-items: center; gap: 10px;">
        <span id="syncStatusText">⏱ 正在连接数据库...</span>
        <label style="display: inline-flex; align-items: center; gap: 4px; cursor: pointer; user-select: none;">
          <input type="checkbox" id="autoRefreshToggle" checked onchange="toggleAutoRefresh()"> 自动刷新 3s
        </label>
        <button onclick="fetchRecords(true)" style="padding: 4px 10px; font-size: 11px; background: #334155; color: white;">刷新</button>
      </div>
    </div>

    <table>
      <thead>
        <tr>
          <th width="60">ID</th>
          <th width="150">病历编号</th>
          <th width="80">患者</th>
          <th>诱因与过敏史 (MySQL 真实字段)</th>
          <th>治疗处置方案 (MySQL 真实字段)</th>
          <th width="145">数据库当前指纹 (H_current)</th>
          <th width="145">链上基准指纹 (H_chain)</th>
          <th width="125" style="text-align: center;">防篡改状态</th>
          <th width="120" style="text-align: center;">快捷操作</th>
        </tr>
      </thead>
      <tbody id="recordsTbody">
        <tr><td colspan="9" style="text-align: center; color: #64748b;">正在拉取数据...</td></tr>
      </tbody>
    </table>
  </div>

  <!-- 答辩演示指南 -->
  <div class="walkthrough-card">
    <h3 style="font-size: 14px; font-weight: 700; color: var(--cyan);">💡 答辩与评审演示操作路径：</h3>
    <div class="walkthrough-steps">
      <div class="step-item">
        <div class="step-num">1</div>
        <strong>正常态查阅</strong><br>
        在主系统 (<a href="{{ frontend_url }}" target="_blank" rel="noopener noreferrer" style="color: var(--cyan);">{{ frontend_url }}</a>) 以医生或患者登录，点开病历1，可见<strong>“🛡️ 校验通过”</strong>绿色标识。
      </div>
      <div class="step-item">
        <div class="step-num">2</div>
        <strong>黑客攻击数据库</strong><br>
        回到本页面，点击<strong>【💥 执行恶意攻击篡改数据库】</strong>，将过敏史抹除并改为推注青霉素。
      </div>
      <div class="step-item">
        <div class="step-num">3</div>
        <strong>主系统高危报警</strong><br>
        回到主系统刷新并点开病历1，系统瞬间触发<strong>【🚨 高危安全警报】</strong>红色高亮提示与哈希对比！
      </div>
      <div class="step-item">
        <div class="step-num">4</div>
        <strong>一键恢复闭环</strong><br>
        在本页面点击<strong>【🔄 一键恢复真实原始数据】</strong>，主系统核验自动恢复正常，形成完整攻防证明闭环。
      </div>
    </div>
  </div>

  <script>
    const TAMPER_TOKEN = {{ tamper_token | tojson }};
    const FRONTEND_URL = {{ frontend_url | tojson }};
    let recordsCache = [];
    let selectedRecordId = null;
    let refreshTimer = null;
    let isFetching = false;
    let isMutating = false;

    function setMutationButtonsDisabled(disabled) {
      const btnAttack = document.getElementById('btnAttack');
      const btnRollback = document.getElementById('btnRollback');
      const btnCustom = document.getElementById('btnCustomTamper');
      if (disabled) {
        if (btnAttack) btnAttack.disabled = true;
        if (btnRollback) btnRollback.disabled = true;
        if (btnCustom) btnCustom.disabled = true;
      } else {
        if (btnCustom) btnCustom.disabled = false;
        updateAttackPanel();
      }
    }

    function escapeHtml(val) {
      return String(val ?? '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#39;');
    }

    function log(msg) {
      const b = document.getElementById('logBox');
      const time = new Date().toTimeString().substring(0, 8);
      const line = document.createElement('div');
      line.textContent = `[${time}] ${String(msg ?? '')}`;
      b.prepend(line);
      while (b.children.length > 50) {
        b.removeChild(b.lastChild);
      }
    }

    function getSelectedRecord() {
      return recordsCache.find(r => Number(r.id) === Number(selectedRecordId)) || null;
    }

    function updateDbStatus(connected, text, summary) {
      const dot = document.getElementById('dbStatusDot');
      const sumEl = document.getElementById('dbSummaryText');
      const syncEl = document.getElementById('syncStatusText');
      if (dot) {
        dot.classList.remove('ok', 'err');
        dot.classList.add(connected ? 'ok' : 'err');
      }
      if (sumEl) sumEl.textContent = summary;
      if (syncEl) syncEl.innerHTML = text;
    }

    function syncTargetSelect() {
      const sel = document.getElementById('customId');
      if (!sel) return;
      if (!recordsCache.length) {
        sel.innerHTML = '<option value="">当前数据库暂无可选病历</option>';
        selectedRecordId = null;
        return;
      }

      if (selectedRecordId === null || !recordsCache.some(r => Number(r.id) === Number(selectedRecordId))) {
        const demo = recordsCache.find(r => r.is_demo_target) || recordsCache[0];
        selectedRecordId = Number(demo.id);
      }

      const prevHtml = sel.dataset.sig || '';
      const sig = recordsCache.map(r => `${r.id}:${r.record_no}:${r.is_tampered ? 1 : 0}:${r.has_snapshot ? 1 : 0}`).join('|');
      if (prevHtml !== sig) {
        sel.innerHTML = recordsCache.map(r => {
          const flags = [];
          if (r.is_tampered) flags.push('已篡改');
          if (r.has_snapshot) flags.push('有快照');
          const flagText = flags.length ? ` [${flags.join('/')}]` : '';
          return `<option value="${escapeHtml(r.id)}">#${escapeHtml(r.id)} · ${escapeHtml(r.record_no)} - ${escapeHtml(r.patient_name || '未知患者')}${escapeHtml(flagText)}</option>`;
        }).join('');
        sel.dataset.sig = sig;
      }
      sel.value = String(selectedRecordId);
    }

    function updateAttackPanel() {
      const r = getSelectedRecord();
      const labelEl = document.getElementById('attackTargetLabel');
      const snapEl = document.getElementById('attackTargetSnapshot');
      const btnRollback = document.getElementById('btnRollback');
      const btnAttack = document.getElementById('btnAttack');

      if (!r) {
        labelEl.textContent = '暂无可选病历记录';
        snapEl.textContent = '请先确认 MySQL 数据库已连接且 medical_records 表中有记录。';
        btnAttack.disabled = true;
        btnRollback.disabled = true;
        return;
      }

      btnAttack.disabled = false;
      const hashStatus = r.hash_source === 'none'
        ? '无链上基准'
        : (r.is_tampered ? '检测到篡改' : '校验一致');
      labelEl.textContent = `#${r.id} (${r.record_no} · 患者: ${r.patient_name || '未知'} · ${hashStatus})`;
      if (r.has_snapshot) {
        snapEl.textContent = '已保存攻击前原始快照，点击「一键恢复真实原始数据」即可精确还原该病历。';
        btnRollback.disabled = false;
      } else {
        snapEl.textContent = '当前尚无演练前快照；执行攻击或自定义篡改后将自动保存快照以支持一键还原。';
        btnRollback.disabled = true;
      }
    }

    function updateFieldPreview() {
      const r = getSelectedRecord();
      const field = document.getElementById('customField').value;
      const el = document.getElementById('currentFieldValText');
      if (!r) {
        el.textContent = '当前数据库原值: -';
        return;
      }
      const val = String(r[field] ?? '');
      el.textContent = `当前数据库原值: ${val || '(空)'}`;
    }

    function fillCurrentFieldValue() {
      const r = getSelectedRecord();
      if (!r) return;
      const field = document.getElementById('customField').value;
      document.getElementById('customVal').value = String(r[field] ?? '');
    }

    function onTargetChange() {
      const sel = document.getElementById('customId');
      selectedRecordId = sel.value ? Number(sel.value) : null;
      updateAttackPanel();
      updateFieldPreview();
      renderTableRows();
    }

    function selectRecordById(id) {
      selectedRecordId = Number(id);
      const sel = document.getElementById('customId');
      if (sel) sel.value = String(selectedRecordId);
      updateAttackPanel();
      updateFieldPreview();
      renderTableRows();
      log(`已切换目标病历为 #${selectedRecordId}`);
    }

    function renderTableRows() {
      const tbody = document.getElementById('recordsTbody');
      if (!recordsCache.length) {
        tbody.innerHTML = '<tr><td colspan="9" style="text-align: center; color: #64748b;">当前数据库暂无病历记录</td></tr>';
        return;
      }

      tbody.innerHTML = recordsCache.map(r => {
        const isTampered = Boolean(r.is_tampered);
        const hasChainBaseline = r.hash_source !== 'none';
        let statusBadge;
        if (!hasChainBaseline) {
          statusBadge = '<span class="badge badge-warn">? 无链上基准</span>';
        } else if (isTampered) {
          statusBadge = '<span class="badge badge-tampered">🚨 存在篡改</span>';
        } else {
          statusBadge = '<span class="badge badge-safe">🛡️ 校验通过</span>';
        }

        const hashClass = !hasChainBaseline ? '' : (isTampered ? 'hash-mismatch' : 'hash-match');
        const etiologyRaw = String(r.etiology || '');
        const treatmentRaw = String(r.treatment_plan || '');
        const curHashPrefix = r.current_hash ? escapeHtml(String(r.current_hash).substring(0, 14) + '...') : '-';
        const chainHashPrefix = hasChainBaseline && r.chain_hash ? escapeHtml(String(r.chain_hash).substring(0, 14) + '...') : '待上链';
        const isSelected = Number(r.id) === Number(selectedRecordId);
        const restoreBtn = r.has_snapshot
          ? `<button type="button" class="btn-mini btn-mini-restore" onclick="triggerRollback(${Number(r.id)})">还原</button>`
          : '';

        return `
          <tr class="${isSelected ? 'row-selected' : ''}">
            <td><strong>#${escapeHtml(r.id)}</strong></td>
            <td><code>${escapeHtml(r.record_no)}</code></td>
            <td>${escapeHtml(r.patient_name || '-')}</td>
            <td style="${isTampered && etiologyRaw.includes('【已被黑客') ? 'color: #f87171; font-weight: bold;' : ''}">${escapeHtml(r.etiology || '-')}</td>
            <td style="${isTampered && treatmentRaw.includes('【已被黑客') ? 'color: #f87171; font-weight: bold;' : ''}">${escapeHtml(r.treatment_plan || '-')}</td>
            <td><span class="hash-code ${hashClass}">${curHashPrefix}</span></td>
            <td><span class="hash-code ${hasChainBaseline ? 'hash-match' : ''}">${chainHashPrefix}</span></td>
            <td style="text-align: center;">${statusBadge}</td>
            <td style="text-align: center; white-space: nowrap;">
              <button type="button" class="btn-mini btn-mini-select" onclick="selectRecordById(${Number(r.id)})">${isSelected ? '当前目标' : '选为目标'}</button>
              ${restoreBtn}
            </td>
          </tr>
        `;
      }).join('');
    }

    async function fetchRecords(manual = false) {
      if (isFetching && !manual) return;
      isFetching = true;
      try {
        const res = await fetch('/api/records', {
          headers: { 'X-Tamper-Token': TAMPER_TOKEN }
        });
        const data = await res.json().catch(() => null);
        const tbody = document.getElementById('recordsTbody');
        if (!res.ok || !Array.isArray(data)) {
          const msg = (data && data.message) ? data.message : `HTTP ${res.status} 加载失败`;
          tbody.innerHTML = `<tr><td colspan="9" style="text-align: center; color: #f87171;">${escapeHtml(msg)}</td></tr>`;
          updateDbStatus(false, `<span style="color:#f87171;">连接异常</span>`, '数据库连接失败');
          if (manual) log(`拉取失败: ${msg}`);
          return;
        }

        const wasEmpty = recordsCache.length === 0;
        recordsCache = data;
        syncTargetSelect();
        updateAttackPanel();
        updateFieldPreview();
        renderTableRows();

        const tamperedCount = recordsCache.filter(r => r.is_tampered).length;
        const snapCount = recordsCache.filter(r => r.has_snapshot).length;
        const nowStr = new Date().toTimeString().substring(0, 8);
        updateDbStatus(
          true,
          `⏱ 最后同步 ${nowStr}`,
          `已连接 · ${recordsCache.length} 条病历 / ${tamperedCount} 篡改 / ${snapCount} 快照`
        );
        if (wasEmpty && recordsCache.length > 0) {
          log(`已实时连接 MySQL，加载 ${recordsCache.length} 条真实病历记录`);
        } else if (manual) {
          log(`手动刷新完成：共 ${recordsCache.length} 条病历，${tamperedCount} 条存在篡改`);
        }
      } catch (err) {
        console.error(err);
        const tbody = document.getElementById('recordsTbody');
        const msg = err && err.message ? err.message : '网络请求异常';
        tbody.innerHTML = `<tr><td colspan="9" style="text-align: center; color: #f87171;">无法连接控制台后端: ${escapeHtml(msg)}</td></tr>`;
        updateDbStatus(false, `<span style="color:#f87171;">后端不可达</span>`, '连接断开');
      } finally {
        isFetching = false;
      }
    }

    async function triggerAttack() {
      if (isMutating) return;
      const target = getSelectedRecord();
      if (!target) { alert('当前没有可攻击的目标病历'); return; }
      if (!confirm(`确定要绕过 API 直接篡改病历 #${target.id} (${target.record_no}) 吗？`)) return;
      isMutating = true;
      setMutationButtonsDisabled(true);
      log(`正在发起数据库注入攻击：UPDATE medical_records SET etiology=... WHERE id=${target.id}`);
      try {
        const res = await fetch('/api/attack', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'X-Tamper-Token': TAMPER_TOKEN },
          body: JSON.stringify({ id: Number(target.id) })
        });
        const data = await res.json().catch(() => ({ message: '响应解析失败' }));
        log(data.message);
        await fetchRecords();
        if (res.ok) {
          alert(`💥 攻击成功！病历 #${target.id} (${target.record_no}) 已被篡改！请前往主系统 (${FRONTEND_URL}) 查看。`);
        } else {
          alert(data.message || '操作失败');
        }
      } catch (err) {
        const msg = `攻击请求网络异常: ${err && err.message ? err.message : err}`;
        log(msg);
        alert(msg);
      } finally {
        isMutating = false;
        setMutationButtonsDisabled(false);
      }
    }

    async function triggerRollback(explicitId) {
      if (isMutating) return;
      const targetId = explicitId !== undefined ? Number(explicitId) : (selectedRecordId !== null ? Number(selectedRecordId) : null);
      if (!targetId) { alert('请先选择需要还原的病历'); return; }
      isMutating = true;
      setMutationButtonsDisabled(true);
      log(`正在执行数据还原操作：恢复病历 #${targetId} 为攻击前快照...`);
      try {
        const res = await fetch('/api/rollback', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'X-Tamper-Token': TAMPER_TOKEN },
          body: JSON.stringify({ id: targetId })
        });
        const data = await res.json().catch(() => ({ message: '响应解析失败' }));
        log(data.message);
        await fetchRecords();
        if (res.ok) {
          alert(`✅ 还原成功！病历 #${targetId} 已恢复原始数据！`);
        } else {
          alert(data.message || '操作失败');
        }
      } catch (err) {
        const msg = `还原请求网络异常: ${err && err.message ? err.message : err}`;
        log(msg);
        alert(msg);
      } finally {
        isMutating = false;
        setMutationButtonsDisabled(false);
      }
    }

    async function triggerCustomTamper() {
      if (isMutating) return;
      const id = document.getElementById('customId').value;
      const field = document.getElementById('customField').value;
      const val = document.getElementById('customVal').value;

      if (!id) { alert('请先选择目标病历'); return; }
      if (!val) { alert('请输入篡改内容'); return; }
      isMutating = true;
      setMutationButtonsDisabled(true);
      log(`正在注入篡改: ID=${id}, Field=${field}, Payload="${val}"`);
      try {
        const res = await fetch('/api/custom_tamper', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', 'X-Tamper-Token': TAMPER_TOKEN },
          body: JSON.stringify({ id: Number(id), field, value: val })
        });
        const data = await res.json().catch(() => ({ message: '响应解析失败' }));
        log(data.message);
        await fetchRecords();
        alert(data.message);
      } catch (err) {
        const msg = `自定义篡改请求网络异常: ${err && err.message ? err.message : err}`;
        log(msg);
        alert(msg);
      } finally {
        isMutating = false;
        setMutationButtonsDisabled(false);
      }
    }

    function toggleAutoRefresh() {
      const enabled = document.getElementById('autoRefreshToggle').checked;
      if (refreshTimer) {
        clearInterval(refreshTimer);
        refreshTimer = null;
      }
      if (enabled) {
        refreshTimer = setInterval(() => fetchRecords(false), 3000);
      }
    }

    fetchRecords();
    toggleAutoRefresh();
  </script>
</body>
</html>
"""

@app.route('/')
def index():
    return render_template_string(
        HTML_TEMPLATE,
        tamper_token=TAMPER_SESSION_TOKEN,
        db_target=DB_TARGET_LABEL,
        frontend_url=FRONTEND_URL,
    )


@app.route('/api/status', methods=['GET'])
def api_status():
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
def get_records():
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
            files_by_record = {}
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
def attack():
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
        'message': f"🚨 [ATTACK SUCCESS] 攻击完成！病历 #{target['id']} ({target['record_no']}) 的临床诱因、诊断与处置方案已在底层 MySQL 数据库中被直接篡改！"
    })

@app.route('/api/rollback', methods=['POST'])
def rollback():
    auth_err = _require_tamper_token()
    if auth_err is not None:
        return auth_err
    body = request.get_json(silent=True)
    req_id = body.get('id') if isinstance(body, dict) else None
    if req_id is not None:
        try:
            tid = int(req_id)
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
                return jsonify({
                    'code': 400,
                    'ok': False,
                    'error': f"未找到病历 #{target_id} ({target['record_no']}) 的演练前原始快照，已拒绝使用默认基准覆盖以免损坏真实病历数据",
                    'message': f"未找到病历 #{target_id} ({target['record_no']}) 的演练前原始快照，已拒绝使用默认基准覆盖以免损坏真实病历数据",
                }), 400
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
        'message': f"✅ [ROLLBACK SUCCESS] 还原完成！已依据动态攻击前快照将病历 #{target['id']} ({target['record_no']}) 重置为原始医疗数据！"
    })

@app.route('/api/custom_tamper', methods=['POST'])
def custom_tamper():
    auth_err = _require_tamper_token()
    if auth_err is not None:
        return auth_err
    raw_data = request.get_json(silent=True)
    data = raw_data if isinstance(raw_data, dict) else {}
    try:
        rec_id = int(data.get('id'))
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
    sql = allowed_field_sql.get(field)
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
        'message': f'⚡ [INJECTION SUCCESS] 已直接篡改记录 ID={rec_id} 的字段 {field}！'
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
