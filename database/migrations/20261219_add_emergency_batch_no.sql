-- Migration: 20261219_add_emergency_batch_no.sql
-- Purpose: Add batch_no column and index to emergency_access_events for batch break-glass
--          burst deduplication (DOC-11) and batch patient objection/notification grouping (PAT-04).
-- Safe & Idempotent: Checks INFORMATION_SCHEMA before altering table or adding index.

SET @col_exists := (
  SELECT COUNT(*)
    FROM INFORMATION_SCHEMA.COLUMNS
   WHERE TABLE_SCHEMA = DATABASE()
     AND TABLE_NAME = 'emergency_access_events'
     AND COLUMN_NAME = 'batch_no'
);
SET @add_col_sql := IF(
  @col_exists = 0,
  'ALTER TABLE `emergency_access_events` ADD COLUMN `batch_no` VARCHAR(64) DEFAULT '''' COMMENT ''批量紧急破窗批次号'' AFTER `event_no`',
  'SELECT ''column batch_no already exists'' AS info'
);
PREPARE stmt_col FROM @add_col_sql;
EXECUTE stmt_col;
DEALLOCATE PREPARE stmt_col;

SET @idx_exists := (
  SELECT COUNT(*)
    FROM INFORMATION_SCHEMA.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE()
     AND TABLE_NAME = 'emergency_access_events'
     AND INDEX_NAME = 'idx_emergency_access_events_batch_no'
);
SET @add_idx_sql := IF(
  @idx_exists = 0,
  'CREATE INDEX `idx_emergency_access_events_batch_no` ON `emergency_access_events` (`batch_no`)',
  'SELECT ''index idx_emergency_access_events_batch_no already exists'' AS info'
);
PREPARE stmt_idx FROM @add_idx_sql;
EXECUTE stmt_idx;
DEALLOCATE PREPARE stmt_idx;
