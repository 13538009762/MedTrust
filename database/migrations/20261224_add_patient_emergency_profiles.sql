-- MedTrust 增量迁移：新增患者急救健康档案表（含最新编辑人身份快照）
CREATE TABLE IF NOT EXISTS `patient_emergency_profiles` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `patient_id` bigint unsigned NOT NULL,
  `blood_type` varchar(32) NOT NULL DEFAULT '',
  `allergies` varchar(500) NOT NULL DEFAULT '',
  `chronic_diseases` varchar(500) NOT NULL DEFAULT '',
  `emergency_contact` varchar(64) NOT NULL DEFAULT '',
  `emergency_phone` varchar(32) NOT NULL DEFAULT '',
  `updated_by_user_id` bigint unsigned NOT NULL DEFAULT '0',
  `updated_by_name` varchar(64) NOT NULL DEFAULT '',
  `updated_by_role` varchar(20) NOT NULL DEFAULT '',
  `updated_by_title` varchar(50) NOT NULL DEFAULT '',
  `updated_by_hospital` varchar(128) NOT NULL DEFAULT '',
  `updated_by_department` varchar(64) NOT NULL DEFAULT '',
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_patient_emergency_profiles_patient_id` (`patient_id`),
  KEY `idx_patient_emergency_profiles_updated_by_user_id` (`updated_by_user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
