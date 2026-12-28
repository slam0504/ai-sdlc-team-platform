-- Rollback Stage 2 Plan-level Coding Agent Delegation & Spec Snapshots

DROP INDEX IF EXISTS idx_plan_spec_snapshots_plan_ver;
DROP TABLE IF EXISTS plan_spec_snapshots;

DROP INDEX IF EXISTS idx_plan_delegations_applied_nodes_gin;
DROP INDEX IF EXISTS idx_plan_delegations_bu_status;
DROP INDEX IF EXISTS idx_plan_delegations_bu_plan_owner;
DROP INDEX IF EXISTS uq_plan_delegations_active_owner;
DROP TABLE IF EXISTS plan_delegations;
