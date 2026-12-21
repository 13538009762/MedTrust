-- Migration: 20261218_split_technician_role.sql
-- Purpose: Split medical technician accounts (tech_*) from 'doctor' into dedicated role 'technician'
--          under the MedTrust five-role model (doctor, technician, patient, supervisor, admin).
-- Safe & Idempotent: users.role is already VARCHAR(20); no ENUM table rebuild is required.

ALTER TABLE `users`
    MODIFY COLUMN `role` varchar(20) DEFAULT NULL COMMENT '角色: doctor, technician, patient, admin, supervisor';

UPDATE `users`
   SET `role` = 'technician',
       `updated_at` = CURRENT_TIMESTAMP
 WHERE `role` = 'doctor'
   AND LOWER(TRIM(`username`)) LIKE 'tech!_%' ESCAPE '!';

-- Post-migration verification:
-- SELECT id, user_no, username, real_name, role, hospital_id, department_id
--   FROM `users`
--  WHERE `role` = 'technician'
--  ORDER BY `id`;

-- Rollback SQL (manual execution only if reverting to the legacy 4-role model):
-- ALTER TABLE `users`
--     MODIFY COLUMN `role` varchar(20) DEFAULT NULL COMMENT '角色: doctor, patient, admin, supervisor';
-- UPDATE `users`
--    SET `role` = 'doctor',
--        `updated_at` = CURRENT_TIMESTAMP
--  WHERE `role` = 'technician'
--    AND LOWER(TRIM(`username`)) LIKE 'tech!_%' ESCAPE '!';
