import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { ApiProblemError, apiClient, isAbortError } from '../api/client';
import type {
  AgentProfile,
  AgentTokenMeta,
  AgentType,
  DecisionNode,
  HandoffPackage,
  OutputFormat,
} from '../types/api';
import { ProblemAlert } from './ProblemAlert';

const AGENT_TYPES: Array<{ value: AgentType; label: string }> = [
  { value: 'claude_code', label: 'Claude Code (.mcp.json)' },
  { value: 'codex', label: 'Codex CLI (config.toml)' },
  { value: 'gemini_cli', label: 'Gemini CLI (settings.json)' },
  { value: 'cursor', label: 'Cursor (.cursor/mcp.json)' },
  { value: 'custom_mcp', label: 'Custom MCP (mcp-client-config.json)' },
];

const ALL_MCP_TOOLS = [
  'promise.read',
  'goal.get_snapshot',
  'spec.propose',
  'goal.start',
  'taskrun.submit_evidence',
  'gate.request_approval',
];

type LoadStatus = 'loading' | 'loaded' | 'error';

function toApiProblemError(err: unknown): ApiProblemError {
  if (err instanceof ApiProblemError) return err;
  return new ApiProblemError({
    status: 0,
    title: '請求失敗',
    detail: err instanceof Error ? err.message : String(err),
  });
}

interface AgentBridgeViewProps {
  buId: string;
  nodes: DecisionNode[];
  initialNodeId?: string;
}

export function AgentBridgeView({ buId, nodes, initialNodeId }: AgentBridgeViewProps) {
  const [profile, setProfile] = useState<AgentProfile | null>(null);
  const [profileLoadStatus, setProfileLoadStatus] = useState<LoadStatus>('loading');
  const [profileError, setProfileError] = useState<ApiProblemError | null>(null);
  const [agentType, setAgentType] = useState<AgentType>('claude_code');
  const [workspaceTpl, setWorkspaceTpl] = useState('~/workspace/{bu_id}');
  const [outputFormat, setOutputFormat] = useState<OutputFormat>('markdown');
  const [enabledTools, setEnabledTools] = useState<string[]>(ALL_MCP_TOOLS);

  const [tokens, setTokens] = useState<AgentTokenMeta[]>([]);
  const [tokensLoadStatus, setTokensLoadStatus] = useState<LoadStatus>('loading');
  const [tokensError, setTokensError] = useState<ApiProblemError | null>(null);
  const [patName, setPatName] = useState('');
  const [scopeRead, setScopeRead] = useState(true);
  const [scopeWrite, setScopeWrite] = useState(false);
  // Plaintext PAT must live ONLY in React component state, never in storage or logs.
  const [oneTimePat, setOneTimePat] = useState<string | null>(null);
  const [copiedPat, setCopiedPat] = useState(false);

  const [selectedNodeId, setSelectedNodeId] = useState(initialNodeId || '');
  const [handoff, setHandoff] = useState<HandoffPackage | null>(null);

  const [profileBusy, setProfileBusy] = useState(false);
  const [tokenBusy, setTokenBusy] = useState(false);
  const [handoffBusy, setHandoffBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [statusMsg, setStatusMsg] = useState('');

  const profileLoadAbortRef = useRef<AbortController | null>(null);
  const profileVersionRef = useRef(0);
  const tokensListAbortRef = useRef<AbortController | null>(null);
  const tokensListVersionRef = useRef(0);
  const profileAbortRef = useRef<AbortController | null>(null);
  const tokenAbortRef = useRef<AbortController | null>(null);
  const tokenEpochRef = useRef(0);
  const handoffAbortRef = useRef<AbortController | null>(null);
  const handoffEpochRef = useRef(0);

  const effectiveNodeId =
    (selectedNodeId && nodes.some((n) => n.node_id === selectedNodeId) ? selectedNodeId : '') ||
    nodes[0]?.node_id ||
    '';

  const invalidateProfileLoad = useCallback(() => {
    profileVersionRef.current += 1;
    profileLoadAbortRef.current?.abort();
    profileLoadAbortRef.current = null;
  }, []);

  const invalidateTokensList = useCallback(() => {
    tokensListVersionRef.current += 1;
    tokensListAbortRef.current?.abort();
    tokensListAbortRef.current = null;
  }, []);

  const loadProfile = useCallback(async () => {
    profileLoadAbortRef.current?.abort();
    const controller = new AbortController();
    profileLoadAbortRef.current = controller;
    profileVersionRef.current += 1;
    const reqVer = profileVersionRef.current;

    setProfileLoadStatus('loading');
    setProfileError(null);
    try {
      const prof = await apiClient.getAgentProfile(controller.signal);
      if (controller.signal.aborted || profileVersionRef.current !== reqVer) return;
      setProfile(prof);
      setAgentType(prof.agent_type);
      setWorkspaceTpl(prof.workspace_path_template || '~/workspace/{bu_id}');
      setOutputFormat(prof.output_format || 'markdown');
      setEnabledTools(prof.enabled_tools?.length ? prof.enabled_tools : ALL_MCP_TOOLS);
      setProfileLoadStatus('loaded');
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted || profileVersionRef.current !== reqVer) return;
      setProfileError(toApiProblemError(err));
      setProfileLoadStatus('error');
    }
  }, []);

  const refreshTokens = useCallback(async (showLoading = false) => {
    tokensListAbortRef.current?.abort();
    const controller = new AbortController();
    tokensListAbortRef.current = controller;
    tokensListVersionRef.current += 1;
    const reqVer = tokensListVersionRef.current;

    if (showLoading) {
      setTokensLoadStatus('loading');
    }
    setTokensError(null);
    try {
      const tokRes = await apiClient.listAgentTokens(controller.signal);
      if (controller.signal.aborted || tokensListVersionRef.current !== reqVer) return;
      setTokens(tokRes.items || []);
      setTokensLoadStatus('loaded');
      setTokensError(null);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted || tokensListVersionRef.current !== reqVer) return;
      setTokensError(toApiProblemError(err));
      setTokensLoadStatus('error');
    }
  }, []);

  const loadTokens = useCallback(async () => {
    await refreshTokens(true);
  }, [refreshTokens]);

  const cancelAndClearHandoff = useCallback(() => {
    handoffEpochRef.current += 1;
    handoffAbortRef.current?.abort();
    handoffAbortRef.current = null;
    setHandoffBusy(false);
    setHandoff(null);
  }, []);

  useEffect(() => {
    void loadProfile();
    void loadTokens();
    return () => {
      profileVersionRef.current += 1;
      tokensListVersionRef.current += 1;
      profileLoadAbortRef.current?.abort();
      tokensListAbortRef.current?.abort();
      profileAbortRef.current?.abort();
      tokenAbortRef.current?.abort();
      handoffAbortRef.current?.abort();
      setOneTimePat(null);
    };
  }, [loadProfile, loadTokens]);

  useEffect(() => {
    cancelAndClearHandoff();
  }, [buId, effectiveNodeId, cancelAndClearHandoff]);

  useEffect(() => {
    if (initialNodeId) {
      setSelectedNodeId(initialNodeId);
      cancelAndClearHandoff();
    }
  }, [initialNodeId, cancelAndClearHandoff]);

  function toggleTool(tool: string) {
    setEnabledTools((prev) => (prev.includes(tool) ? prev.filter((t) => t !== tool) : [...prev, tool]));
  }

  async function handleSaveProfile(e: FormEvent) {
    e.preventDefault();
    if (profileLoadStatus !== 'loaded' || !profile || enabledTools.length === 0) return;

    invalidateProfileLoad();
    profileAbortRef.current?.abort();
    const controller = new AbortController();
    profileAbortRef.current = controller;
    let activeVer = profileVersionRef.current;

    setError(null);
    setStatusMsg('');
    setProfileBusy(true);
    try {
      await apiClient.updateAgentProfile(
        {
          agent_type: agentType,
          workspace_path_template: workspaceTpl.trim(),
          output_format: outputFormat,
          enabled_tools: enabledTools,
          custom_config: profile.custom_config ?? {},
        },
        controller.signal,
      );
      if (controller.signal.aborted || profileVersionRef.current !== activeVer) return;
      invalidateProfileLoad();
      activeVer = profileVersionRef.current;

      const persisted = await apiClient.getAgentProfile(controller.signal);
      if (controller.signal.aborted || profileVersionRef.current !== activeVer) return;
      setProfile(persisted);
      setAgentType(persisted.agent_type);
      setWorkspaceTpl(persisted.workspace_path_template);
      setOutputFormat(persisted.output_format);
      setEnabledTools(persisted.enabled_tools);
      setProfileLoadStatus('loaded');
      setProfileError(null);
      cancelAndClearHandoff();
      setStatusMsg(`已持久化偏好設定：${persisted.agent_type}`);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted || profileVersionRef.current !== activeVer) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted && profileVersionRef.current === activeVer) {
        setProfileBusy(false);
      }
    }
  }

  async function handleIssueToken(e: FormEvent) {
    e.preventDefault();
    invalidateTokensList();

    tokenAbortRef.current?.abort();
    const controller = new AbortController();
    tokenAbortRef.current = controller;
    tokenEpochRef.current += 1;
    const reqEpoch = tokenEpochRef.current;

    const scopes: string[] = [];
    if (scopeRead) scopes.push('mcp:read');
    if (scopeWrite) scopes.push('mcp:write');
    setError(null);
    setCopiedPat(false);
    setTokenBusy(true);
    try {
      const issued = await apiClient.issueAgentToken(
        {
          name: patName.trim(),
          scopes,
        },
        controller.signal,
      );
      if (controller.signal.aborted || tokenEpochRef.current !== reqEpoch) return;
      invalidateTokensList();

      setOneTimePat(issued.token);
      setPatName('');
      await refreshTokens(false);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted || tokenEpochRef.current !== reqEpoch) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted && tokenEpochRef.current === reqEpoch) {
        setTokenBusy(false);
      }
    }
  }

  async function handleRevokeToken(tokenId: string) {
    invalidateTokensList();

    tokenAbortRef.current?.abort();
    const controller = new AbortController();
    tokenAbortRef.current = controller;
    tokenEpochRef.current += 1;
    const reqEpoch = tokenEpochRef.current;

    setError(null);
    setTokenBusy(true);
    try {
      await apiClient.revokeAgentToken(tokenId, controller.signal);
      if (controller.signal.aborted || tokenEpochRef.current !== reqEpoch) return;
      invalidateTokensList();

      await refreshTokens(false);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted || tokenEpochRef.current !== reqEpoch) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted && tokenEpochRef.current === reqEpoch) {
        setTokenBusy(false);
      }
    }
  }

  async function handleGenerateHandoff() {
    if (!buId || !effectiveNodeId) return;
    handoffAbortRef.current?.abort();
    const controller = new AbortController();
    handoffAbortRef.current = controller;
    handoffEpochRef.current += 1;
    const reqEpoch = handoffEpochRef.current;

    setError(null);
    setHandoffBusy(true);
    try {
      const pkg = await apiClient.getHandoffPackage(buId, effectiveNodeId, undefined, controller.signal);
      if (controller.signal.aborted || handoffEpochRef.current !== reqEpoch) return;
      setHandoff(pkg);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted || handoffEpochRef.current !== reqEpoch) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted && handoffEpochRef.current === reqEpoch) {
        setHandoffBusy(false);
      }
    }
  }

  async function handleCopyPat() {
    if (!oneTimePat) return;
    try {
      await navigator.clipboard.writeText(oneTimePat);
      setCopiedPat(true);
    } catch {
      setCopiedPat(false);
    }
  }

  const profileFormDisabled = profileBusy || profileLoadStatus !== 'loaded' || profile === null;

  return (
    <div className="form-stack">
      <ProblemAlert error={error} />

      <div className="grid-2">
        <div className="form-stack">
          <section className="panel">
            <div className="panel-header">
              <h2 className="panel-title">個人 AI Agent 偏好設定</h2>
              <span className="badge" data-testid="agent-profile-status">
                {profileLoadStatus === 'loaded' && profile
                  ? `目前設定：${profile.agent_type}`
                  : profileLoadStatus === 'error'
                    ? '偏好載入失敗'
                    : '載入中...'}
              </span>
            </div>
            {statusMsg ? <div className="alert alert-ok" style={{ marginBottom: 12 }}>{statusMsg}</div> : null}

            {profileLoadStatus === 'loading' ? (
              <div className="brand-subtitle">載入個人 AI Agent 偏好設定中...</div>
            ) : (
              <div className="form-stack">
                {profileLoadStatus === 'error' ? (
                  <div className="form-stack">
                    <ProblemAlert error={profileError} testId="agent-profile-error" />
                    <div>
                      <button
                        type="button"
                        className="btn btn-sm"
                        data-testid="retry-agent-profile-btn"
                        onClick={() => void loadProfile()}
                      >
                        重新載入偏好
                      </button>
                    </div>
                  </div>
                ) : null}

                <form className="form-stack" onSubmit={handleSaveProfile}>
                  <div className="field">
                    <label className="field-label" htmlFor="agent-type-select">
                      個人 Agent 類型
                    </label>
                    <select
                      id="agent-type-select"
                      data-testid="agent-type-select"
                      className="select"
                      value={agentType}
                      disabled={profileFormDisabled}
                      onChange={(e) => setAgentType(e.target.value as AgentType)}
                    >
                      {AGENT_TYPES.map((t) => (
                        <option key={t.value} value={t.value}>
                          {t.label}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="field">
                    <label className="field-label" htmlFor="agent-workspace-input">
                      本機工作目錄範本
                    </label>
                    <input
                      id="agent-workspace-input"
                      data-testid="agent-workspace-input"
                      className="input mono"
                      value={workspaceTpl}
                      disabled={profileFormDisabled}
                      onChange={(e) => setWorkspaceTpl(e.target.value)}
                    />
                  </div>

                  <div className="field">
                    <label className="field-label" htmlFor="agent-output-format-select">
                      交接包工作簡報輸出格式
                    </label>
                    <select
                      id="agent-output-format-select"
                      data-testid="agent-output-format-select"
                      className="select"
                      value={outputFormat}
                      disabled={profileFormDisabled}
                      onChange={(e) => setOutputFormat(e.target.value as OutputFormat)}
                    >
                      <option value="markdown">markdown</option>
                      <option value="json">json</option>
                    </select>
                  </div>

                  <div className="field">
                    <div className="field-label">啟用 MCP 工具清單</div>
                    <div className="checkbox-grid">
                      {ALL_MCP_TOOLS.map((tool) => (
                        <label key={tool} className="checkbox-item">
                          <input
                            type="checkbox"
                            checked={enabledTools.includes(tool)}
                            disabled={profileFormDisabled}
                            onChange={() => toggleTool(tool)}
                          />
                          <span className="mono">{tool}</span>
                        </label>
                      ))}
                    </div>
                    {enabledTools.length === 0 ? (
                      <div className="alert alert-warn" data-testid="agent-tools-empty-warning">
                        至少須勾選一項 MCP 工具
                      </div>
                    ) : null}
                  </div>

                  <button
                    type="submit"
                    className="btn btn-primary"
                    data-testid="save-agent-profile-btn"
                    disabled={profileFormDisabled || enabledTools.length === 0}
                  >
                    儲存偏好
                  </button>
                </form>
              </div>
            )}
          </section>

          <section className="panel">
            <div className="panel-header">
              <h2 className="panel-title">個人 Agent PAT 權杖管理</h2>
            </div>

            {oneTimePat ? (
              <div className="alert alert-warn form-stack" data-testid="pat-plaintext-banner" style={{ marginBottom: 14 }}>
                <strong>此明文權杖僅顯示一次，請立即複製保存</strong>
                <div className="mono" data-testid="pat-plaintext-value" style={{ wordBreak: 'break-all' }}>
                  {oneTimePat}
                </div>
                <div className="row-actions">
                  <button type="button" className="btn btn-sm" onClick={() => void handleCopyPat()}>
                    {copiedPat ? '已複製' : '複製權杖'}
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm"
                    data-testid="pat-plaintext-close-btn"
                    onClick={() => setOneTimePat(null)}
                  >
                    關閉提示
                  </button>
                </div>
              </div>
            ) : null}

            <form className="form-stack" onSubmit={handleIssueToken}>
              <div className="field">
                <label className="field-label" htmlFor="pat-name-input">
                  權杖名稱
                </label>
                <input
                  id="pat-name-input"
                  data-testid="pat-name-input"
                  className="input"
                  required
                  placeholder="例：my-macbook-codex"
                  value={patName}
                  onChange={(e) => setPatName(e.target.value)}
                />
              </div>
              <div className="row-actions">
                <label className="checkbox-item">
                  <input
                    type="checkbox"
                    data-testid="pat-scope-mcp-read"
                    checked={scopeRead}
                    onChange={(e) => setScopeRead(e.target.checked)}
                  />
                  <span className="mono">mcp:read</span>
                </label>
                <label className="checkbox-item">
                  <input
                    type="checkbox"
                    data-testid="pat-scope-mcp-write"
                    checked={scopeWrite}
                    onChange={(e) => setScopeWrite(e.target.checked)}
                  />
                  <span className="mono">mcp:write</span>
                </label>
              </div>
              <button
                type="submit"
                className="btn btn-primary"
                data-testid="issue-pat-btn"
                disabled={tokenBusy}
              >
                核發個人權杖
              </button>
            </form>

            <div className="card-list" data-testid="pat-list" style={{ marginTop: 14 }}>
              {tokensLoadStatus === 'loading' ? (
                <div className="brand-subtitle">載入個人權杖清單中...</div>
              ) : tokensLoadStatus === 'error' ? (
                <div className="form-stack">
                  <ProblemAlert error={tokensError} testId="agent-tokens-error" />
                  <div>
                    <button
                      type="button"
                      className="btn btn-sm"
                      data-testid="retry-agent-tokens-btn"
                      onClick={() => void loadTokens()}
                    >
                      重新載入權杖
                    </button>
                  </div>
                </div>
              ) : tokens.length === 0 ? (
                <div className="brand-subtitle">尚未核發任何個人權杖。</div>
              ) : (
                tokens.map((tok) => (
                  <div key={tok.token_id} className="item-card">
                    <div className="item-meta">
                      <strong>{tok.name}</strong>
                      <span className="mono">{tok.token_id}</span>
                      {tok.revoked_at ? (
                        <span className="badge badge-err">已撤銷</span>
                      ) : (
                        <span className="badge badge-ok">有效</span>
                      )}
                    </div>
                    <div className="brand-subtitle mono">
                      scopes: {(tok.scopes || []).join(', ') || '(none)'}
                    </div>
                    {!tok.revoked_at ? (
                      <div>
                        <button
                          type="button"
                          className="btn btn-danger btn-sm"
                          data-testid={`revoke-pat-${tok.token_id}`}
                          disabled={tokenBusy}
                          onClick={() => void handleRevokeToken(tok.token_id)}
                        >
                          立即撤銷
                        </button>
                      </div>
                    ) : null}
                  </div>
                ))
              )}
            </div>
          </section>
        </div>

        <section className="panel form-stack">
          <div className="panel-header">
            <h2 className="panel-title">/goal 工作參數交接包</h2>
          </div>

          <div className="row-actions">
            <select
              aria-label="選擇決策節點"
              data-testid="handoff-node-select"
              className="select"
              style={{ flex: '1 1 240px' }}
              value={effectiveNodeId}
              onChange={(e) => {
                setSelectedNodeId(e.target.value);
                cancelAndClearHandoff();
              }}
            >
              {nodes.length === 0 ? <option value="">尚無節點</option> : null}
              {nodes.map((n) => (
                <option key={n.node_id} value={n.node_id}>
                  {n.title} ({n.node_id} · {n.lifecycle_state})
                </option>
              ))}
            </select>
            <button
              type="button"
              className="btn btn-primary"
              data-testid="generate-handoff-btn"
              disabled={handoffBusy || !effectiveNodeId}
              onClick={() => void handleGenerateHandoff()}
            >
              產生交接包
            </button>
          </div>

          {handoff ? (
            <div className="form-stack">
              <div className="item-meta">
                <span className="badge">{handoff.agent_type}</span>
                <span className="badge mono" data-testid="handoff-config-filename">
                  {handoff.config_file_name}
                </span>
                <span className="mono">{handoff.mcp_endpoint}</span>
              </div>

              <div className="field">
                <div className="field-label">MCP 設定檔片段（僅含環境變數佔位符）</div>
                <pre className="code-block" data-testid="handoff-config-snippet">
                  {handoff.config_snippet}
                </pre>
              </div>

              <div className="field">
                <div className="field-label">啟動指令範本</div>
                <pre className="code-block" data-testid="handoff-command-template">
                  {handoff.command_template}
                </pre>
              </div>

              <div className="field">
                <div className="field-label">結構化工作簡報（Work Brief）</div>
                <pre className="code-block" data-testid="handoff-work-brief">
                  {handoff.work_brief}
                </pre>
              </div>
            </div>
          ) : (
            <div className="brand-subtitle">選擇目標決策節點後點擊「產生交接包」，系統將依目前偏好格式輸出。</div>
          )}
        </section>
      </div>
    </div>
  );
}
