import type { AgentType } from '../types/api';

export const NODE_TYPES = [
  'promise',
  'goal',
  'plan',
  'plan_input',
  'strategy',
  'business_model',
  'segment',
  'offer',
  'channel',
  'assumption',
  'mechanism',
  'feature',
  'spec',
  'api',
  'database',
  'integration',
  'build',
] as const;

export const EDGE_TYPES = [
  'supports',
  'implements',
  'depends_on',
  'validated_by',
  'contradicts',
] as const;

export const GATE_IDS = [
  'Gate1',
  'Gate2',
  'TCA',
  'Gate3',
  'promise_change',
  'drop_paying_customer',
] as const;

export const GATE_BINDINGS_PLACEHOLDERS: Record<string, string> = {
  Gate1: '範例：{"spec_manifest": "sha256:...", "base_commit": "<40-hex-commit>"}',
  Gate2:
    '範例：{"spec_manifest": "sha256:...", "plan": "sha256:...", "base_commit": "<40-hex-commit>", "risk_policy": "standard", "permission_manifest": "mcp:read"}',
  promise_change:
    '範例：{"promise_version_digest": "sha256:...", "impact_graph_digest": "sha256:...", "why_context_snapshot": "sha256:..."}',
};

export const DEFAULT_GATE_BINDINGS_PLACEHOLDER = '範例：{"summary_digest": "sha256:..."}';

export const AGENT_TYPES: Array<{ value: AgentType; label: string }> = [
  { value: 'claude_code', label: 'Claude Code (.mcp.json)' },
  { value: 'codex', label: 'Codex CLI (config.toml)' },
  { value: 'gemini_cli', label: 'Gemini CLI (settings.json)' },
  { value: 'cursor', label: 'Cursor (.cursor/mcp.json)' },
  { value: 'custom_mcp', label: 'Custom MCP (mcp-client-config.json)' },
];

export const ALL_MCP_TOOLS: string[] = [
  'promise.read',
  'goal.get_snapshot',
  'spec.propose',
  'goal.start',
  'taskrun.submit_evidence',
  'gate.request_approval',
];

export const SEED_ACCOUNTS = [
  { email: 'dev.builder@example.com', label: 'Alex (Builder · bu-alpha)' },
  { email: 'eason.seller@example.com', label: 'Eason (Seller · bu-alpha)' },
  { email: 'uria.buowner@example.com', label: 'Uria (BU Owner · 全 BU)' },
  { email: 'audit.viewer@example.com', label: 'Riley (Auditor · 唯讀)' },
] as const;
