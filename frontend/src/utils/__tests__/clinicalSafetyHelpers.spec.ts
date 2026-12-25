import { describe, it, expect } from 'vitest'
import {
  resolveCertChainBadge,
  isAuditAllowedResult,
  isAuditInterceptedResult,
  formatPatientAuditResult,
  formatPatientAuditOperation,
  formatAuditRiskLevel,
  formatPatientAuditTarget,
  isSelfRoutineListQuery,
  isMaskedClinicalValue,
  isRealClinicalValue,
  formatTimelineAad,
  resolveTopologyNodeInfo,
} from '../clinicalSafetyHelpers'

describe('clinicalSafetyHelpers', () => {
  describe('resolveCertChainBadge', () => {
    it('returns tampered danger state when is_tampered is true', () => {
      const badge = resolveCertChainBadge({
        is_tampered: true,
        fabric_tx_id: 'tx123',
        verified: true,
      })
      expect(badge.tagType).toBe('danger')
      expect(badge.tagLabel).toBe('链上比对异常')
      expect(badge.pdfBannerType).toBe('danger')
      expect(badge.isAnchored).toBe(false)
    })

    it('returns verified success state when fabric_tx_id exists with verified/cid/hash', () => {
      const withVerified = resolveCertChainBadge({
        fabric_tx_id: 'tx123',
        verified: true,
      })
      expect(withVerified.tagType).toBe('success')
      expect(withVerified.tagLabel).toBe('联盟链共识已上链')
      expect(withVerified.consensusText).toBe('Raft (etcdraft) 已确认')
      expect(withVerified.pdfBannerLabel).toBe('密文解密验证通过')
      expect(withVerified.isAnchored).toBe(true)

      const withFileCid = resolveCertChainBadge({
        fabric_tx_id: 'tx456',
        files: [{ id: 1, ipfs_cid: 'QmAbc' }],
      })
      expect(withFileCid.tagType).toBe('success')
      expect(withFileCid.isAnchored).toBe(true)
    })

    it('returns anchored pending-review warning when only fabric_tx_id exists', () => {
      const badge = resolveCertChainBadge({ fabric_tx_id: 'tx789' })
      expect(badge.tagType).toBe('warning')
      expect(badge.tagLabel).toBe('已上链 · 待复核')
      expect(badge.pdfBannerType).toBe('warning')
      expect(badge.isAnchored).toBe(true)
    })

    it('returns unanchored warning draft state when no tx_id exists', () => {
      const badge = resolveCertChainBadge({})
      expect(badge.tagType).toBe('warning')
      expect(badge.tagLabel).toBe('待同步上链')
      expect(badge.pdfBannerLabel).toBe('院内明文预览（待同步上链）')
      expect(badge.isAnchored).toBe(false)
    })
  })

  describe('patient audit helpers', () => {
    it('classifies SUCCESS and ALLOWED as allowed and INTERCEPTED/DENIED/BLOCKED as intercepted', () => {
      expect(isAuditAllowedResult('SUCCESS')).toBe(true)
      expect(isAuditAllowedResult('ALLOWED')).toBe(true)
      expect(isAuditAllowedResult('allowed')).toBe(true)
      expect(isAuditAllowedResult('INTERCEPTED')).toBe(false)

      expect(isAuditInterceptedResult('INTERCEPTED')).toBe(true)
      expect(isAuditInterceptedResult('DENIED')).toBe(true)
      expect(isAuditInterceptedResult('BLOCKED')).toBe(true)
      expect(isAuditInterceptedResult('ALLOWED')).toBe(false)

      expect(formatPatientAuditResult('ALLOWED')).toBe('已放行')
      expect(formatPatientAuditResult('SUCCESS')).toBe('已放行')
      expect(formatPatientAuditResult('INTERCEPTED')).toBe('已拦截')
      expect(formatPatientAuditResult('PENDING_CHAIN_ANCHOR')).toBe('存证补偿中')
    })

    it('maps raw audit operation types and risk levels to friendly Chinese', () => {
      expect(formatPatientAuditOperation('LIST_RECORDS')).toBe('查询病历列表')
      expect(formatPatientAuditOperation('KEY_UNLOCK_SUCCESS')).toBe('现场密钥解锁')
      expect(formatPatientAuditOperation('ACCESS_PRECHECK')).toBe('跨院调阅预检')
      expect(formatPatientAuditOperation('ACCESS_EVALUATE')).toBe('权限网关评估')
      expect(formatPatientAuditOperation('LOGIN')).toBe('账号登录')
      expect(formatPatientAuditOperation('LOGOUT')).toBe('退出登录')
      expect(formatPatientAuditOperation('BREAK_GLASS_BATCH')).toBe('急救破窗调阅')

      expect(formatAuditRiskLevel('LOW')).toBe('低风险')
      expect(formatAuditRiskLevel('MEDIUM')).toBe('中风险')
      expect(formatAuditRiskLevel('HIGH')).toBe('高风险')
      expect(formatAuditRiskLevel('CRITICAL')).toBe('极高风险')
    })

    it('formats targets without leaking internal primary keys like PAT_4', () => {
      expect(formatPatientAuditTarget('RECORD', 'PAT_4')).toBe('医疗病历档案')
      expect(formatPatientAuditTarget('RECORD', '42')).toBe('医疗病历档案')
      expect(formatPatientAuditTarget('RECORD', 'ENC20261221001')).toBe('医疗病历档案 (ENC20261221001)')
      expect(formatPatientAuditTarget('CONSENT', 'MR-100')).toBe('跨院授权记录 (MR-100)')
    })

    it('detects self routine LIST_RECORDS queries accurately', () => {
      expect(
        isSelfRoutineListQuery(
          { operation_type: 'LIST_RECORDS', result: 'ALLOWED', user_id: 4, operator_name: '张三' },
          4,
          '张三',
        ),
      ).toBe(true)
      expect(
        isSelfRoutineListQuery(
          { operation_type: 'LIST_RECORDS', result: 'SUCCESS', user_id: 9, operator_name: '李医生' },
          4,
          '张三',
        ),
      ).toBe(false)
      expect(
        isSelfRoutineListQuery(
          { operation_type: 'KEY_UNLOCK_SUCCESS', result: 'ALLOWED', user_id: 4, operator_name: '张三' },
          4,
          '张三',
        ),
      ).toBe(false)
    })
  })

  describe('timeline masking and AAD helpers', () => {
    it('identifies masked and placeholder strings as non-real values', () => {
      expect(isMaskedClinicalValue('【未取得患者授权】')).toBe(true)
      expect(isMaskedClinicalValue('【受控访问限制·未授权掩码】')).toBe(true)
      expect(isRealClinicalValue('【未取得患者授权】')).toBe(false)
      expect(isRealClinicalValue('—')).toBe(false)
      expect(isRealClinicalValue('未录入')).toBe(false)
      expect(isRealClinicalValue('原发性高血压')).toBe(true)
    })

    it('masks patient_id in AAD when patient_name is absent or masked', () => {
      expect(formatTimelineAad({ patient_id: 6299, patient_name: '', record_no: 'ENC001' })).toBe(
        'patient:***|record:ENC001',
      )
      expect(
        formatTimelineAad({ patient_id: 6299, patient_name: '【已脱敏】', record_no: 'ENC001' }),
      ).toBe('patient:***|record:ENC001')
      expect(formatTimelineAad({ patient_id: 4, patient_name: '张三', record_no: 'ENC001' })).toBe(
        'patient:4|record:ENC001',
      )
    })
  })

  describe('resolveTopologyNodeInfo', () => {
    it('uses real gateway metadata for the directly probed node and marks other members honestly', () => {
      const org1 = resolveTopologyNodeInfo({ id: 1, name: '第一医院' }, 0, {
        mode: 'fabric',
        connected: true,
        peer: 'peer0.org1.example.com',
        gateway_msp_id: 'Org1MSP',
        gateway_endpoint: 'localhost:7051',
        gateway_tls_enabled: true,
      })
      expect(org1.peer).toBe('peer0.org1.example.com (localhost:7051)')
      expect(org1.dotClass).toBe('dot-green')
      expect(org1.isIndependentPeer).toBe(true)
      expect(org1.tlsVersion).toContain('TLS 已启用')

      const org2 = resolveTopologyNodeInfo({ id: 2, name: '第二医院' }, 1, {
        mode: 'fabric',
        connected: true,
        peer: 'peer0.org1.example.com',
        gateway_msp_id: 'Org1MSP',
        gateway_endpoint: 'localhost:7051',
        gateway_tls_enabled: true,
      })
      expect(org2.peer).toContain('未配置逐节点独立探活')
      expect(org2.peer).not.toContain('9051')
      expect(org2.dotClass).toBe('dot-amber')
      expect(org2.isIndependentPeer).toBe(false)

      const org3 = resolveTopologyNodeInfo({ id: 3, name: '第三医院' }, 2, {
        mode: 'fabric',
        connected: true,
        gateway_msp_id: 'Org1MSP',
      })
      expect(org3.peer).toContain('共享通道接入')
      expect(org3.dotClass).toBe('dot-amber')
      expect(org3.isIndependentPeer).toBe(false)
    })

    it('handles mock and offline modes accurately', () => {
      const mockNode = resolveTopologyNodeInfo({ id: 1, name: '第一医院' }, 0, {
        mode: 'mock',
        connected: false,
      })
      expect(mockNode.dotClass).toBe('dot-amber')
      expect(mockNode.statusLabel).toContain('模拟账本')
      expect(mockNode.tlsVersion).toContain('无 TLS')

      const offlineNode = resolveTopologyNodeInfo({ id: 1, name: '第一医院' }, 0, {
        mode: 'fabric',
        connected: false,
        gateway_msp_id: 'Org1MSP',
      })
      expect(offlineNode.dotClass).toBe('dot-red')
      expect(offlineNode.statusLabel).toContain('离线')
    })
  })
})
