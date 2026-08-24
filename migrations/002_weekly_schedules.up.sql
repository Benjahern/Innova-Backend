-- Tenant-aware candidate keys used by the composite foreign keys below.
ALTER TABLE users
    ADD CONSTRAINT uq_users_company_user UNIQUE (company_id, user_id);

ALTER TABLE work_shifts
    ADD CONSTRAINT uq_work_shifts_company_shift UNIQUE (company_id, shift_id);

CREATE TABLE weekly_schedules (
    schedule_id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    company_id UUID NOT NULL,
    week_start DATE NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'draft',
    version BIGINT NOT NULL DEFAULT 1,
    validated_version BIGINT,
    validated_limit_minutes INTEGER,
    validated_at TIMESTAMP WITH TIME ZONE,
    validated_by UUID,
    published_at TIMESTAMP WITH TIME ZONE,
    published_by UUID,
    created_by UUID NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),

    CONSTRAINT fk_weekly_schedules_company
        FOREIGN KEY (company_id) REFERENCES companies(company_id) ON DELETE CASCADE,
    CONSTRAINT fk_weekly_schedules_created_by
        FOREIGN KEY (company_id, created_by)
        REFERENCES users(company_id, user_id) ON DELETE RESTRICT,
    CONSTRAINT fk_weekly_schedules_validated_by
        FOREIGN KEY (company_id, validated_by)
        REFERENCES users(company_id, user_id) ON DELETE RESTRICT,
    CONSTRAINT fk_weekly_schedules_published_by
        FOREIGN KEY (company_id, published_by)
        REFERENCES users(company_id, user_id) ON DELETE RESTRICT,
    CONSTRAINT chk_weekly_schedules_status
        CHECK (status IN ('draft', 'invalid', 'validated', 'published')),
    CONSTRAINT chk_weekly_schedules_week_start_monday
        CHECK (EXTRACT(ISODOW FROM week_start) = 1),
    CONSTRAINT chk_weekly_schedules_version
        CHECK (version >= 1),
    CONSTRAINT chk_weekly_schedules_validated_version
        CHECK (validated_version IS NULL OR validated_version >= 1),
    CONSTRAINT chk_weekly_schedules_validated_limit
        CHECK (validated_limit_minutes IS NULL OR validated_limit_minutes > 0),
    CONSTRAINT uq_weekly_schedules_company_week
        UNIQUE (company_id, week_start),
    CONSTRAINT uq_weekly_schedules_company_schedule
        UNIQUE (company_id, schedule_id)
);

CREATE TABLE weekly_schedule_assignments (
    assignment_id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    schedule_id UUID NOT NULL,
    company_id UUID NOT NULL,
    user_id UUID NOT NULL,
    shift_id UUID NOT NULL,
    work_date DATE NOT NULL,
    start_time TIME NOT NULL,
    end_time TIME NOT NULL,
    lunch_start TIME,
    lunch_end TIME,
    effective_minutes INTEGER NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),

    CONSTRAINT fk_weekly_schedule_assignments_schedule
        FOREIGN KEY (company_id, schedule_id)
        REFERENCES weekly_schedules(company_id, schedule_id) ON DELETE CASCADE,
    CONSTRAINT fk_weekly_schedule_assignments_user
        FOREIGN KEY (company_id, user_id)
        REFERENCES users(company_id, user_id) ON DELETE RESTRICT,
    CONSTRAINT fk_weekly_schedule_assignments_shift
        FOREIGN KEY (company_id, shift_id)
        REFERENCES work_shifts(company_id, shift_id) ON DELETE RESTRICT,
    CONSTRAINT chk_weekly_schedule_assignments_lunch_pair
        CHECK ((lunch_start IS NULL) = (lunch_end IS NULL)),
    CONSTRAINT chk_weekly_schedule_assignments_effective_minutes
        CHECK (effective_minutes > 0 AND effective_minutes <= 1440),
    CONSTRAINT uq_weekly_schedule_assignments_worker_date
        UNIQUE (schedule_id, user_id, work_date)
);

CREATE INDEX idx_weekly_schedules_company_status_week
    ON weekly_schedules(company_id, status, week_start);

CREATE INDEX idx_weekly_schedule_assignments_company_schedule
    ON weekly_schedule_assignments(company_id, schedule_id);

CREATE INDEX idx_weekly_schedule_assignments_company_user_date
    ON weekly_schedule_assignments(company_id, user_id, work_date);

CREATE INDEX idx_weekly_schedule_assignments_company_shift
    ON weekly_schedule_assignments(company_id, shift_id);
