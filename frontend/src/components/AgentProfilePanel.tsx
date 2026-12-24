import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { ApiProblemError, apiClient } from '../api/client';
import { AGENT_TYPES, ALL_MCP_TOOLS } from '../constants/domain';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { AgentProfile, AgentType, OutputFormat } from '../types/api';
import { ProblemAlert } from './ProblemAlert';

type LoadStatus = 'loading' | 'loaded' | 'error';

function toApiProblemError(err: unknown): ApiProblemError {
  if (err instanceof ApiProblemError) return err;
  return new ApiProblemError({
    status: 0,
    title: '請求失敗',
    detail: err instanceof Error ? err.message : String(err),
  });
}

interface AgentProfilePanelProps {
  onError: (err: unknown) => void;
  onProfileSaved: () => void;
}

export function AgentProfilePanel({ onError, onProfileSaved }: AgentProfilePanelProps) {
  const [profile, setProfile] = useState<AgentProfile | null>(null);
  const [profileLoadStatus, setProfileLoadStatus] = useState<LoadStatus>('loading');
  const [profileError, setProfileError] = useState<ApiProblemError | null>(null);
  const [agentType, setAgentType] = useState<AgentType>('claude_code');
  const [workspaceTpl, setWorkspaceTpl] = useState('~/workspace/{bu_id}');
  const [outputFormat, setOutputFormat] = useState<OutputFormat>('markdown');
  const [enabledTools, setEnabledTools] = useState<string[]>(ALL_MCP_TOOLS);
  const [statusMsg, setStatusMsg] = useState('');

  const loadAction = useAbortableAction();
  const saveAction = useAbortableAction();

  const loadProfile = useCallback(async () => {
    saveAction.abort();
    setProfileLoadStatus('loading');
    setProfileError(null);
    const res = await loadAction.run(({ signal }) => apiClient.getAgentProfile(signal));
    if (res.ok) {
      const prof = res.data;
      setProfile(prof);
      setAgentType(prof.agent_type);
      setWorkspaceTpl(prof.workspace_path_template || '~/workspace/{bu_id}');
      setOutputFormat(prof.output_format || 'markdown');
      setEnabledTools(prof.enabled_tools?.length ? prof.enabled_tools : ALL_MCP_TOOLS);
      setProfileLoadStatus('loaded');
    } else if (!res.aborted) {
      setProfileError(toApiProblemError(res.error));
      setProfileLoadStatus('error');
    }
  }, [loadAction.run, saveAction.abort]);

  useEffect(() => {
    void loadProfile();
  }, [loadProfile]);

  function toggleTool(tool: string) {
    setEnabledTools((prev) => (prev.includes(tool) ? prev.filter((t) => t !== tool) : [...prev, tool]));
  }

  async function handleSaveProfile(e: FormEvent) {
    e.preventDefault();
    if (profileLoadStatus !== 'loaded' || !profile || enabledTools.length === 0) return;

    loadAction.abort();
    onError(null);
    setStatusMsg('');

    const res = await saveAction.run(async ({ signal, isCurrent }) => {
      await apiClient.updateAgentProfile(
        {
          agent_type: agentType,
          workspace_path_template: workspaceTpl.trim(),
          output_format: outputFormat,
          enabled_tools: enabledTools,
          custom_config: profile.custom_config ?? {},
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      loadAction.abort();
      return apiClient.getAgentProfile(signal);
    });

    if (res.ok) {
      const persisted = res.data;
      setProfile(persisted);
      setAgentType(persisted.agent_type);
      setWorkspaceTpl(persisted.workspace_path_template);
      setOutputFormat(persisted.output_format);
      setEnabledTools(persisted.enabled_tools);
      setProfileLoadStatus('loaded');
      setProfileError(null);
      onProfileSaved();
      setStatusMsg(`已持久化偏好設定：${persisted.agent_type}`);
    } else if (!res.aborted) {
      onError(res.error);
    }
  }

  const profileFormDisabled = saveAction.loading || profileLoadStatus !== 'loaded' || profile === null;

  return (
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
  );
}
