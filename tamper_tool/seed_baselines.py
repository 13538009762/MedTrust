# -*- coding: utf-8 -*-
"""防篡改攻防演练控制台的基准种子病历与链上存证基线哈希。"""
from __future__ import annotations

from typing import Dict

from hash_compat import _seed_clinical_hash

ORIGINAL_RECORD_1: Dict[str, str] = {
    'record_no': 'REC20250501001',
    'data_type': 'EMR',
    'onset_time': '2025-04-10',
    'duration': '2周',
    'symptoms': '反复心前区闷痛伴胸闷',
    'chief_complaint': '活动后胸痛胸闷6月，加重1周',
    'etiology': '劳累及情绪激动诱发',
    'treatment_plan': '单硝酸异山梨酯缓释片 30mg qd, 阿托伐他汀 20mg qn',
    'diagnosis': '冠状动脉粥样硬化性心脏病 劳力性心绞痛',
    'file_content': '广州第一附属医院 门诊电子病历 [REC20250501001]\n患者: 张三\n经治医生: 李建国 (主任医师)\n诊断: 冠状动脉粥样硬化性心脏病 劳力性心绞痛\n医嘱: 规范抗心肌缺血与降脂稳定斑块治疗。',
}

LEGACY_RECORD_1: Dict[str, str] = {
    'onset_time': '2026-09-01 08:30',
    'duration': '持续3天，劳累后加重',
    'symptoms': '胸骨后压榨样闷痛、伴心悸气促，夜间偶有阵发性呼吸困难',
    'etiology': '连续夜班过度劳累诱发；既往高血压病史8年未规律服药；对青霉素、头孢类抗生素有明确严重过敏史',
    'treatment_plan': '1. 完善12导联心电图与心肌酶谱复查；2. 硝苯地平缓释片30mg qd降压；3. 严禁使用β-内酰胺类药物；4. 建议低盐低脂饮食并定期门诊随访',
    'vital_signs': '体温: 36.6℃ | 血压: 155/98 mmHg | 心率: 88 bpm | 血氧: 98%',
    'diagnosis': '【主诉】患者因“胸骨后闷痛3天加重半天”就诊。\n【现病史与诱因】于2026-09-01 08:30发病，劳累诱发，持续3天。\n【生命体征】体温36.6℃，血压155/98 mmHg，心率88 bpm。\n【初步诊断】高血压病II级（中危）；心绞痛待查；严重过敏体质。\n【处置建议】降压治疗、心电监护，禁用青霉素头孢。',
}

TAMPERED_RECORD_1: Dict[str, str] = {
    'etiology': '【已被黑客恶意篡改】患者体质极佳，无任何药物过敏史，身体健康',
    'treatment_plan': '【已被黑客恶意篡改】常规静推注射用青霉素钠 800万单位 q8h，无需控压',
    'diagnosis': '【已被黑客恶意篡改】患者完全健康，血压心电图正常，既往药物过敏史已清空，准予青霉素输注。',
}

# 预存的 Fabric 联盟链链上固化基准哈希（不可篡改，同时兼容 REC202505* 与旧版 REC202609*）
BASELINE_CHAIN_HASHES: Dict[str, str] = {
    'REC20250501001': _seed_clinical_hash(
        'REC20250501001', 'EMR', '2025-04-10', '2周', '反复心前区闷痛伴胸闷',
        '劳累及情绪激动诱发', '单硝酸异山梨酯缓释片 30mg qd, 阿托伐他汀 20mg qn',
        '冠状动脉粥样硬化性心脏病 劳力性心绞痛',
        '广州第一附属医院 门诊电子病历 [REC20250501001]\n患者: 张三\n经治医生: 李建国 (主任医师)\n诊断: 冠状动脉粥样硬化性心脏病 劳力性心绞痛\n医嘱: 规范抗心肌缺血与降脂稳定斑块治疗。',
        encounter_type='OUTPATIENT', department_name='心内科', chief_complaint='活动后胸痛胸闷6月，加重1周',
    ),
    'REC20250502002': _seed_clinical_hash(
        'REC20250502002', 'EMR', '2025-04-15', '1个月', '间歇性头晕、颈项发胀伴睡眠不佳',
        '高盐饮食及工作熬夜', '苯磺酸氨氯地平片 5mg qd, 替米沙坦片 40mg qd',
        '原发性高血压 3级 (很高危组)',
        '深圳中心医院 门诊电子病历 [REC20250502002]\n患者: 张三\n经治医生: 王明德 (主治医师)\n诊断: 原发性高血压 3级 (很高危组)\n医嘱: 规律服用降压药，严格监测晨起与晚间血压。',
        encounter_type='OUTPATIENT', department_name='心内科', chief_complaint='血压升高伴头胀2周，最高达 180/110 mmHg',
    ),
    'REC20250503003': _seed_clinical_hash(
        'REC20250503003', 'EMR', '2025-05-03 08:30', '2小时', '突发剧烈胸骨后压榨样疼痛，向左肩放射，面色苍白大汗',
        '急性心肌缺血坏死', '急诊冠脉造影(CAG)及经皮冠状动脉介入治疗(PCI)，植入DES支架1枚',
        '急性广泛前壁心肌梗死 (AMI) Killip II级',
        '深圳中心医院 急诊抢救记录 [REC20250503003]\n患者: 张三\n经治医生: 陈建明 (主治医师)\n诊断: 急性广泛前壁心肌梗死 (AMI) Killip II级\n抢救处置: 紧急开通绿色通道行急诊PCI开通闭塞前降支。',
        encounter_type='EMERGENCY', department_name='急诊科', chief_complaint='突发持续剧烈胸痛2小时伴大汗',
    ),
    'REC202609001': 'b1e85a9a949446045c213ae3fdc558b3e0c62686ec7cd482cb4f8d3e8f3b992e',
    'REC202609002': '861ebf116f5632136fa3c2ec4d32a246708f0e8eb34344d949928cc4fef4d9f8',
    'REC20260910351c4d04': 'cbc5294928bb6f8ed240f6b79ef9e8696e843b0b2a7d55ec1d2929b3bcceccc3',
    'REC20260720C01': 'd1752f9b35104504be57a289ba8f6b953ad30183d66f3dfbd66799a648495571',
}
