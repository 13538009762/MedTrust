# -*- coding: utf-8 -*-
import sys
import pymysql

from server import (
    DB_CONFIG,
    DB_TARGET_LABEL,
    SNAPSHOT_FIELDS,
    TAMPERED_RECORD_1,
    _capture_snapshot_if_absent,
    _delete_snapshot,
    _get_snapshot,
    _is_production_env,
    _select_demo_target_row,
    compute_hash,
    compute_hash_v2,
    get_db as _server_get_db,
    load_chain_hash_with_source,
)

if hasattr(sys.stdout, 'reconfigure'):
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')


def _guard_production():
    if _is_production_env():
        print('[ERROR] 生产环境 (APP_ENV=production) 严禁运行 tamper_cli 攻防演练工具！', file=sys.stderr)
        sys.exit(1)


def get_db():
    _guard_production()
    return _server_get_db()


def _resolve_target(cur, target_id=None):
    if target_id is not None:
        tid = int(target_id)
        if tid <= 0:
            raise ValueError('病历 ID 必须为正整数')
        cur.execute('SELECT id, record_no FROM medical_records WHERE id = %s', (tid,))
        return cur.fetchone()
    return _select_demo_target_row(cur)


def do_status():
    conn = get_db()
    try:
        with conn.cursor(pymysql.cursors.DictCursor) as cur:
            cur.execute('''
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
            ''')
            rows = cur.fetchall()
            files_by_record = {}
            rec_ids = [int(r['id']) for r in rows if r.get('id') is not None]
            if rec_ids:
                placeholders = ','.join(['%s'] * len(rec_ids))
                cur.execute(
                    f'SELECT record_id, file_hash, ipfs_cid, file_name FROM medical_files WHERE record_id IN ({placeholders})',
                    tuple(rec_ids),
                )
                for frow in cur.fetchall() or []:
                    files_by_record.setdefault(int(frow['record_id']), []).append(frow)
    finally:
        conn.close()

    print('=' * 80)
    print(f'         MedTrust MySQL ({DB_TARGET_LABEL}) 病历存盘状态与 v1/v2 哈希检测')
    print('=' * 80)
    for r in rows:
        file_hash = r.get('file_hash') or ''
        h_v1 = compute_hash(r, file_hash)
        h_v2 = compute_hash_v2(r, file_hash, files_by_record.get(int(r['id']), []))
        chain_hash, hash_source = load_chain_hash_with_source(r['record_no'], h_v2)
        matched = (chain_hash == h_v2) or (chain_hash == h_v1)
        is_tampered = (hash_source != 'none') and bool(chain_hash) and (not matched)
        if hash_source == 'none':
            status_tag = '⏳ [无链上基准]'
        elif is_tampered:
            status_tag = '🚨 [已遭恶意篡改]'
        else:
            status_tag = '🛡️ [校验通过]'
        print(f"\n病历 ID: {r['id']} | 编号: {r['record_no']} | 患者: {r.get('patient_name')} | 状态: {status_tag}")
        print(f"  - 诱因/过敏史: {r.get('etiology')}")
        print(f"  - 治疗方案:     {r.get('treatment_plan')}")
        print(f"  - 当前计算哈希(v2): {h_v2}")
        print(f"  - 链上基准哈希({hash_source}): {chain_hash or '无'}")


def do_attack(target_id=None):
    conn = get_db()
    try:
        with conn.cursor(pymysql.cursors.DictCursor) as cur:
            target = _resolve_target(cur, target_id)
            if not target:
                print('[ERROR] 未找到可演示篡改的病历记录', file=sys.stderr)
                sys.exit(1)
            tid = int(target['id'])
            _capture_snapshot_if_absent(cur, tid)
            cur.execute('''
                UPDATE medical_records
                SET etiology = %s, treatment_plan = %s, diagnosis = %s
                WHERE id = %s
            ''', (TAMPERED_RECORD_1['etiology'], TAMPERED_RECORD_1['treatment_plan'], TAMPERED_RECORD_1['diagnosis'], tid))
    finally:
        conn.close()

    print('\n' + '!' * 70)
    print('🚨 [ATTACK SUCCESS] 攻击完成！已直接绕过 API 修改 MySQL 数据库！')
    print(f"   - 目标记录: ID={target['id']} ({target['record_no']})")
    print('   - 原始快照已自动保存，可执行 rollback 命令精确还原')
    print('   - 预期结果: 在 MedTrust 前端打开该病历将立即触发高危篡改告警！')
    print('!' * 70 + '\n')


def do_rollback(target_id=None):
    conn = get_db()
    try:
        with conn.cursor(pymysql.cursors.DictCursor) as cur:
            target = _resolve_target(cur, target_id)
            if not target:
                print('[ERROR] 未找到需要还原的病历记录', file=sys.stderr)
                sys.exit(1)
            tid = int(target['id'])
            snap = _get_snapshot(tid)
            if not (isinstance(snap, dict) and snap):
                print(f"[ERROR] 未找到病历 #{tid} ({target['record_no']}) 的演练前原始快照，已拒绝覆盖数据库！", file=sys.stderr)
                sys.exit(1)
            set_clause = ', '.join(f'{col} = %s' for col in SNAPSHOT_FIELDS)
            vals = [snap.get(col) for col in SNAPSHOT_FIELDS] + [tid]
            cur.execute(f'UPDATE medical_records SET {set_clause} WHERE id = %s', tuple(vals))
            _delete_snapshot(tid)
    finally:
        conn.close()

    print('\n' + '=' * 70)
    print('✅ [RESTORE SUCCESS] 恢复完成！已依据动态攻击前快照无损还原数据库！')
    print(f"   - 目标记录: ID={target['id']} ({target['record_no']})")
    print('   - 预期结果: 在 MedTrust 前端再次核验该病历将恢复绿色通过！')
    print('=' * 70 + '\n')


def main():
    _guard_production()
    if len(sys.argv) < 2:
        print('用法:')
        print('  python tamper_cli.py status            # 查看数据库病历当前状态与 v1/v2 哈希')
        print('  python tamper_cli.py attack [id]       # 攻击数据库：保存快照并篡改目标病历')
        print('  python tamper_cli.py rollback [id]     # 恢复数据库：按快照无损还原目标病历')
        return

    cmd = sys.argv[1].lower()
    target_id = sys.argv[2] if len(sys.argv) >= 3 else None
    if cmd == 'status':
        do_status()
    elif cmd == 'attack':
        do_attack(target_id)
    elif cmd in ('rollback', 'restore'):
        do_rollback(target_id)
    else:
        print(f'未知命令: {cmd}')


if __name__ == '__main__':
    main()
