# Refactor Baseline Metrics: simplify-flexibility-refactor

- **Base Commit**: `0fcbc18` (`main`)
- **Recorded At**: `2026-12-24 08:25:00 +08:00`

## Key Counters
PROD_LINES=14931
TEST_LINES=17636
TEST_COUNT=125
FE_SRC_LINES=3035
FE_E2E_LINES=1291

## Duplicate Symbol Counts (Non-Test Go)
- `ExecuteIdempotent`: 2
- `wrapConflictError`: 3
- `canonicalJSON`: 2
- `ifMatchPattern`: 4
- `parseIfMatchVersion`: 1（`backend/internal/application/agentbridge/service.go:1732`，另 `backend/internal/adapters/httpapi/decision_handler.go:736` 有 `parseWriteHeaders`）
- `handleWriteWithIdempotency`: 2
- `appendNodeEvents|appendGateEvents`: 2
- `writeProblem|WriteProblem`: 2
- `platform.New(Logger|TxManager|HTTPClient|HTTPServer|HealthRegistry|UUID|MCPServer)` total calls: 31

## Largest Production Files (>400 lines)
- `backend/internal/application/agentbridge/service.go`: 1986
- `backend/internal/adapters/httpapi/decision_handler.go`: 1306
- `backend/internal/application/gate/service.go`: 1044
- `backend/internal/application/decision/service.go`: 793
- `backend/internal/adapters/postgres/eventstore.go`: 628
- `backend/internal/domain/decision/aggregate.go`: 572
- `backend/internal/adapters/httpapi/gate_handler.go`: 520
- `backend/internal/domain/gate/aggregate.go`: 518
- `backend/internal/adapters/httpapi/auth_handler.go`: 450
- `backend/cmd/server/main.go`: 446
- `backend/internal/application/authsvc/service.go`: 441
- `backend/internal/adapters/postgres/decision_repo.go`: 420
- `backend/internal/adapters/postgres/auth_store.go`: 414
- `frontend/src/components/AgentBridgeView.tsx`: 670
- `frontend/src/styles/workbench.css`: 472
- `frontend/src/App.tsx`: 467
- `frontend/src/components/DecisionBoardView.tsx`: 460

## Largest Test Files (>1000 lines)
- `backend/internal/adapters/httpapi/p2_auth_gate_regression_test.go`: 3668
- `backend/internal/adapters/httpapi/decision_regression_test.go`: 1751
- `backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go`: 1656
- `backend/internal/adapters/httpapi/p4_agent_mcp_test.go`: 1227
- `backend/internal/adapters/httpapi/p2_auth_gate_test.go`: 1156
