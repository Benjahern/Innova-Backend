DROP TABLE IF EXISTS weekly_schedule_assignments;
DROP TABLE IF EXISTS weekly_schedules;

ALTER TABLE work_shifts
    DROP CONSTRAINT IF EXISTS uq_work_shifts_company_shift;

ALTER TABLE users
    DROP CONSTRAINT IF EXISTS uq_users_company_user;
