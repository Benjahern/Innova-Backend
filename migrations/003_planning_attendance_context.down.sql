DROP INDEX IF EXISTS idx_attendance_logs_planning_assignment_id;
DROP INDEX IF EXISTS idx_attendance_logs_company_planning_state;

ALTER TABLE attendance_logs
    DROP CONSTRAINT IF EXISTS fk_attendance_logs_planning_assignment,
    DROP CONSTRAINT IF EXISTS fk_attendance_logs_company_user,
    DROP CONSTRAINT IF EXISTS chk_attendance_logs_planning_context,
    DROP CONSTRAINT IF EXISTS chk_attendance_logs_planning_state;

ALTER TABLE weekly_schedule_assignments
    DROP CONSTRAINT IF EXISTS uq_weekly_schedule_assignments_company_assignment_user;

ALTER TABLE attendance_logs
    DROP COLUMN IF EXISTS planning_assignment_id,
    DROP COLUMN IF EXISTS planning_state,
    DROP COLUMN IF EXISTS lateness_evaluated,
    DROP COLUMN IF EXISTS company_id;

ALTER TABLE companies
    DROP COLUMN IF EXISTS timezone;
