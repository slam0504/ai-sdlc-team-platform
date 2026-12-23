# 測試清單：第一階段團隊協作平台 MVP（S1MVP）

| 案例 ID | 測試識別 | 原始檔 |
|---|---|---|
| S1MVP_S02_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_1_EventStoreHashChainAndImmutability | backend/internal/adapters/httpapi/p1_eventstore_test.go |
| S1MVP_S02_2 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency | backend/internal/adapters/httpapi/p1_eventstore_test.go |
| S1MVP_S02_3 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection | backend/internal/adapters/httpapi/p1_eventstore_test.go |
| S1MVP_S01_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_1_GmailOIDCLoginAndMockDirectorySession | backend/internal/adapters/httpapi/p2_auth_gate_test.go |
| S1MVP_S01_2 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_2_UnknownOrDisabledGmailRejected403 | backend/internal/adapters/httpapi/p2_auth_gate_test.go |
| S1MVP_S01_3 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_3_AgentPATIssuanceHashingAndImmediateRevocation | backend/internal/adapters/httpapi/p2_auth_gate_test.go |
| S1MVP_S01_4 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_4_OIDCInvalidSignatureUnverifiedEmailAndJWKSFailure | backend/internal/adapters/httpapi/p2_auth_gate_test.go |
| S1MVP_S03_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_1_LowRiskSellerConfirmAndUpstreamStalePropagation | backend/internal/adapters/httpapi/p2_auth_gate_test.go |
| S1MVP_S03_2 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_2_HighRiskGateSoDAndDropPayingCustomerApproval | backend/internal/adapters/httpapi/p2_auth_gate_test.go |
| S1MVP_S03_3 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate::TestS1MVP_S03_3_DropPayingCustomerBoundary | backend/internal/domain/gate/p2_drop_boundary_test.go |
| S1MVP_S04_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_1_CrossBUAndGroupPrePromptACLIsolation | backend/internal/adapters/httpapi/p3_collab_ai_test.go |
| S1MVP_S04_2 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_2_SwappableProviderMockToOpenAICompatible | backend/internal/adapters/httpapi/p3_collab_ai_test.go |
| S1MVP_S04_3 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_3_UpstreamLLMFailure503AndZeroBUForbidden403 | backend/internal/adapters/httpapi/p3_collab_ai_test.go |
| S1MVP_S05_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage | backend/internal/adapters/httpapi/p4_agent_mcp_test.go |
| S1MVP_S05_2 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403 | backend/internal/adapters/httpapi/p4_agent_mcp_test.go |
| S1MVP_S06_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution | backend/internal/adapters/httpapi/p4_agent_mcp_test.go |
| S1MVP_S06_2 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence | backend/internal/adapters/httpapi/p4_agent_mcp_test.go |
| S1MVP_S07_1 | stage1-mvp.spec.ts::S1MVP_S07_1_WebControlPlaneE2E | frontend/e2e/stage1-mvp.spec.ts |
| S1MVP_S07_2 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS1MVP_S07_2_DockerComposeStackHealthAndRouting | backend/internal/e2e/p5_docker_compose_test.go |
