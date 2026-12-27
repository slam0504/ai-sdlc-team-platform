-- Allow 'skipped' status on optional Plan clarification questions (PostgreSQL 16+)
-- Pure idempotent DDL only; never modifies 001..005 migrations.

ALTER TABLE plan_questions
    DROP CONSTRAINT IF EXISTS chk_plan_questions_status;

ALTER TABLE plan_questions
    ADD CONSTRAINT chk_plan_questions_status CHECK (status IN ('pending', 'answered', 'skipped'));
