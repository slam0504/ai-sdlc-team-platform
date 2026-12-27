import type { FormEvent } from 'react';
import { HumanizedErrorBanner } from './InlineGateCard';

export interface DerivedPlanFields {
  title: string;
  goal: string;
}

const MAX_TITLE_LENGTH = 72;

const QUICK_PROMPT_SUGGESTIONS: Array<{ label: string; prompt: string }> = [
  {
    label: '企業版 SSO 上線前檢查',
    prompt:
      '為企業客戶新增 SSO / SAML 預檢與自助設定流程。客戶在導入時常因憑證格式錯誤卡關，希望在下季上線前完成商業承諾對齊、產品引導設計與 API 驗證規格。',
  },
  {
    label: '付費方案與計價調整',
    prompt:
      '調整進階團隊方案的功能配額與年約優惠，確保既有付費客戶權益不受影響，並提供清楚的升級與遷移方案。',
  },
  {
    label: '合作夥伴 Webhook 穩定度改善',
    prompt:
      '改善合作夥伴 Webhook 事件投遞的重試與可觀測性，降低週報中提到的客戶端超時與漏單問題。',
  },
];

const CONSTRUCTION_QUICK_SUGGESTIONS: Array<{ label: string; prompt: string }> = [
  {
    label: '商辦大樓統包建照與連續壁',
    prompt:
      '推動信義區商辦大樓統包工程（EPC），需對齊業主工期與毛利承諾、完成建照審查與地下連續壁開挖施工計畫，並檢討 BIM 結構機電碰撞介面。',
  },
  {
    label: '廠辦鋼構機電與綠建築驗收',
    prompt:
      '規劃高科技廠辦主體鋼構吊裝、機電管線協調及綠建築標章使照驗收時程，控管分包進度與工地品質查驗。',
  },
  {
    label: '公共工程變更設計 VO 評估',
    prompt:
      '針對公共工程標案之地下管線遷移與變更設計（VO）追加減帳進行成本、毛利底線與工期展延影響評估。',
  },
];

/**
 * Derives a concise plan title (first sentence, up to 72 characters) and full
 * goal payload from a conversational prompt or pasted customer call notes.
 */
export function derivePlanTitleAndGoal(rawPrompt: string): DerivedPlanFields {
  const trimmed = rawPrompt.trim();
  if (!trimmed) {
    return { title: '', goal: '' };
  }
  const firstLine =
    trimmed
      .split(/\r?\n/)
      .map((line) => line.trim())
      .find((line) => line.length > 0) || trimmed;

  const sentenceMatch = firstLine.match(/^.+?(?:[。！？]|[.!?](?=\s|$))/);
  const candidate = (sentenceMatch ? sentenceMatch[0] : firstLine)
    .replace(/[。！？.!?]+$/, '')
    .replace(/\s+/g, ' ')
    .trim();

  const baseTitle = candidate || firstLine.replace(/\s+/g, ' ').trim();
  const title =
    baseTitle.length > MAX_TITLE_LENGTH
      ? `${baseTitle.slice(0, MAX_TITLE_LENGTH - 3).trimEnd()}...`
      : baseTitle;

  return { title, goal: trimmed };
}

interface PlanCreateFormProps {
  buId: string;
  prompt: string;
  domainPack: string;
  loading: boolean;
  error: unknown;
  onPromptChange: (value: string) => void;
  onDomainPackChange: (value: string) => void;
  onSubmit: (e: FormEvent) => void;
}

export function PlanCreateForm({
  buId,
  prompt,
  domainPack,
  loading,
  error,
  onPromptChange,
  onDomainPackChange,
  onSubmit,
}: PlanCreateFormProps) {
  const derived = derivePlanTitleAndGoal(prompt);
  const suggestions =
    domainPack === 'construction_epc'
      ? CONSTRUCTION_QUICK_SUGGESTIONS
      : QUICK_PROMPT_SUGGESTIONS;

  return (
    <section className="s2-card form-stack" data-testid="s2-plan-workbench">
      <div className="s2-section-header" style={{ marginBottom: 4 }}>
        <div>
          <h2 className="s2-section-title">What would you like to plan?</h2>
          <div className="s2-muted">
            用幾句話描述想推動的計畫，或直接貼上客戶訪談與會議紀錄；系統會自動整理主題並展開「商業 → 產品 → 技術」三階段釐清。
          </div>
        </div>
        <span className="badge">步驟 1 / 3 · Plan 起手</span>
      </div>

      <HumanizedErrorBanner error={error} />

      <form className="form-stack" onSubmit={onSubmit} style={{ maxWidth: 720 }}>
        <div className="field">
          <label className="field-label" htmlFor="s2-domain-pack-select">
            產業範本（Domain Pack）
          </label>
          <select
            id="s2-domain-pack-select"
            data-testid="s2-domain-pack-select"
            className="select"
            value={domainPack}
            disabled={loading}
            onChange={(e) => onDomainPackChange(e.target.value)}
          >
            <option value="software_saas">軟體研發（預設）</option>
            <option value="construction_epc">營造工程（Construction / EPC）</option>
          </select>
        </div>

        <div className="field">
          <label className="field-label" htmlFor="s2-plan-prompt-input">
            想規劃什麼想法或解決什麼問題？
          </label>
          <textarea
            id="s2-plan-prompt-input"
            data-testid="s2-plan-prompt-input"
            className="textarea"
            rows={4}
            placeholder="例如：企業客戶反映 SAML SSO 設定流程常在導入階段卡住，希望規劃自助驗證與開通前檢查機制..."
            value={prompt}
            disabled={loading}
            onChange={(e) => onPromptChange(e.target.value)}
            required
          />
        </div>

        {derived.title ? (
          <div className="s2-muted" data-testid="s2-derived-title-preview">
            將自動建立計畫主題：<strong>{derived.title}</strong>
          </div>
        ) : null}

        <div className="row-actions" style={{ flexWrap: 'wrap', gap: 8 }}>
          <span className="s2-muted">快速範例：</span>
          {suggestions.map((item) => (
            <button
              key={item.label}
              type="button"
              className="btn btn-sm"
              disabled={loading}
              onClick={() => onPromptChange(item.prompt)}
            >
              {item.label}
            </button>
          ))}
        </div>

        {loading ? (
          <div className="s2-card-elevated form-stack" data-testid="plan-ai-progress">
            <div className="item-meta">
              <strong>AI 正在閱讀想法與工作區脈絡</strong>
              <span className="badge">建立並產生題目中...</span>
            </div>
            <div className="s2-muted">
              正在歸納核心目標、比對現有決策脈絡，並為您準備第一階段的商業釐清問題。
            </div>
          </div>
        ) : null}

        <div>
          <button
            type="submit"
            className="btn btn-primary"
            data-testid="s2-create-plan-btn"
            disabled={loading || !buId || !prompt.trim()}
          >
            {loading ? '正在分析與建立計畫...' : '開始規劃'}
          </button>
        </div>
      </form>
    </section>
  );
}
