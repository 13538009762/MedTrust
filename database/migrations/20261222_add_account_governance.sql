-- MedTrust 账号治理迁移：实名信息变更审批工单表 + 离职注销归档字段
-- 执行方式：幂等执行（应用启动时 GORM AutoMigrate 也会同步创建）

-- 1. users 表补充离职/停用原因、时间与备注列（幂等判断 INFORMATION_SCHEMA）
SET @db := DATABASE();

SET @sql := IF(
  (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS WHERE TABLE_SCHEMA = @db AND TABLE_NAME = 'users' AND COLUMN_NAME = 'deactivated_reason') = 0,
  'ALTER TABLE `users` ADD COLUMN `deactivated_reason` VARCHAR(64) NOT NULL DEFAULT '''' COMMENT ''停用/注销原因: RESIGNED, ADMIN_DISABLED''',
  'SELECT 1'
);
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @sql := IF(
  (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS WHERE TABLE_SCHEMA = @db AND TABLE_NAME = 'users' AND COLUMN_NAME = 'deactivated_at') = 0,
  'ALTER TABLE `users` ADD COLUMN `deactivated_at` DATETIME NULL COMMENT ''停用/离职注销时间''',
  'SELECT 1'
);
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

SET @sql := IF(
  (SELECT COUNT(*) FROM INFORMATION_SCHEMA.COLUMNS WHERE TABLE_SCHEMA = @db AND TABLE_NAME = 'users' AND COLUMN_NAME = 'deactivation_note') = 0,
  'ALTER TABLE `users` ADD COLUMN `deactivation_note` VARCHAR(255) NOT NULL DEFAULT '''' COMMENT ''离职交接或停用备注''',
  'SELECT 1'
);
PREPARE stmt FROM @sql; EXECUTE stmt; DEALLOCATE PREPARE stmt;

-- 2. 创建实名信息变更与离职注销审批工单表
CREATE TABLE IF NOT EXISTS `account_change_requests` (
  `id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键',
  `request_no` VARCHAR(64) NOT NULL COMMENT '审批工单号',
  `user_id` BIGINT UNSIGNED NOT NULL COMMENT '申请人用户ID',
  `user_role` VARCHAR(20) NOT NULL DEFAULT '' COMMENT '申请人角色',
  `hospital_id` BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '所属机构ID',
  `request_type` VARCHAR(32) NOT NULL COMMENT '工单类型: IDENTITY_UPDATE, RESIGNATION_DEACTIVATE',
  `old_real_name` VARCHAR(50) NOT NULL DEFAULT '' COMMENT '变更前姓名',
  `new_real_name` VARCHAR(50) NOT NULL DEFAULT '' COMMENT '变更后姓名',
  `old_id_card` VARCHAR(20) NOT NULL DEFAULT '' COMMENT '变更前身份证号',
  `new_id_card` VARCHAR(20) NOT NULL DEFAULT '' COMMENT '变更后身份证号',
  `reason` VARCHAR(500) NOT NULL DEFAULT '' COMMENT '申请原因',
  `proof_note` VARCHAR(255) NOT NULL DEFAULT '' COMMENT '证明材料编号/说明',
  `handover_note` VARCHAR(500) NOT NULL DEFAULT '' COMMENT '离职交接说明',
  `status` VARCHAR(20) NOT NULL DEFAULT 'PENDING' COMMENT '状态: PENDING, APPROVED, REJECTED, CANCELLED',
  `reviewer_id` BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '审批人ID',
  `reviewer_name` VARCHAR(50) NOT NULL DEFAULT '' COMMENT '审批人姓名',
  `review_comment` VARCHAR(500) NOT NULL DEFAULT '' COMMENT '审批意见',
  `reviewed_at` DATETIME NULL COMMENT '审批时间',
  `fabric_tx_id` VARCHAR(128) NOT NULL DEFAULT '' COMMENT '链上存证TxID',
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_acr_request_no` (`request_no`),
  KEY `idx_acr_user_status` (`user_id`, `status`),
  KEY `idx_acr_status_created` (`status`, `created_at`),
  KEY `idx_acr_hospital_id` (`hospital_id`),
  KEY `idx_acr_request_type` (`request_type`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='执业/监管账号实名变更与离职注销审批工单表';
