-- Migration: Add composite performance indexes across hot query tables (idempotent)
-- Safe re-runnable migration using INFORMATION_SCHEMA.STATISTICS check

DROP PROCEDURE IF EXISTS medtrust_add_idx_if_missing;
DELIMITER $$
CREATE PROCEDURE medtrust_add_idx_if_missing(
    IN p_table VARCHAR(64),
    IN p_index VARCHAR(64),
    IN p_cols VARCHAR(255)
)
BEGIN
    IF EXISTS (
        SELECT 1 FROM INFORMATION_SCHEMA.TABLES
        WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = p_table
    ) AND NOT EXISTS (
        SELECT 1 FROM INFORMATION_SCHEMA.STATISTICS
        WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = p_table AND INDEX_NAME = p_index
    ) THEN
        SET @ddl = CONCAT('ALTER TABLE `', p_table, '` ADD INDEX `', p_index, '` (', p_cols, ')');
        PREPARE stmt FROM @ddl;
        EXECUTE stmt;
        DEALLOCATE PREPARE stmt;
    END IF;
END$$
DELIMITER ;

CALL medtrust_add_idx_if_missing('audit_logs', 'idx_audit_user_op_res_time', '`user_id`, `operation_type`, `result`, `created_at`');
CALL medtrust_add_idx_if_missing('audit_logs', 'idx_audit_risk_time', '`risk_level`, `created_at`');

CALL medtrust_add_idx_if_missing('emergency_access_events', 'idx_emg_doc_pat_rec_time', '`doctor_id`, `patient_id`, `record_id`, `created_at`');
CALL medtrust_add_idx_if_missing('emergency_access_events', 'idx_emg_pat_feedback', '`patient_id`, `patient_feedback`');

CALL medtrust_add_idx_if_missing('authorizations', 'idx_auth_scope_target_status_time', '`scope_type`, `auth_target_type`, `status`, `end_time`');
CALL medtrust_add_idx_if_missing('authorizations', 'idx_auth_patient_status_time', '`patient_id`, `status`, `start_time`, `end_time`');

CALL medtrust_add_idx_if_missing('access_requests', 'idx_req_patient_status_time', '`patient_id`, `status`, `created_at`');
CALL medtrust_add_idx_if_missing('access_requests', 'idx_req_status_expire', '`status`, `expire_at`');

CALL medtrust_add_idx_if_missing('medical_exam_orders', 'idx_exam_hosp_status', '`hospital_id`, `status`');
CALL medtrust_add_idx_if_missing('medical_exam_orders', 'idx_exam_ipfs_cid', '`ipfs_cid`');

CALL medtrust_add_idx_if_missing('medical_records', 'idx_rec_patient_created', '`patient_id`, `created_at`');
CALL medtrust_add_idx_if_missing('medical_records', 'idx_rec_status_sync', '`status`, `sync_status`');

DROP PROCEDURE IF EXISTS medtrust_add_idx_if_missing;
