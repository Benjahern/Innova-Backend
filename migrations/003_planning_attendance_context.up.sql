ALTER TABLE companies
    ADD COLUMN timezone VARCHAR(100) NOT NULL DEFAULT 'America/Santiago';

ALTER TABLE attendance_logs
    ADD COLUMN company_id UUID,
    ADD COLUMN planning_state VARCHAR(50) NOT NULL DEFAULT 'legacy_unknown',
    ADD COLUMN planning_assignment_id UUID,
    ADD COLUMN lateness_evaluated BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE attendance_logs AS attendance
SET company_id = users.company_id
FROM users
WHERE users.user_id = attendance.user_id
  AND attendance.company_id IS NULL;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM attendance_logs
        WHERE company_id IS NULL
    ) THEN
        RAISE EXCEPTION 'No se pudo determinar la empresa de todos los registros de asistencia existentes';
    END IF;
END
$$;

-- Compatibilidad transitoria: AttendanceLogRepository aún no envía company_id.
-- Una migración posterior debe completar cualquier fila transitoria y establecer
-- esta columna como NOT NULL después de actualizar el repositorio.
COMMENT ON COLUMN attendance_logs.company_id IS
    'Contexto tenant de asistencia; nullable temporalmente por compatibilidad legacy. Una migración posterior debe establecer NOT NULL.';

ALTER TABLE attendance_logs
    ADD CONSTRAINT chk_attendance_logs_planning_state
        CHECK (planning_state IN (
            'legacy_unknown',
            'planned',
            'unassigned_in_published_schedule',
            'no_published_schedule'
        )),
    ADD CONSTRAINT chk_attendance_logs_planning_context
        CHECK (
            (
                planning_state = 'planned'
                AND planning_assignment_id IS NOT NULL
                AND company_id IS NOT NULL
            )
            OR
            (
                planning_state <> 'planned'
                AND planning_assignment_id IS NULL
            )
        ),
    ADD CONSTRAINT fk_attendance_logs_company_user
        FOREIGN KEY (company_id, user_id)
        REFERENCES users(company_id, user_id)
        ON DELETE CASCADE;

ALTER TABLE weekly_schedule_assignments
    ADD CONSTRAINT uq_weekly_schedule_assignments_company_assignment_user
        UNIQUE (company_id, assignment_id, user_id);

ALTER TABLE attendance_logs
    ADD CONSTRAINT fk_attendance_logs_planning_assignment
        FOREIGN KEY (company_id, planning_assignment_id, user_id)
        REFERENCES weekly_schedule_assignments(company_id, assignment_id, user_id)
        ON DELETE RESTRICT;

CREATE INDEX idx_attendance_logs_company_planning_state
    ON attendance_logs(company_id, planning_state);

CREATE INDEX idx_attendance_logs_planning_assignment_id
    ON attendance_logs(planning_assignment_id)
    WHERE planning_assignment_id IS NOT NULL;
